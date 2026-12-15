package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// waitEcho writes a line to the PTY and waits for it to echo back in the ring.
func waitEcho(t *testing.T, s *ptySession, line string) {
	t.Helper()
	if _, err := s.ptmx.Write([]byte(line + "\r")); err != nil {
		t.Fatalf("write: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		out, _, _ := s.readSince(0, 0, 1<<20, true)
		if strings.Contains(out, line) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("expected %q to echo back, never saw it", line)
}

// TestHoldSurvivesSessionClose is the core P0-3 promise: a shell promoted to a durable
// foothold keeps running after its origin Session's Manager is torn down, and a LATER
// session can still drive it by its hold id — then release it.
func TestHoldSurvivesSessionClose(t *testing.T) {
	if !ptySupported() {
		t.Skip("no PTY on this platform")
	}
	// Origin session opens an interactive shell.
	m1, err := NewManager("hold-origin")
	if err != nil {
		t.Fatal(err)
	}
	s, err := m1.openSession("cat", "", nil, 24, 80, "hands-free", nil)
	if err != nil {
		t.Fatalf("openSession: %v", err)
	}
	waitEcho(t, s, "before-hold")

	// Promote it to a foothold via the hold tool.
	tc1 := &ToolContext{Tasks: m1}
	res, _ := NewHold().Call(context.Background(), []byte(`{"session_id":"`+s.id+`"}`), tc1)
	if res.IsError {
		t.Fatalf("hold promote failed: %s", res.Flatten())
	}
	var held struct {
		HoldID string `json:"hold_id"`
	}
	if err := json.Unmarshal([]byte(res.Flatten()), &held); err != nil || held.HoldID == "" {
		t.Fatalf("no hold_id in %s (err %v)", res.Flatten(), err)
	}
	// It must have left the origin Manager.
	if _, ok := m1.session(s.id); ok {
		t.Fatalf("promoted shell still registered on origin Manager")
	}

	// Tear the origin session down completely — this is what Session.Close triggers.
	m1.Cleanup()

	// The foothold must still be alive.
	if !s.running() {
		t.Fatalf("foothold died when origin session closed (state=%s)", s.state)
	}

	// A brand-new, later session drives it by hold id (resolveSession falls through to
	// the global hold store).
	m2, err := NewManager("hold-later")
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Cleanup()
	tc2 := &ToolContext{Tasks: m2}

	send, _ := NewShellSend().Call(context.Background(),
		[]byte(`{"session_id":"`+held.HoldID+`","text":"after-close","submit":true,"wait":false}`), tc2)
	if send.IsError {
		t.Fatalf("shell_send to foothold from a new session failed: %s", send.Flatten())
	}
	deadline := time.Now().Add(3 * time.Second)
	saw := false
	for time.Now().Before(deadline) {
		rd, _ := NewShellRead().Call(context.Background(),
			[]byte(`{"session_id":"`+held.HoldID+`","view":"stream","drain":true}`), tc2)
		if !rd.IsError && strings.Contains(rd.Flatten(), "after-close") {
			saw = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !saw {
		t.Fatalf("foothold did not echo input sent after origin session closed")
	}

	// hold_list must report it.
	lst, _ := NewHoldList().Call(context.Background(), []byte(`{}`), tc2)
	if lst.IsError || !strings.Contains(lst.Flatten(), held.HoldID) {
		t.Fatalf("hold_list missing %s: %s", held.HoldID, lst.Flatten())
	}

	// Release it; the process must die and drop from the store.
	rel, _ := NewHoldRelease().Call(context.Background(),
		[]byte(`{"hold_id":"`+held.HoldID+`"}`), tc2)
	if rel.IsError {
		t.Fatalf("hold_release failed: %s", rel.Flatten())
	}
	// Give kill() a moment to land.
	time.Sleep(200 * time.Millisecond)
	if s.running() {
		t.Fatalf("foothold still running after hold_release")
	}
	if _, ok := heldStoreGet().shell(held.HoldID); ok {
		t.Fatalf("foothold still in hold store after release")
	}
}

// TestHoldOpenDirect: open a durable shell straight into the hold store (no origin
// session), drive it, then release.
func TestHoldOpenDirect(t *testing.T) {
	if !ptySupported() {
		t.Skip("no PTY on this platform")
	}
	m, err := NewManager("hold-direct")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Cleanup()
	tc := &ToolContext{Tasks: m}

	res, _ := NewHold().Call(context.Background(), []byte(`{"command":"cat"}`), tc)
	if res.IsError {
		t.Fatalf("hold open-direct failed: %s", res.Flatten())
	}
	var held struct {
		HoldID string `json:"hold_id"`
	}
	if err := json.Unmarshal([]byte(res.Flatten()), &held); err != nil || held.HoldID == "" {
		t.Fatalf("no hold_id in %s (err %v)", res.Flatten(), err)
	}
	defer heldStoreGet().release(held.HoldID)

	s, ok := heldStoreGet().shell(held.HoldID)
	if !ok {
		t.Fatalf("direct foothold not in store")
	}
	waitEcho(t, s, "direct-hello")

	rel, _ := NewHoldRelease().Call(context.Background(),
		[]byte(`{"hold_id":"`+held.HoldID+`"}`), tc)
	if rel.IsError {
		t.Fatalf("hold_release failed: %s", rel.Flatten())
	}
}
