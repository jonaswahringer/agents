package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/lock"
)

const (
	// keep is how long the folder of a finished unit stays after its last run,
	// and sweepEvery how often the node looks for older ones.
	keep       = 30 * 24 * time.Hour
	sweepEvery = 24 * time.Hour
)

// sweep removes old folders in the background, once a day. The work in the
// folder of a unit that can still go on may exist nowhere else, so those stay
// however old they are.
func (n *Node) sweep(ctx context.Context, unfinished []string) {
	if time.Since(n.swept) < sweepEvery {
		return
	}
	n.swept = time.Now()
	stay := map[string]bool{}
	for _, branch := range unfinished {
		stay[n.place(branch).folder] = true
	}
	n.sweeping.Go(func() {
		if err := sweep(ctx, n.runs(), stay, time.Now().Add(-keep)); err != nil {
			n.Log.Warn("cannot remove old folders", "error", err)
		}
	})
}

// sweep removes the folders that no run has used since a time, and that need
// not stay.
func sweep(ctx context.Context, runs string, stay map[string]bool, since time.Time) error {
	all, err := os.ReadDir(runs)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failed []error
	for _, one := range all {
		p := place{filepath.Join(runs, one.Name())}
		if ctx.Err() != nil {
			break
		}
		if stay[p.folder] || p.used().After(since) {
			continue
		}
		held, err := lock.Take(p.lock())
		if err != nil {
			continue // in use
		}
		// Go's module cache is read-only, and so cannot be removed as it is.
		filepath.WalkDir(p.cache(), func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				os.Chmod(path, 0o700)
			}
			return nil
		})
		failed = append(failed, os.RemoveAll(p.folder), held.Close())
	}
	return errors.Join(failed...)
}

// used is when the last run was in the folder. One that never got to its agent
// has no log.
func (p place) used() time.Time {
	info, err := os.Stat(p.log())
	if err != nil {
		info, err = os.Stat(p.folder)
	}
	if err != nil {
		return time.Now()
	}
	return info.ModTime()
}
