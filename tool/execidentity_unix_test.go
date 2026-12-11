//go:build !windows

package tool

import (
	"os/exec"
	"testing"
)

func TestApplyExecIdentity(t *testing.T) {
	t.Cleanup(func() { SetExecIdentity(0, 0) })

	// Not configured → no credential set.
	SetExecIdentity(0, 0)
	cmd := exec.Command("true")
	applyExecIdentity(cmd)
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.Credential != nil {
		t.Fatal("no credential should be set when exec identity is unconfigured")
	}

	// Configured → credential carries the uid/gid.
	SetExecIdentity(10001, 10001)
	cmd = exec.Command("true")
	applyExecIdentity(cmd)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.Credential == nil {
		t.Fatal("credential should be set when exec identity is configured")
	}
	if cmd.SysProcAttr.Credential.Uid != 10001 || cmd.SysProcAttr.Credential.Gid != 10001 {
		t.Errorf("got uid=%d gid=%d, want 10001/10001",
			cmd.SysProcAttr.Credential.Uid, cmd.SysProcAttr.Credential.Gid)
	}

	// A zero in either field disables the drop.
	SetExecIdentity(10001, 0)
	cmd = exec.Command("true")
	applyExecIdentity(cmd)
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.Credential != nil {
		t.Error("a zero gid must disable the drop")
	}
}
