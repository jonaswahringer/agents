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
	ask := func(name, hash, want string) Request {
		t.Helper()
		one, err := r.Ask(t.Context(), name, hash)
		if err != nil || one.Name != want {
			t.Fatalf("asking as %s: got %+v, %v, want the name %s", name, one, err, want)
		}
		return one
	}

	// Two computers never get one name, also when they ask at the same time.
	ask("mini", "a", "mini-2")
	b := ask("mini", "b", "mini-3")
	if _, err := r.Refuse(b.ID, "iphone"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Allow(t.Context(), b.ID, "iphone"); !errors.Is(err, ErrEnded) {
		t.Errorf("a refused computer can still be allowed: %v", err)
	}
	c := ask("mini", "c", "mini-3")
	if _, err := r.Allow(t.Context(), c.ID, "iphone"); err != nil {
		t.Fatal(err)
	}
	if got := (*have)[1]; got.Kind != access.Device || got.Name != "mini-3" || got.Hash != "c" {
		t.Errorf("the token is %+v", got)
	}

	for i := len(r.open); i < most; i++ {
		ask(fmt.Sprintf("n%d", i), fmt.Sprint(i), fmt.Sprintf("n%d", i))
	}
	if _, err := r.Ask(t.Context(), "late", "late"); !errors.Is(err, ErrFull) {
		t.Errorf("there is no limit: %v", err)
	}
	now = now.Add(lasts + time.Second)
	ask("late", "late", "late")
}
