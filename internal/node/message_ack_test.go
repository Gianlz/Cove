package node

import "testing"

// The composer keeps a message until the node confirms it, and resends it after
// a reconnect: every message needs a reply, and a resend must not duplicate it.
func TestMessageAckAndResend(t *testing.T) {
	a := newTestNode(t, "alice")
	ui := uiConnect(t, a)
	send := map[string]any{"type": "message", "channel_id": "c1", "body": "once", "ref": "r1"}
	for range 2 {
		ui.WriteJSON(send)
		if got := uiWait(t, ui, "message.ack")["ref"]; got != "r1" {
			t.Fatalf("ack ref: %v", got)
		}
	}
	if msgs, err := a.db.ListMessages("c1", "", 10); err != nil || len(msgs) != 1 {
		t.Fatalf("stored %d messages (%v), want 1", len(msgs), err)
	}

	ui.WriteJSON(map[string]any{"type": "message", "channel_id": "dm:x:y", "body": "no", "ref": "r2"})
	if got := uiWait(t, ui, "error")["ref"]; got != "r2" {
		t.Fatalf("error ref: %v", got)
	}
}

func TestSelfSeqNeverGoesBack(t *testing.T) {
	a := newTestNode(t, "alice")
	ahead := a.selfSeq.Load() + 3_600_000 // as if the clock had been an hour ahead
	a.selfSeq.Store(ahead)
	a.bumpSelfSeq()
	restarted, err := New(a.db, a.blobsDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := restarted.selfSeq.Load(); got <= ahead+1 {
		t.Fatalf("seq after restart %d, want above %d", got, ahead+1)
	}
}
