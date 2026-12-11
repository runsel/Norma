//go:build !windows

package tool

import (
	"os/exec"
	"sync/atomic"
	"syscall"
)

// execUID/execGID, when both non-zero, make agent-spawned processes (Bash, interactive
// shell, background tasks) run under a dedicated low-privilege uid/gid instead of the
// server's own identity. This contains a prompt-injected command: even with command
// execution, it cannot read files the server keeps to itself (e.g. the JWT signing key)
// or act with the server's privileges. Set once at startup by the embedder
// (SetExecIdentity), only when the server runs as root; zero means no drop (unchanged
// behaviour).
var execUID, execGID atomic.Uint32

// SetExecIdentity configures the uid/gid that agent commands drop to. Call once at
// startup when the server is root and a lower-privilege account exists. Passing 0 for
// either value disables the drop.
func SetExecIdentity(uid, gid uint32) {
	execUID.Store(uid)
	execGID.Store(gid)
}

// applyExecIdentity sets the process credential on cmd when an exec identity is
// configured. It is a no-op otherwise. Called at every command exec site.
func applyExecIdentity(cmd *exec.Cmd) {
	uid, gid := execUID.Load(), execGID.Load()
	if uid == 0 || gid == 0 {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uid, Gid: gid}
}
