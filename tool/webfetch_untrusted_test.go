package tool

import (
	"strings"
	"testing"
)

func TestWrapUntrustedFetch(t *testing.T) {
	a := wrapUntrustedFetch("payload-A")
	b := wrapUntrustedFetch("payload-B")

	if !strings.Contains(a, "payload-A") {
		t.Error("wrapped output should contain the content")
	}
	if !strings.Contains(a, "[BEGIN UNTRUSTED FETCHED CONTENT ") || !strings.Contains(a, "[END UNTRUSTED FETCHED CONTENT ") {
		t.Error("wrapped output must carry begin/end markers")
	}

	// Nonces must differ per call so injected text cannot predict/forge the closing
	// marker across fetches.
	na, nb := nonceOf(t, a), nonceOf(t, b)
	if na == "" || nb == "" {
		t.Fatal("could not parse nonce")
	}
	if na == nb {
		t.Error("nonce must be unique per call")
	}
}

func nonceOf(t *testing.T, s string) string {
	t.Helper()
	const pfx = "[BEGIN UNTRUSTED FETCHED CONTENT "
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
