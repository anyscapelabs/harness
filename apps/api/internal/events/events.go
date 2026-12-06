// Package events is the in-process real-time event backbone.
//
// Scalable contract: publishers never block on subscribers. Each subscriber
// has a bounded buffer; when it overflows, events are dropped for that
// subscriber and a single resync event is queued, because subscribers must
// treat events as hints to re-fetch authoritative state, never as the state
// itself. Per-user fan-out keeps one busy subscriber from affecting others.
package events

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"argus-harness/apps/api/internal/id"
)

// Event types.
const (
	TypeWatcherUpdated    = "watcher.updated"
	TypeWatcherEvent      = "watcher.event"
	TypeChatMessage       = "chat.message"
	TypeChatUpdated       = "chat.updated"
	TypeInboxUpdated      = "inbox.updated"
	TypeJobUpdated        = "job.updated"
	TypeIntegrationUpdate = "integration.updated"
	TypeRoutineUpdated    = "routine.updated"
	TypeResync            = "resync"
)

// Topics used by subscribers to invalidate state.
const (
	TopicWatchers     = "watchers"
	TopicChat         = "chat"
	TopicInbox        = "inbox"
	TopicJobs         = "jobs"
	TopicIntegrations = "integrations"
	TopicRoutines     = "routines"
)

// Event is one real-time notification. Data is a JSON payload; consumers must
// treat it as a hint and re-fetch authoritative state.
type Event struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Topic    string          `json:"topic,omitempty"`
	UserID   string          `json:"user_id,omitempty"`
	TenantID string          `json:"tenant_id,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Time     string          `json:"time"`
	Seq      uint64          `json:"seq,omitempty"`
}

// Broker fans events out to per-user subscribers without ever blocking.
type Broker struct {
	mu      sync.RWMutex
	subs    map[string]map[*subscriber]struct{}
	seq     atomic.Uint64
	bufSize int
}

type subscriber struct {
	ch      chan Event
	dropped atomic.Bool
}

func NewBroker(bufSize int) *Broker {
	if bufSize <= 0 {
		bufSize = 64
	}
	return &Broker{subs: make(map[string]map[*subscriber]struct{}), bufSize: bufSize}
}

// Default is the process-wide broker used across services.
var Default = NewBroker(128)

// Subscribe registers a listener for events targeted at userID (plus global
// events). The returned cancel removes the listener; callers must call it.
func (b *Broker) Subscribe(userID string) (<-chan Event, func()) {
	sub := &subscriber{ch: make(chan Event, b.bufSize)}
	b.mu.Lock()
	if b.subs[userID] == nil {
		b.subs[userID] = make(map[*subscriber]struct{})
	}
	b.subs[userID][sub] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			if set := b.subs[userID]; set != nil {
				delete(set, sub)
				if len(set) == 0 {
					delete(b.subs, userID)
				}
			}
			b.mu.Unlock()
		})
	}
	return sub.ch, cancel
}

// Publish delivers ev to all subscribers of userID and all global subscribers.
// It never blocks; a full subscriber buffer drops the event and queues resync.
func (b *Broker) Publish(ev Event) {
	if ev.ID == "" {
		ev.ID = id.New("evt")
	}
	if ev.Time == "" {
		ev.Time = time.Now().UTC().Format(time.RFC3339Nano)
	}
	ev.Seq = b.seq.Add(1)
	b.deliver(ev.UserID, ev)
	if ev.UserID != "" {
		b.deliver("", ev) // global subscribers
	}
}

func (b *Broker) deliver(key string, ev Event) {
	b.mu.RLock()
	set := b.subs[key]
	subs := make([]*subscriber, 0, len(set))
	for sub := range set {
		subs = append(subs, sub)
	}
	b.mu.RUnlock()
	for _, sub := range subs {
		select {
		case sub.ch <- ev:
			sub.dropped.Store(false)
		default:
			// Buffer full: drop, then queue exactly one resync hint.
			if sub.dropped.CompareAndSwap(false, true) {
				// Make room by dropping the oldest buffered event.
				select {
				case <-sub.ch:
				default:
				}
				select {
				case sub.ch <- Event{ID: id.New("evt"), Type: TypeResync, Topic: ev.Topic, UserID: ev.UserID, Time: time.Now().UTC().Format(time.RFC3339Nano)}:
				default:
				}
			}
		}
	}
}

// Emit is a convenience on Default.
func Emit(userID, eventType, topic string, data any) {
	ev := Event{Type: eventType, Topic: topic, UserID: userID}
	if data != nil {
		if raw, err := json.Marshal(data); err == nil {
			ev.Data = raw
		}
	}
	Default.Publish(ev)
}
