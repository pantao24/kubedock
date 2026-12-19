package realtime

import (
	"encoding/json"
	"sync"
)

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// Hub is an in-memory SSE pub/sub broadcaster keyed by topic (e.g., "run:1" or "run:1:step:clone").
type Hub struct {
	mu   sync.RWMutex
	subs map[string]map[chan []byte]struct{}
}

func NewHub() *Hub {
	return &Hub{
		subs: make(map[string]map[chan []byte]struct{}),
	}
}

func (h *Hub) Subscribe(topic string) (<-chan []byte, func()) {
	ch := make(chan []byte, 128)
	h.mu.Lock()
	if _, ok := h.subs[topic]; !ok {
		h.subs[topic] = make(map[chan []byte]struct{})
	}
	h.subs[topic][ch] = struct{}{}
	h.mu.Unlock()

	unsub := func() {
		h.mu.Lock()
		if m, ok := h.subs[topic]; ok {
			delete(m, ch)
			if len(m) == 0 {
				delete(h.subs, topic)
			}
		}
		close(ch)
		h.mu.Unlock()
	}
	return ch, unsub
}

func (h *Hub) Publish(topic string, evt Event) {
	payload, err := json.Marshal(evt)
	if err != nil {
		return
	}
	h.mu.RLock()
	m := h.subs[topic]
	for ch := range m {
		select {
		case ch <- payload:
		default:
			// Drop slow consumer event instead of blocking the pipeline engine.
		}
	}
	h.mu.RUnlock()
}
