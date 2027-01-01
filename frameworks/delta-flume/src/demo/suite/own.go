package suite

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/permission"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// Own builds and tests a real Go project in a sandbox: folder, as it is
// committed. The door allows the modules that its go.sum has.
func Own(ctx context.Context, t box.Tool, name string, spec box.Spec, folder string) (string, error) {
	sums, err := os.ReadFile(filepath.Join(folder, "go.sum"))
	if err != nil {
		return "", err
	}
	pack, err := exec.CommandContext(ctx, "git", "-C", folder, "archive", "HEAD", ".").Output()
	if err != nil {
		return "", err
	}
	log := new(Log)
	s, err := session.Open(ctx, t, name, spec, session.Way{Rules: permission.Packages(sums), Log: log})
	if err != nil {
		return "", err
	}
	defer s.Remove()
	if out, code, err := box.Run(ctx, t, name, nil, bytes.NewReader(pack), "sh", "-c", "mkdir -p /work/own && tar x -C /work/own"); err != nil || code != 0 {
		return "", fail("%v %s", err, short(out))
	}
	w := &World{Session: s, Log: log}
	out, err := w.must(ctx, `cd /work && v=$(awk '$1=="go"{print $2}' own/go.mod) && curl -sSfL https://go.dev/dl/go$v.linux-$(dpkg --print-architecture).tar.gz | tar xz && export PATH=$PATH:/work/go/bin GOPATH=/work/gopath && cd own && (go mod download && go vet ./...) >/work/own.log 2>&1 && go test ./... 2>&1 | tee -a /work/own.log | grep -E '^(ok|FAIL|---)' | awk '{print $1}' | sort | uniq -c | tr '\n' ' '; grep -E '^(--- FAIL|FAIL|panic)' /work/own.log | head -12 | tr '\n' ';'`)
	if err != nil {
		more, _, _ := w.Sh(ctx, "tail -5 /work/own.log")
		return "", fail("%v %s", err, short(more))
	}
	return out, nil
}
