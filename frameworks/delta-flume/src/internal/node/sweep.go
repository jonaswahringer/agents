package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/lock"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
)

// sweepEvery is how often the node looks for what can go.
var sweepEvery = time.Minute

// held are the branches of the units that have a folder here.
func (n *Node) held() (branches []string) {
	entries, err := os.ReadDir(n.runs())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		n.Log.Warn("cannot list the units' folders", "error", err)
	}
	for _, one := range entries {
		if one.IsDir() { // and not a link to one
			branches = append(branches, branchOf(one.Name()))
		}
	}
	return branches
}

// sweep cleans up in the background. Everything of a finished unit goes. The
// others keep their work, and those that no agent works on lose what can be
// made again while the disk is nearly full.
func (n *Node) sweep(ctx context.Context, held []string) {
	if time.Since(n.swept) < sweepEvery || !n.sweeps.CompareAndSwap(false, true) {
		return
	}
	n.swept = time.Now()
	n.sweeping.Go(func() {
		defer n.sweeps.Store(false)
		var others []place
		for _, branch := range held {
			if ctx.Err() != nil {
				return
			}
			p := n.place(branch)
			if n.alone(p, n.over(p), func(still func() bool) {
				if err := p.discard(ctx, still); err != nil {
					n.Log.Warn("cannot remove the folder of a finished unit", "branch", branch, "error", err)
				}
			}) {
				continue
			}
			others = append(others, p)
			if err := remove(p.trash()); err != nil { // the node ended halfway
				n.Log.Warn("cannot empty the trash of a unit", "branch", branch, "error", err)
			}
		}
		cleared, err := makeRoom(ctx, others, func() (bool, error) {
			free, err := freeSpace(n.runs())
			return free < n.MinFree, err
		}, func(p place) (moved bool, err error) {
			n.alone(p, n.waits(p), func(still func() bool) { moved, err = p.moveOut(ctx, still) })
			return moved, err
		})
		if err != nil {
			n.Log.Warn("cannot make room on the disk", "error", err)
		}
		if cleared > 0 {
			n.Log.Info("the disk was nearly full; removed what waiting units can make again", "units", cleared)
		}
	})
}

// over and waits are what a sweep asks before it removes everything of a unit,
// or what can be made again. Both go by the server's last answer, and need mu.
func (n *Node) over(p place) func() bool {
	return func() bool { return n.finished[p] && !n.busy[p] }
}

func (n *Node) waits(p place) func() bool {
	return func() bool { return !n.busy[p] }
}

// alone calls clean when it may, and lets no agent start in the unit's folder
// meanwhile. The server can need the unit again before clean has removed
// anything, so clean asks once more whether it still may.
func (n *Node) alone(p place, may func() bool, clean func(still func() bool)) bool {
	n.mu.Lock()
	ok := may()
	if ok {
		n.cleaning = p
	}
	n.mu.Unlock()
	if !ok {
		return false
	}
	clean(func() bool {
		n.mu.Lock()
		defer n.mu.Unlock()
		return may()
	})
	n.mu.Lock()
	n.cleaning = place{}
	n.mu.Unlock()
	return true
}

// makeRoom removes what waiting units can make again while the disk is nearly
// full, and says of how many. The one that was used longest ago goes first. It
// looks at the disk after each, because files can share their space with others,
// and then free less than their size.
func makeRoom(ctx context.Context, units []place, full func() (bool, error), moveOut func(place) (bool, error)) (cleared int, err error) {
	slices.SortFunc(units, func(a, b place) int { return a.used().Compare(b.used()) })
	var failed []error
	for _, p := range units {
		if is, err := full(); err != nil || !is || ctx.Err() != nil {
			failed = append(failed, err)
			break
		}
		moved, err := moveOut(p)
		if moved {
			cleared++
		}
		failed = append(failed, err, remove(p.trash()))
	}
	return cleared, errors.Join(failed...)
}

func freeSpace(folder string) (int64, error) {
	var disk syscall.Statfs_t
	err := syscall.Statfs(folder, &disk)
	return int64(disk.Bavail) * int64(disk.Bsize), err
}

// discard removes everything of a finished unit, and first ends what a node
// that crashed has left running there.
func (p place) discard(ctx context.Context, still func() bool) error {
	held, err := p.claim(ctx)
	if err != nil {
		return err
	}
	defer held.Close()
	if !still() {
		return nil
	}
	if p.ownTmp() != nil {
		// Without the other folder, nobody would find this one again.
		if err := remove(p.tmp()); err != nil {
			return err
		}
	}
	return remove(p.folder)
}

// moveOut moves what can be made again into the trash: what package managers
// have downloaded, and the folders that the project's .gitignore names. The task
// tells the agent to keep nothing else there. Removing it can take long, and the
// unit's next run need not wait for that.
func (p place) moveOut(ctx context.Context, still func() bool) (moved bool, err error) {
	held, err := lock.Take(p.lock())
	if errors.Is(err, lock.ErrHeld) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer held.Close()
	ignored, err := repo.Ignored(ctx, p.repo())
	if errors.Is(err, os.ErrNotExist) {
		err = nil // no run has got as far as a checkout
	}
	var out, gone []string
	for _, folder := range ignored {
		out, gone = append(out, filepath.Join(p.repo(), folder)), append(gone, folder)
	}
	if files, _ := os.ReadDir(p.cache()); len(files) > 0 {
		out, gone = append(out, p.cache()), append(gone, "what package managers keep outside your checkout")
	}
	if !still() {
		return false, err
	}
	// The agent hears of it even when the node ends halfway.
	if err := errors.Join(p.note(gone), os.MkdirAll(p.trash(), 0o700)); err != nil {
		return false, err
	}
	for i, folder := range out {
		if err := os.Rename(folder, filepath.Join(p.trash(), strconv.Itoa(i))); err != nil {
			return moved, err
		}
		moved = true
	}
	return moved, err
}

func (p place) trash() string { return filepath.Join(p.folder, "trash") }

// notes is a file with what was removed since the agent was last here.
func (p place) notes() string { return filepath.Join(p.folder, "removed") }

func (p place) note(gone []string) error {
	if len(gone) == 0 {
		return nil
	}
	before, err := os.ReadFile(p.notes())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	all := strings.Split(string(before), "\n")
	for _, one := range gone {
		if line := "- " + one; !slices.Contains(all, line) {
			all = append(all, line)
		}
	}
	return os.WriteFile(p.notes(), []byte(strings.TrimSpace(strings.Join(all, "\n"))), 0o600)
}

// missing tells an agent that goes on what is no longer there.
func (p place) missing() string {
	gone, err := os.ReadFile(p.notes())
	if err != nil {
		return ""
	}
	return "\n\nThis machine needed room while you were away, so these are gone. Download, install or build again what you need of them:\n\n" + string(gone)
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
