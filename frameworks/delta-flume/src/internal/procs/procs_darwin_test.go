package procs

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// slowLsof stands in for an lsof that prints a part and then hangs, as often as
// it is told, and works after that.
func slowLsof(t *testing.T, hangs int) {
	t.Helper()
	dir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
echo x >> %[1]s/calls
if [ $(wc -l < %[1]s/calls) -le %[2]d ]; then
	printf 'p1\nn/part\n'
	exec sleep 100
fi
exec /usr/sbin/lsof "$@"
`, dir, hangs)
	path := filepath.Join(dir, "lsof")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	usual, usually := lsof, patience
	t.Cleanup(func() { lsof, patience = usual, usually })
	lsof, patience = path, 2*time.Second
}

// These two change what every list uses, so they do not run in parallel.
func TestListTriesAgain(t *testing.T) {
	slowLsof(t, 1)
	all, err := list()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.pid == os.Getpid() {
			return
		}
	}
	t.Errorf("this process is missing among %d", len(all))
}

func TestPartOfAListIsAFailure(t *testing.T) {
	slowLsof(t, tries)
	patience = 300 * time.Millisecond // it never works here
	if all, err := list(); err == nil {
		t.Errorf("a list that was cut off counts as whole: %v", all)
	}
}
