// Package wall says which files of this machine an agent's commands can use.
package wall

import (
	"os"
	"path/filepath"
	"slices"
)

// Wall is what keeps a command away from the rest of the machine. A sandbox of
// the operating system has to hold it up.
type Wall struct {
	// Closed are folders that a command cannot read, except for what is in
	// Open. Everything else can be read.
	Closed, Open []string
	// Writable are the only folders that it can write to.
	Writable []string
}

// Around is the wall around commands that can read and write in the given
// folders. It closes the private ones, besides those that hold something of a
// person's on every machine.
func Around(read, write, closed []string) Wall {
	return Wall{
		Closed:   private(closed),
		Open:     slices.Concat(read, write, certificates()),
		Writable: write,
	}
}

// private are the folders on this machine that can hold something of a
// person's: every home folder, what other programs put aside for a moment, the
// data and settings of services such as a database, and other disks.
//
// They are the real ones and not links to them. When the link /tmp is closed,
// Claude Code's shell cannot write the file in which it notes the folder it is
// in, and then every command that went well looks like one that failed.
func private(more []string) (folders []string) {
	home, _ := os.UserHomeDir()
	for _, folder := range append([]string{
		home, "/Users", "/home", "/root", "/tmp", "/var/tmp", "/var/folders", "/Volumes", "/mnt", "/media", "/srv",
		"/opt/homebrew/var", "/opt/homebrew/etc", "/usr/local/var", "/usr/local/etc", "/var/lib", "/var/log", "/var/backups",
	}, more...) {
		real, err := filepath.EvalSymlinks(folder)
		if err == nil && !slices.Contains(folders, real) {
			folders = append(folders, real)
		}
	}
	return folders
}

// certificates are what programs need of the closed folders to check whom they
// are talking to.
func certificates() (paths []string) {
	for _, pattern := range []string{"openssl*", "ca-certificates"} {
		for _, etc := range []string{"/opt/homebrew/etc", "/usr/local/etc"} {
			found, _ := filepath.Glob(filepath.Join(etc, pattern))
			paths = append(paths, found...)
		}
	}
	return paths
}
