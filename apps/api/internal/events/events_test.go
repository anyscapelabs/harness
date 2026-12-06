package events

import "testing"

func TestPublishSubscribePerUser(t *testing.T) {
	b := NewBroker(8)
	chA, cancelA := b.Subscribe("u1")
	defer cancelA()
	chB, cancelB := b.Subscribe("u2")
	defer cancelB()

	b.Publish(Event{Type: TypeWatcherUpdated, UserID: "u1"})

	select {
	case ev := <-chA:
		if ev.Type != TypeWatcherUpdated {
			t.Fatalf("wrong type %q", ev.Type)
		}
		if ev.ID == "" || ev.Time == "" || ev.Seq == 0 {
			t.Fatalf("event not enriched: %+v", ev)
		}
	default:
		t.Fatal("subscriber u1 did not receive event")
	}
	select {
	case ev := <-chB:
		t.Fatalf("u2 should not receive u1 event: %+v", ev)
	default:
	}
}

func TestOverflowDropsAndResyncs(t *testing.T) {
	b := NewBroker(1)
	ch, cancel := b.Subscribe("u1")
	defer cancel()
	// Fill buffer, then overflow.
	b.Publish(Event{Type: TypeChatUpdated, UserID: "u1"})
	b.Publish(Event{Type: TypeChatUpdated, UserID: "u1"})
	b.Publish(Event{Type: TypeChatUpdated, UserID: "u1"})
	// Drain; expect a resync somewhere.
	var sawResync bool
	for {
		select {
		case ev := <-ch:
			if ev.Type == TypeResync {
				sawResync = true
			}
		default:
			if !sawResync {
				t.Fatal("no resync queued after overflow")
			}
			return
		}
	}
}

func TestCancelStopsDelivery(t *testing.T) {
	b := NewBroker(4)
	ch, cancel := b.Subscribe("u1")
	cancel()
	b.Publish(Event{Type: TypeChatUpdated, UserID: "u1"})
	select {
	case ev := <-ch:
		t.Fatalf("received after cancel: %+v", ev)
	default:
	}
}
