package join

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
)

type tokens []access.Token

func (t *tokens) AddToken(_ context.Context, one access.Token) error {
	*t = append(*t, one)
	return nil
}
func (t *tokens) Tokens(context.Context) ([]access.Token, error) { return *t, nil }
func (t *tokens) Token(_ context.Context, hash string) (access.Token, error) {
	for _, one := range *t {
		if one.Hash == hash {
			return one, nil
		}
	}
	return access.Token{}, access.ErrUnknown
}

func TestRequests(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	have := &tokens{{Name: "mini", Kind: access.Device, Hash: "x"}}
	r := &Requests{Store: have, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }}
	ask := func(name, hash string) Request {
		t.Helper()
		one, err := r.Ask(name, hash)
		if err != nil {
			t.Fatal(err)
		}
		return one
	}
	state := func(hash string, want State, wantName string) {
		t.Helper()
		if got, name, err := r.State(t.Context(), hash); got != want || name != wantName || err != nil {
			t.Errorf("%s is %q as %q, %v, want %q as %q", hash, got, name, err, want, wantName)
		}
	}

	refused := ask("macbook", "refused")
	if _, err := r.Refuse(refused.ID, "iphone"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Allow(t.Context(), refused.ID, "iphone"); !errors.Is(err, ErrEnded) {
		t.Errorf("a refused computer can still be allowed: %v", err)
	}
	state("refused", Refused, "")

	// A request that was given up does not cost the next one its name.
	ask("macbook", "given up")
	state("given up", Waiting, "")
	for hash, want := range map[string]string{"macbook": "macbook", "mini": "mini-2"} {
		token, err := r.Allow(t.Context(), ask(hash, hash).ID, "iphone")
		if err != nil || token.Name != want || token.Kind != access.Device || token.Hash != hash {
			t.Errorf("the token of %s is %+v, %v", hash, token, err)
		}
		state(hash, Allowed, want)
	}
	state("nobody", Ended, "")

	for i := len(r.open); i < most; i++ {
		ask("more", fmt.Sprint(i))
	}
	if _, err := r.Ask("late", "late"); !errors.Is(err, ErrFull) {
		t.Errorf("there is no limit: %v", err)
	}
	now = now.Add(lasts + time.Second)
	ask("late", "late")
}
