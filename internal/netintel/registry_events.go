package netintel

import (
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// EventKind categorizes bounded registry state-change notifications (MOD-04).
type EventKind string

const (
	EventDiscovered         EventKind = "interface_discovered"
	EventUpdated            EventKind = "interface_updated"
	EventRemoved            EventKind = "interface_removed"
	EventReappeared         EventKind = "interface_reappeared"
	EventGenerationChanged  EventKind = "generation_changed"
	EventDiscoveryDegraded  EventKind = "discovery_degraded"
	EventDiscoveryRecovered EventKind = "discovery_recovered"
)

// RegistryEvent notifies subscribers that the authoritative RegistrySnapshot changed.
// Subscribers must always reconcile full state from Registry.Snapshot() after missed events.
type RegistryEvent struct {
	Kind            EventKind                  `json:"kind"`
	SnapshotVersion uint64                     `json:"snapshot_version"`
	InterfaceID     domain.InterfaceID         `json:"interface_id,omitempty"`
	Generation      domain.InterfaceGeneration `json:"generation,omitempty"`
	OccurredAt      time.Time                  `json:"occurred_at"`
	Summary         string                     `json:"summary"`
}

const (
	defaultSubscriberBuf = 16
	maxSubscribers       = 32
)

// Subscription is a bounded, non-blocking event stream from Registry.
type Subscription struct {
	id     uint64
	ch     chan RegistryEvent
	missed atomic.Uint64
	closed atomic.Bool
	unsub  func(uint64)
}

// C returns the read-only event channel (closed when Subscription.Close or Registry shutdown completes).
func (s *Subscription) C() <-chan RegistryEvent {
	return s.ch
}

// Missed returns the count of events dropped because this consumer fell behind.
func (s *Subscription) Missed() uint64 {
	return s.missed.Load()
}

// Close cancels this subscription idempotently.
func (s *Subscription) Close() {
	if s == nil {
		return
	}
	if s.closed.CompareAndSwap(false, true) {
		if s.unsub != nil {
			s.unsub(s.id)
		}
	}
}

func (s *Subscription) trySend(ev RegistryEvent) {
	if s.closed.Load() {
		return
	}
	select {
	case s.ch <- ev:
	default:
		s.missed.Add(1)
	}
}

type eventHub struct {
	mu      sync.Mutex
	nextID  uint64
	subs    map[uint64]*Subscription
	maxSubs int
	bufSize int
	closed  bool
	wake    chan struct{}
}

func newEventHub(maxSubs, bufSize int) *eventHub {
	if maxSubs <= 0 {
		maxSubs = maxSubscribers
	}
	if bufSize <= 0 {
		bufSize = defaultSubscriberBuf
	}
	return &eventHub{
		subs:    make(map[uint64]*Subscription),
		maxSubs: maxSubs,
		bufSize: bufSize,
		wake:    make(chan struct{}, 1),
	}
}

func (h *eventHub) subscribe() (*Subscription, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, domain.NewError(domain.ErrCanceled, "REGISTRY_CLOSED", "registry notifications closed", nil)
	}
	if len(h.subs) >= h.maxSubs {
		return nil, domain.NewError(domain.ErrResourceExhausted, "SUBSCRIBER_LIMIT", "registry subscriber limit reached", nil)
	}
	h.nextID++
	id := h.nextID
	sub := &Subscription{
		id: id,
		ch: make(chan RegistryEvent, h.bufSize),
		unsub: func(target uint64) {
			h.mu.Lock()
			if s, ok := h.subs[target]; ok {
				delete(h.subs, target)
				close(s.ch)
			}
			h.mu.Unlock()
		},
	}
	h.subs[id] = sub
	return sub, nil
}

func (h *eventHub) watch() <-chan struct{} {
	return h.wake
}

// publish delivers events without holding Registry.mu and without ever blocking on slow consumers.
func (h *eventHub) publish(events []RegistryEvent) {
	if len(events) == 0 {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	targets := make([]*Subscription, 0, len(h.subs))
	for _, s := range h.subs {
		targets = append(targets, s)
	}
	for _, ev := range events {
		for _, s := range targets {
			s.trySend(ev)
		}
	}
	select {
	case h.wake <- struct{}{}:
	default:
	}
	h.mu.Unlock()
}

func (h *eventHub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for id, s := range h.subs {
		s.closed.Store(true)
		delete(h.subs, id)
		close(s.ch)
	}
	close(h.wake)
}
