package service

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"
)

// iamNextSync supports duration schedules and common five-field minute schedules.
func iamNextSync(spec string, last time.Time) (time.Time, bool) {
	spec = strings.TrimSpace(spec)
	switch spec {
	case "@hourly":
		return last.Truncate(time.Hour).Add(time.Hour), true
	case "@daily", "@midnight":
		y, m, d := last.Date()
		return time.Date(y, m, d+1, 0, 0, 0, 0, last.Location()), true
	}
	fields := strings.Fields(spec)
	if len(fields) == 5 && strings.Join(fields[1:], " ") == "* * * *" {
		next := last.Truncate(time.Minute).Add(time.Minute)
		if fields[0] == "*" {
			return next, true
		}
		if step, ok := strings.CutPrefix(fields[0], "*/"); ok {
			n, err := strconv.Atoi(step)
			if err != nil || n < 1 || n > 59 {
				return time.Time{}, false
			}
			for next.Minute()%n != 0 {
				next = next.Add(time.Minute)
			}
			return next, true
		}
		minute, err := strconv.Atoi(fields[0])
		if err != nil || minute < 0 || minute > 59 {
			return time.Time{}, false
		}
		for next.Minute() != minute {
			next = next.Add(time.Minute)
		}
		return next, true
	}
	raw := strings.TrimSpace(strings.TrimPrefix(spec, "@every "))
	if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 525600 {
		return last.Add(time.Duration(n) * time.Minute), true
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration < time.Second {
		return time.Time{}, false
	}
	return last.Add(duration), true
}

type scheduledIAMSync func(context.Context, IAMIdentitySource) error

func (s *KubeDockService) runScheduledIAMSync(ctx context.Context, now time.Time, run scheduledIAMSync) {
	sources, err := s.ListIAMSources(ctx)
	if err != nil {
		return
	}
	for _, src := range sources {
		if ctx.Err() != nil {
			return
		}
		if !src.Enabled || !src.Configured || src.SourceType == "local" {
			continue
		}
		last := src.CreatedAt
		if src.LastSyncAt != nil {
			last = *src.LastSyncAt
		}
		next, valid := iamNextSync(src.SyncCron, last.UTC())
		if !valid || now.Before(next) {
			continue
		}
		syncCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = run(syncCtx, src)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("scheduled IAM sync failed for source %d", src.ID)
		}
	}
}

func (s *KubeDockService) StartIAMSyncScheduler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	run := func(ctx context.Context, src IAMIdentitySource) error {
		_, err := s.SyncIAMSource(ctx, src.ID, IAMSyncInput{scheduled: &src}, "system:iam-sync")
		return err
	}
	for ctx.Err() == nil {
		s.runScheduledIAMSync(ctx, time.Now(), run)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sameIAMSyncTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
