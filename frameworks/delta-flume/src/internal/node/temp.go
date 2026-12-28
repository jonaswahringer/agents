package node

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/jonaswahringer/delta-flume/src/internal/procs"
)

// temps is where the units' folders for temporary files are.
var temps = realTemps()

func realTemps() string {
	if real, err := filepath.EvalSymlinks("/tmp"); err == nil {
		return real
	}
	return "/tmp"
}

// tmp is the unit's folder for temporary files. It is not with the others,
// because its path must be short. Sockets do not work in a longer one, and
// Claude Code would use a folder instead that all its sessions share, where an
// agent could leave files for them.
func (p place) tmp() string {
	return filepath.Join(temps, fmt.Sprintf("dfl-%x", sha256.Sum256([]byte(p.folder)))[:14])
}

// makeTmp makes that folder. Everyone on this machine can write next to it, so
// one that is there already must be this user's own.
func (p place) makeTmp() error {
	if err := os.Mkdir(p.tmp(), 0o700); !errors.Is(err, os.ErrExist) {
		return err
	}
	info := p.ownTmp()
	if info == nil {
		return fmt.Errorf("%s is there already, and is not a folder of this user", p.tmp())
	}
	if info.Mode().Perm() == 0o700 {
		return nil
	}
	// The agent has opened it, so others can have put something in.
	if err := remove(p.tmp()); err != nil {
		return err
	}
	return os.Mkdir(p.tmp(), 0o700)
}

// ownTmp is what is known of that folder, or nil when it is not there, or is a
// link or someone else's.
func (p place) ownTmp() os.FileInfo {
	info, err := os.Lstat(p.tmp())
	if err != nil || !info.IsDir() {
		return nil
	}
	if owner, ok := info.Sys().(*syscall.Stat_t); !ok || int(owner.Uid) != os.Getuid() {
		return nil
	}
	return info
}

// clear ends what is still running in the unit's folders.
func (p place) clear() error {
	err := procs.Clear(p.folder)
	if p.ownTmp() != nil {
		err = errors.Join(err, procs.Clear(p.tmp()))
	}
	return err
}

// remove removes a folder with everything in it, also what is read-only, such
// as Go's module cache.
func remove(folder string) error {
	filepath.WalkDir(folder, func(path string, d os.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			os.Chmod(path, 0o700)
		}
		return nil
	})
	return os.RemoveAll(folder)
}
