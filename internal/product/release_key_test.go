package product

// Tests for slice S03b (D-48): the top-level release_public_key field. Keys are generated at
// run time; none is committed.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func newKey(t *testing.T) []byte {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestF05_S03b_ReleaseKey_NullAndValidKeyParse(t *testing.T) {
	p := devParse(t, mutate(t, validDoc, func(m map[string]any) { m["release_public_key"] = nil }))
	if p.ReleasePublicKey != nil {
		t.Errorf("null key parsed as %q", *p.ReleasePublicKey)
	}
	if d := p.Dev(); d.ReleasePublicKey != nil {
		t.Errorf("Dev gave a null key the value %q; it has no development value", *d.ReleasePublicKey)
	}

	key := base64.StdEncoding.EncodeToString(newKey(t))
	p = devParse(t, mutate(t, validDoc, func(m map[string]any) { m["release_public_key"] = key }))
	wantStr(t, "release_public_key", p.ReleasePublicKey, key)
	d := p.Dev()
	wantStr(t, "dev release_public_key", d.ReleasePublicKey, key)
	if d.ReleasePublicKey == p.ReleasePublicKey {
		t.Error("Dev shares the key pointer with its input")
	}
}

func TestF05_S03b_ReleaseKey_MalformedRejected(t *testing.T) {
	pub := newKey(t)
	std := base64.StdEncoding.EncodeToString(pub)
	var withSlash []byte
	for withSlash == nil {
		k := newKey(t)
		if strings.ContainsAny(base64.StdEncoding.EncodeToString(k), "+/") {
			withSlash = k
		}
	}
	for name, v := range map[string]any{
		"not base64":       "not a key!",
		"31 bytes":         base64.StdEncoding.EncodeToString(pub[:31]),
		"33 bytes":         base64.StdEncoding.EncodeToString(append(append([]byte{}, pub...), 0)),
		"unpadded":         strings.TrimRight(std, "="),
		"embedded break":   std[:10] + "\n" + std[10:],
		"url-safe":         base64.URLEncoding.EncodeToString(withSlash),
		"empty":            "",
		"leading space":    " " + std,
		"non-zero pad bit": std[:42] + string(rune(std[42]+1)) + "=",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(mutate(t, validDoc, func(m map[string]any) { m["release_public_key"] = v }))
			if err == nil || !strings.Contains(err.Error(), "release_public_key") {
				t.Errorf("err = %v, want a release_public_key error", err)
			}
		})
	}
	if _, err := Parse(mutate(t, validDoc, func(m map[string]any) { m["release_public_key"] = 7 })); err == nil {
		t.Error("a number must not parse as a key")
	}
}
