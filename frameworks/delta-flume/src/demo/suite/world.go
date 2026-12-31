// Package suite tries a sandbox in many situations, from simple to nasty.
package suite

import (
	"bytes"
	"context"
	"sync"

	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// The logins. The sandbox may only ever see the first.
const (
	Placeholder = "placeholder-of-this-run"
	RealLogin   = "decoy-that-stands-for-the-real-login"
	pass        = "pass-of-this-run"
)

// Env is what every program in the sandbox gets.
var Env = append(append([]string{}, session.Env...), "DELTA_FLUME_PASS="+pass)

// Log is what the door writes.
type Log struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *Log) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.text.Write(p) }

// Text is everything so far.
func (l *Log) Text() []byte { l.mu.Lock(); defer l.mu.Unlock(); return bytes.Clone(l.text.Bytes()) }

// Sh runs a line of shell in the sandbox.
func (w *World) Sh(ctx context.Context, line string, env ...string) (string, int, error) {
	return w.Session.Sh(ctx, line, append([]string{"DELTA_FLUME_PASS=" + pass}, env...)...)
}
