package tool

import (
	"fmt"
	"regexp"
	"sync"
	"time"
)

// Durable footholds (P0-3). A holdStore keeps interactive PTY shells alive ACROSS
// agent sessions, so an established foothold — an interactive reverse shell, an ssh
// session, a C2 console, a tunnel driven from a REPL — outlives the Session that
// opened it instead of being torn down by Session.Close.
//
// The store is process-global (one per server process), separate from any per-session
// Manager, so Manager.Cleanup never touches it. Held shells are:
//   - enumerable + killable at any time (hold_list / hold_release) — never orphaned;
//   - exempt from the Manager's idle reaper (a foothold is meant to sit idle);
//   - still run under the dropped exec identity (buildPTYSession applies it), so the
//     Design-X containment boundary is unchanged — a foothold is just long-lived, not
//     more privileged.
//
// A ptySession carries its own mutex and its own process context (buildPTYSession),
// so moving one between a Session's Manager and this store is race-free and does not
// disturb the running process.
//
// Scope: interactive shells only. Background file tasks (task.go) have Manager.mu-
// guarded fields and a Manager-bound watch goroutine, so holding them cleanly is a
// separate change (tracked as a follow-up).

type heldShell struct {
	s      *ptySession
	origin string // the session id that opened/promoted it (provenance)
	heldAt time.Time
}

type holdStore struct {
	mu     sync.Mutex
	shells map[string]*heldShell
	order  []string
	seq    int
}

var (
	heldOnce sync.Once
	heldInst *holdStore
)

// heldStoreGet returns the process-global hold store, creating it on first use.
func heldStoreGet() *holdStore {
	heldOnce.Do(func() {
		heldInst = &holdStore{shells: map[string]*heldShell{}}
	})
	return heldInst
}

// nextID assigns the next hold id. Caller holds h.mu.
func (h *holdStore) nextID() string {
	h.seq++
	return fmt.Sprintf("hold_%d", h.seq)
}

// openShell opens a brand-new interactive shell directly in the hold store (hold
// "from the start"): it is durable immediately and belongs to no Session.
func (h *holdStore) openShell(command, workDir string, env []string, rows, cols int, prompt *regexp.Regexp, origin string) (*ptySession, error) {
	h.mu.Lock()
	id := h.nextID()
	h.mu.Unlock()
	s, err := buildPTYSession(id, command, workDir, env, rows, cols, "hands-free", prompt)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.shells[id] = &heldShell{s: s, origin: origin, heldAt: time.Now()}
	h.order = append(h.order, id)
	h.mu.Unlock()
	return s, nil
}

// adopt takes ownership of an existing (already-running) session shell, re-keying it
// under a fresh hold id. The caller must have already removed it from its origin
// Manager so no Session tears it down. Returns the new hold id.
func (h *holdStore) adopt(s *ptySession, origin string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := h.nextID()
	s.mu.Lock()
	s.id = id
	s.mu.Unlock()
	h.shells[id] = &heldShell{s: s, origin: origin, heldAt: time.Now()}
	h.order = append(h.order, id)
	return id
}

// shell resolves a held shell by id.
func (h *holdStore) shell(id string) (*ptySession, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	hs, ok := h.shells[id]
	if !ok {
		return nil, false
	}
	return hs.s, true
}

// HeldInfo is an immutable snapshot of a held foothold.
type HeldInfo struct {
	ID       string `json:"id"`
	Command  string `json:"command"`
	State    string `json:"state"`
	Origin   string `json:"origin"`
	ExitCode *int   `json:"exit_code,omitempty"`
	IdleMs   int64  `json:"idle_ms"`
	HeldMs   int64  `json:"held_ms"`
}

// list returns snapshots of every held foothold in hold order.
func (h *holdStore) list() []HeldInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	out := make([]HeldInfo, 0, len(h.order))
	for _, id := range h.order {
		hs, ok := h.shells[id]
		if !ok {
			continue
		}
		s := hs.s
		s.mu.Lock()
		info := HeldInfo{
			ID: id, Command: s.command, State: s.state, Origin: hs.origin,
			ExitCode: s.exitCode,
			IdleMs:   now.Sub(s.lastOut).Milliseconds(),
			HeldMs:   now.Sub(hs.heldAt).Milliseconds(),
		}
		s.mu.Unlock()
		out = append(out, info)
	}
	return out
}

// release kills a held foothold (process tree + PTY) and drops it from the store.
func (h *holdStore) release(id string) (*int, bool) {
	h.mu.Lock()
	hs, ok := h.shells[id]
	if ok {
		delete(h.shells, id)
		for i, n := range h.order {
			if n == id {
				h.order = append(h.order[:i], h.order[i+1:]...)
				break
			}
		}
	}
	h.mu.Unlock()
	if !ok {
		return nil, false
	}
	ec := hs.s.exit()
	hs.s.kill()
	return ec, true
}

// promoteSession moves a live shell off its origin Manager into the hold store,
// making it durable. Returns the new hold id, or false if the session id is unknown
// to that Manager.
func promoteSession(m *Manager, sessID string) (string, bool) {
	m.sessMu.Lock()
	s, ok := m.sessions[sessID]
	if ok {
		delete(m.sessions, sessID)
	}
	m.sessMu.Unlock()
	if !ok {
		return "", false
	}
	return heldStoreGet().adopt(s, sessID), true
}
