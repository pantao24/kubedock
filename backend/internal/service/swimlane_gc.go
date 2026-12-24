package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"
)

var (
	ErrSwimlaneForbidden   = errors.New("权限不足，仅泳道负责人或管理员可以续期")
	ErrSwimlaneNotFound    = errors.New("泳道不存在")
	ErrSwimlanePersistence = errors.New("泳道续期持久化失败")
)

const swimlaneDay = 24 * time.Hour

func (s *KubeDockService) ExtendSwimlane(actor, code string, days int) (*Swimlane, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, role := s.resolveActorLocked(actor)
	target := "swimlane/" + code
	reject := func(err error) (*Swimlane, error) {
		s.recordAuditLocked(name, role, "extend_swimlane", target, "blocked", err.Error())
		return nil, err
	}
	for i := range s.swimlanes {
		lane := &s.swimlanes[i]
		if lane.Code != code {
			continue
		}
		if !s.hasPermissionLocked(actor, "swimlane:manage") || (role != RolePlatformAdmin && lane.Owner != name) {
			return reject(ErrSwimlaneForbidden)
		}
		now := time.Now()
		if s.activeLanes[code] || lane.Status != "active" || !lane.ExpiresAt.After(now) {
			return reject(errors.New("泳道已到期或正在操作，无法续期"))
		}
		if days < 1 || days > 30 || lane.ExpiresAt.Add(time.Duration(days)*swimlaneDay).After(now.Add(30*swimlaneDay)) {
			return reject(errors.New("续期天数须为正整数，续期后剩余有效期不可超过 30 天"))
		}
		previous := *lane
		lane.ExpiresAt = lane.ExpiresAt.Add(time.Duration(days) * swimlaneDay)
		lane.TTLDays = int((lane.ExpiresAt.Sub(now) + swimlaneDay - 1) / swimlaneDay)
		if err := s.flushSnapshotLocked(); err != nil {
			*lane = previous
			return reject(ErrSwimlanePersistence)
		}
		s.recordAuditLocked(name, role, "extend_swimlane", target, "allowed", fmt.Sprintf("泳道续期 %d 天，有效期至 %s", days, lane.ExpiresAt.Format(time.RFC3339)))
		copy := *lane
		copy.Services = append([]LaneService(nil), lane.Services...)
		return &copy, nil
	}
	return reject(ErrSwimlaneNotFound)
}

// ReapExpiredSwimlanes claims each expired lane under the same lock used for deployment and renewal.
func (s *KubeDockService) ReapExpiredSwimlanes(ctx context.Context, now time.Time) error {
	var result error
	for _, candidate := range s.ListSwimlanes("", "") {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		if candidate.Status != "active" || candidate.ExpiresAt.After(now) {
			continue
		}
		s.mu.Lock()
		snapshot, err := s.beginLaneOperationLocked(candidate.Code)
		if err != nil {
			s.mu.Unlock()
			continue
		}
		if snapshot.ID != candidate.ID || snapshot.Status != "active" || snapshot.ExpiresAt.After(now) {
			delete(s.activeLanes, candidate.Code)
			s.mu.Unlock()
			continue
		}
		s.mu.Unlock()
		cleanupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = s.cleanSwimlane(cleanupCtx, snapshot, "system", RolePlatformAdmin, "swimlane_ttl_gc")
		cancel()
		s.endLaneOperation(snapshot.Code)
		if err != nil {
			s.mu.Lock()
			s.recordAuditLocked("system", RolePlatformAdmin, "swimlane_ttl_gc", "swimlane/"+snapshot.Code, "failed", "过期泳道回收失败，下次扫描重试")
			s.mu.Unlock()
			result = errors.Join(result, err)
		}
	}
	return result
}

// StartSwimlaneGC runs until ctx is canceled.
func (s *KubeDockService) StartSwimlaneGC(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.ReapExpiredSwimlanes(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("[swimlane] 过期泳道回收失败: %v", err)
			}
		}
	}
}
