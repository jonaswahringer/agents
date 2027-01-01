package box

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// halfway keeps a sandbox that it could not start, as Podman does.
type halfway struct {
	Tool
	names []string
}

func (h *halfway) List(context.Context) ([]string, error) { return h.names, nil }
func (h *halfway) Create(_ context.Context, name string, _ Spec) error {
	h.names = append(h.names, name)
	return errors.New("no start")
}
func (h *halfway) Remove(ctx context.Context, name string) error {
	h.names = slices.DeleteFunc(h.names, func(n string) bool { return n == name })
	return ctx.Err()
}

func TestAFailedStartLeavesNothing(t *testing.T) {
	h := &halfway{names: []string{"other"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the node stops in the middle
	if err := Create(ctx, h, "new", Spec{}); err == nil || !slices.Equal(h.names, []string{"other"}) {
		t.Fatal(err, h.names)
	}
	// One that exists may have work in it.
	if err := Create(context.Background(), h, "other", Spec{}); err == nil || !slices.Equal(h.names, []string{"other"}) {
		t.Fatal(err, h.names)
	}
}
