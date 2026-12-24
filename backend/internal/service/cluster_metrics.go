package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
)

// ClusterMetricPoint records one real sampled cluster utilization point for trend charts.
type ClusterMetricPoint struct {
	CPUUsagePct          float64   `json:"cpu_usage_pct"`
	MemoryUsagePct       float64   `json:"memory_usage_pct"`
	MetricsAvailable     bool      `json:"metrics_available"`
	Timestamp            time.Time `json:"timestamp"`
	Label                string    `json:"label"`
	CPURequestPct        float64   `json:"cpu_request_pct"`
	CPULimitPct          float64   `json:"cpu_limit_pct"`
	MemoryRequestPct     float64   `json:"memory_request_pct"`
	MemoryLimitPct       float64   `json:"memory_limit_pct"`
	PodUsagePct          float64   `json:"pod_usage_pct"`
	PodsRunning          int       `json:"pods_running"`
	PodsPending          int       `json:"pods_pending"`
	PodsFailed           int       `json:"pods_failed"`
	WarningEvents        int       `json:"warning_events"`
	CPURequestedMillis   int64     `json:"cpu_requested_millis"`
	MemoryRequestedBytes int64     `json:"memory_requested_bytes"`
}

func overviewMetricPoint(ov *cd.ClusterOverview) ClusterMetricPoint {
	return ClusterMetricPoint{
		CPUUsagePct:          ov.CPUUsagePct,
		MemoryUsagePct:       ov.MemoryUsagePct,
		MetricsAvailable:     ov.MetricsAvailable,
		Timestamp:            ov.CheckedAt,
		Label:                ov.CheckedAt.Format("15:04:05"),
		CPURequestPct:        roundPct(ov.CPURequestedMillis, ov.CPUAllocatableMillis),
		CPULimitPct:          roundPct(ov.CPULimitMillis, ov.CPUAllocatableMillis),
		MemoryRequestPct:     roundPct(ov.MemoryRequestedBytes, ov.MemoryAllocatableBytes),
		MemoryLimitPct:       roundPct(ov.MemoryLimitBytes, ov.MemoryAllocatableBytes),
		PodUsagePct:          roundPct(int64(ov.PodTotal), ov.PodCapacityTotal),
		PodsRunning:          ov.PodRunning,
		PodsPending:          ov.PodPending,
		PodsFailed:           ov.PodFailed,
		WarningEvents:        ov.WarningEvents,
		CPURequestedMillis:   ov.CPURequestedMillis,
		MemoryRequestedBytes: ov.MemoryRequestedBytes,
	}

}

func (s *KubeDockService) clusterMetricHistory(ctx context.Context, id int64, point *ClusterMetricPoint) []ClusterMetricPoint {
	s.mu.Lock()
	store, _ := s.store.(db.ClusterMetricStore)
	if s.clusterMetrics == nil {
		s.clusterMetrics = make(map[int64][]ClusterMetricPoint)
	}
	history := s.clusterMetrics[id]
	cutoff := time.Now().Add(-24 * time.Hour)
	for len(history) > 0 && history[0].Timestamp.Before(cutoff) {
		history = history[1:]
	}
	if point != nil && (len(history) == 0 || point.Timestamp.Sub(history[len(history)-1].Timestamp) >= 30*time.Second) {
		history = append(history, *point)
		if len(history) > 120 {
			history = append([]ClusterMetricPoint(nil), history[len(history)-120:]...)
		}
	}
	s.clusterMetrics[id] = history
	fallback := append([]ClusterMetricPoint{}, history...)
	s.mu.Unlock()

	if store == nil {
		return fallback
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if point != nil {
		data, err := json.Marshal(point)
		if err != nil || store.RecordClusterMetric(ctx, id, point.Timestamp, data) != nil {
			return fallback
		}
	}
	rows, err := store.ListClusterMetrics(ctx, id)
	if err != nil {
		return fallback
	}
	persisted := make([]ClusterMetricPoint, len(rows))
	for i, row := range rows {
		if err := json.Unmarshal(row, &persisted[i]); err != nil {
			return fallback
		}
	}
	return persisted
}
