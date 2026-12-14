package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestWrapUntrustedOutput(t *testing.T) {
	a := wrapUntrustedOutput("COMMAND", "payload-A")
	b := wrapUntrustedOutput("COMMAND", "payload-B")

	if !strings.Contains(a, "payload-A") {
		t.Error("wrapped output should contain the content")
	}
	if !strings.Contains(a, "[BEGIN UNTRUSTED COMMAND OUTPUT ") || !strings.Contains(a, "[END UNTRUSTED COMMAND OUTPUT ") {
		t.Error("wrapped output must carry begin/end markers")
	}

	// The nonce must differ per call so command output cannot predict/forge the
	// closing marker to break out of the data region.
	na, nb := outputNonceOf(t, "COMMAND", a), outputNonceOf(t, "COMMAND", b)
	if na == "" || nb == "" {
		t.Fatal("could not parse nonce")
	}
	if na == nb {
		t.Error("nonce must be unique per call")
	}
}

func TestWrapUntrustedOutputKindLabel(t *testing.T) {
	for _, kind := range []string{"COMMAND", "TASK", "TERMINAL"} {
		w := wrapUntrustedOutput(kind, "x")
		if !strings.Contains(w, "[BEGIN UNTRUSTED "+kind+" OUTPUT ") {
			t.Errorf("kind %q not reflected in begin marker", kind)
		}
	}
}

// TestRunBashSyncFencesOutput proves the fence is applied on the real Bash path,
// not just in the helper: a command's stdout must come back inside the sentinel.
func TestRunBashSyncFencesOutput(t *testing.T) {
	res, err := runBashSync(context.Background(), nil, "printf INJECTME", 5_000_000_000)
	if err != nil {
		t.Fatalf("runBashSync: %v", err)
	}
	text := resultText(t, res)
	if !strings.Contains(text, "INJECTME") {
		t.Fatalf("output lost; got %q", text)
	}
	if !strings.Contains(text, "[BEGIN UNTRUSTED COMMAND OUTPUT ") || !strings.Contains(text, "[END UNTRUSTED COMMAND OUTPUT ") {
		t.Fatalf("Bash output not fenced; got %q", text)
	}
}

func outputNonceOf(t *testing.T, kind, s string) string {
	t.Helper()
	pfx := "[BEGIN UNTRUSTED " + kind + " OUTPUT "
	i := strings.Index(s, pfx)
	if i < 0 {
		return ""
	}
	rest := s[i+len(pfx):]
	j := strings.IndexByte(rest, ']')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// resultText extracts the text payload of a tool Result across the shapes the
// Result type may take (string field or marshaled content), so the test does not
// depend on Result's internal representation.
func resultText(t *testing.T, r Result) string {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	return string(b)
}
