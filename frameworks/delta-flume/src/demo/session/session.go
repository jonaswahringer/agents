// Package session is one sandbox with its door: everything the node needs to
// let an agent work in it.
package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
)

// Way is what a sandbox can reach.
type Way struct {
	Rules []door.Rule
	// Programs are files that the sandbox gets on its path, besides Parts.
	Programs []string
	// Node answers the agent's flume commands.
	Node http.Handler
	// Log gets one line for each request.
	Log io.Writer
}

// Session is one sandbox with its door.
type Session struct {
	Tool box.Tool
	Name string
	Way  Way
	link *exec.Cmd
	in   io.Closer
}

const (
	ca = "/work/.door/ca.pem"
	// Trust has the door's authority besides the usual ones.
	Trust = "/work/.door/all.pem"
	proxy = "http://127.0.0.1:3128"
)

// Parts is a folder with the programs that the node brings into every sandbox,
// so any image will do.
var Parts = os.Getenv("PARTS")

// Env makes every usual program use the door.
var Env = []string{
	"HTTPS_PROXY=" + proxy, "https_proxy=" + proxy, "HTTP_PROXY=" + proxy, "http_proxy=" + proxy,
	"NO_PROXY=localhost,127.0.0.1,::1", "no_proxy=localhost,127.0.0.1,::1",
	"NODE_USE_ENV_PROXY=1", "NODE_NO_WARNINGS=1", "NODE_EXTRA_CA_CERTS=" + ca,
	"SSL_CERT_FILE=" + Trust, "CURL_CA_BUNDLE=" + Trust, "GIT_SSL_CAINFO=" + Trust, "REQUESTS_CA_BUNDLE=" + Trust, "PIP_CERT=" + Trust, "CARGO_HTTP_CAINFO=" + Trust,
	"HOME=/work/.home", "PATH=/work/.door/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "TERM=dumb",
	"DELTA_FLUME_AGENT=http://" + door.Node,
}

// Open makes a sandbox and its door.
func Open(ctx context.Context, t box.Tool, name string, spec box.Spec, way Way) (*Session, error) {
	if err := box.Create(ctx, t, name, spec); err != nil {
		return nil, fmt.Errorf("create: %w", err)
	}
	s := &Session{Tool: t, Name: name, Way: way}
	if err := s.Connect(ctx); err != nil {
		s.Remove()
		return nil, err
	}
	return s, nil
}

// Wake goes on with a sandbox that sleeps.
func Wake(ctx context.Context, t box.Tool, name string, way Way) (*Session, error) {
	s := &Session{Tool: t, Name: name, Way: way}
	err := t.Start(ctx, name)
	if err == nil {
		err = s.Connect(ctx)
	}
	if err != nil {
		// It may be awake, even when Start says no because it was cut off.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("wake up: %w", err), s.Sleep(ctx))
	}
	return s, nil
}

// Connect opens the door.
func (s *Session) Connect(ctx context.Context) error {
	authority, err := door.NewAuthority()
	if err != nil {
		return err
	}
	if err := s.Put(ctx, ca, bytes.NewReader(authority.PEM)); err != nil {
		return err
	}
	if out, code, err := s.Sh(ctx, "mkdir -p /work/.home && cat /etc/ssl/certs/ca-certificates.crt "+ca+" > "+Trust); err != nil || code != 0 {
		return fmt.Errorf("trust the door: %w (%d): %s", err, code, out)
	}
	programs := slices.Clone(s.Way.Programs)
	for _, part := range []string{"link", "flume"} {
		programs = append(programs, filepath.Join(Parts, part))
	}
	for _, file := range programs {
		program, err := os.Open(file)
		if err != nil {
			return err
		}
		err = s.Put(ctx, "/work/.door/bin/"+filepath.Base(file), program)
		program.Close()
		if err != nil {
			return err
		}
	}
	s.link = s.Tool.Command(context.WithoutCancel(ctx), s.Name, nil, "/work/.door/bin/link")
	s.link.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // it stays until Disconnect
	s.link.WaitDelay = time.Second
	in, _ := s.link.StdinPipe()
	from, _ := s.link.StdoutPipe()
	ready := &waiter{want: "link: ready", seen: make(chan struct{})}
	s.link.Stderr = ready
	if err := s.link.Start(); err != nil {
		return err
	}
	s.in = in
	go door.New(authority, s.Way.Rules, s.Way.Node, s.Way.Log).Answer(door.Pipe{Reader: from, WriteCloser: in})
	select {
	case <-ready.seen:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(15 * time.Second):
		return fmt.Errorf("the pipe does not open: %s", ready.text.String())
	}
}

type waiter struct {
	want string
	text bytes.Buffer
	seen chan struct{}
	once sync.Once
}

func (w *waiter) Write(p []byte) (int, error) {
	if w.text.Len() > 4096 { // what comes from a sandbox has no end
		return len(p), nil
	}
	w.text.Write(p[:min(len(p), 4096)])
	if strings.Contains(w.text.String(), w.want) {
		w.once.Do(func() { close(w.seen) })
	}
	return len(p), nil
}

// Disconnect closes the door, as when the node dies.
func (s *Session) Disconnect() {
	if s.in != nil {
		s.in.Close()
		syscall.Kill(-s.link.Process.Pid, syscall.SIGKILL) // the tool may be a script around a program
		s.link.Wait()
		s.in = nil
	}
}

// Sleep stops the sandbox. Its files stay.
func (s *Session) Sleep(ctx context.Context) error {
	s.Disconnect()
	return s.Tool.Stop(ctx, s.Name)
}

// Remove removes the sandbox.
func (s *Session) Remove() error {
	s.Disconnect()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.Tool.Remove(ctx, s.Name)
}

// Put writes a file that can also run.
func (s *Session) Put(ctx context.Context, path string, content io.Reader) error {
	// It may be in use from before, so a new file takes its place.
	out, code, err := box.Run(ctx, s.Tool, s.Name, nil, content, "sh", "-c", `mkdir -p "${0%/*}" && cat > "$0.new" && chmod 755 "$0.new" && mv -f "$0.new" "$0"`, path)
	if err != nil || code != 0 {
		return fmt.Errorf("put %s into the sandbox: %w (%d): %s", path, err, code, out)
	}
	return nil
}

// Sh runs a line of shell in the sandbox.
func (s *Session) Sh(ctx context.Context, line string, env ...string) (string, int, error) {
	return box.Run(ctx, s.Tool, s.Name, append(append([]string{}, Env...), env...), nil, "bash", "-c", line)
}
