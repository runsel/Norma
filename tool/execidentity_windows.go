//go:build windows

package tool

import "os/exec"

// On Windows the credential drop is unsupported; these are no-ops so call sites stay
// platform-neutral.

// SetExecIdentity is a no-op on Windows.
func SetExecIdentity(uid, gid uint32) {}

// applyExecIdentity is a no-op on Windows.
func applyExecIdentity(cmd *exec.Cmd) {}
