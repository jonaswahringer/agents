package access

import (
	"strings"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	now := time.Now()
	one, secret, err := New("macbook", Device, now)
	if err != nil {
		t.Fatal(err)
	}
	if one.Hash != Hash(secret) || strings.Contains(one.Hash, secret) || !strings.HasPrefix(secret, "dfl_device_") {
		t.Errorf("token %+v does not fit its secret", one)
	}
	if _, other, _ := New("macbook", Device, now); other == secret {
		t.Error("two tokens have the same secret")
	}
	for _, name := range []string{"", "Mac Book", "-x", "a/b", strings.Repeat("a", 64)} {
		if _, _, err := New(name, Device, now); err == nil {
			t.Errorf("name %q was accepted", name)
		}
	}
}

func TestParseKind(t *testing.T) {
	if k, err := ParseKind("script"); k != Script || err != nil {
		t.Errorf("script: %v, %v", k, err)
	}
	for _, s := range []string{"", "agent", "admin", "Device"} {
		if _, err := ParseKind(s); err == nil {
			t.Errorf("kind %q was accepted", s)
		}
	}
}

func TestBearer(t *testing.T) {
	for header, want := range map[string]string{
		"Bearer abc": "abc", "bearer abc": "abc", "": "", "abc": "", "Basic abc": "", "Bearer": "",
	} {
		if got := Bearer(header); got != want {
			t.Errorf("%q: got %q, want %q", header, got, want)
		}
	}
}
