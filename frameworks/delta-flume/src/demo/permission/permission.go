// Package permission says what an agent may reach. That is written in sets, one
// small file each. A project names the ones it needs, and they add up.
package permission

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
)

// File is where a project names its sets, one in a line. It counts as it is on
// the default branch, so an agent cannot give itself more. A project without
// it gets every set for public packages.
const File = ".delta-flume/permissions"

// packages has a set for each public package registry.
//
//go:embed sets
var packages embed.FS

// set is one file.
type set struct {
	// Hosts are sites, and the requests that each takes, such as "GET /**".
	Hosts map[string][]string `yaml:"hosts"`
	// Sockets are services on this machine: the name that an agent uses, and
	// where the service listens. It gets every request, and decides itself.
	Sockets map[string]string `yaml:"sockets"`
	// Commands are files next to the set that belong on the agent's path, and
	// About is what the agent has to know.
	Commands []string `yaml:"commands"`
	About    string   `yaml:"about"`
}

// Sum is what sets add up to.
type Sum struct {
	Rules    []door.Rule
	Commands []string
	About    string
}

var (
	name    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	site    = regexp.MustCompile(`^([a-z0-9-]+\.)+[a-z]+$`)
	request = regexp.MustCompile(`^(GET|HEAD|POST|PUT|PATCH|DELETE) /\S*$`)
	service = regexp.MustCompile(`^[a-z0-9-]+\.internal$`)
)

// For adds up the sets of a project. folder has those that the owner of this
// node has made, and sums is the project's go.sum. An agent must not start
// when a set is missing or its service is not running.
func For(ctx context.Context, project *repo.Clone, folder string, sums []byte) (Sum, error) {
	text, err := project.Read(ctx, File)
	if errors.Is(err, fs.ErrNotExist) {
		return Sum{Rules: Packages(sums)}, nil
	} else if err != nil {
		return Sum{}, err
	}
	var sum Sum
	for one := range strings.FieldsSeq(string(text)) {
		if !name.MatchString(one) {
			return Sum{}, fmt.Errorf("%q in %s is no name of a permission set", one, File)
		}
		s, err := find(one, folder)
		if err == nil {
			err = sum.add(s, folder)
		}
		if err != nil {
			return Sum{}, fmt.Errorf("the permission set %s: %w", one, err)
		}
	}
	sum.Rules = golang(sum.Rules, sums)
	return sum, nil
}

// Packages are the sets for public packages. Nothing can be left there.
func Packages(sums []byte) []door.Rule {
	var sum Sum
	files, err := packages.ReadDir("sets")
	for _, f := range files {
		s, broken := find(strings.TrimSuffix(f.Name(), ".yaml"), "")
		err = errors.Join(err, broken, sum.add(s, ""))
	}
	if err != nil {
		panic(err) // they are part of this program
	}
	return golang(sum.Rules, sums)
}

// find reads a set of this node, or else one that comes with the program.
func find(name, folder string) (s set, err error) {
	text, err := []byte(nil), fs.ErrNotExist
	if folder != "" {
		text, err = os.ReadFile(filepath.Join(folder, name+".yaml"))
	}
	if errors.Is(err, fs.ErrNotExist) {
		text, err = packages.ReadFile(path.Join("sets", name+".yaml"))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return s, errors.New("this node does not have it")
	} else if err != nil {
		return s, err
	}
	in := yaml.NewDecoder(bytes.NewReader(text))
	in.KnownFields(true)
	return s, in.Decode(&s)
}

func (sum *Sum) add(s set, folder string) error {
	for _, host := range slices.Sorted(maps.Keys(s.Hosts)) {
		if host != door.Any && (!site.MatchString(host) || service.MatchString(host)) {
			return fmt.Errorf("%q is no site", host)
		}
		for _, one := range s.Hosts[host] {
			if !request.MatchString(one) {
				return fmt.Errorf("%q at %s is no request, such as GET /**", one, host)
			}
		}
		sum.rule(host).Allow = append(sum.rule(host).Allow, s.Hosts[host]...)
	}
	for _, host := range slices.Sorted(maps.Keys(s.Sockets)) {
		if !service.MatchString(host) || host == door.Node {
			return fmt.Errorf("%q is no name for a service here, such as database.internal", host)
		}
		at := s.Sockets[host]
		if below, ok := strings.CutPrefix(at, "~/"); ok {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			at = filepath.Join(home, below)
		}
		conn, err := net.DialTimeout("unix", at, time.Second)
		if err != nil {
			return fmt.Errorf("its service is not running: %w", err)
		}
		conn.Close()
		sum.rule(host).Socket = at
	}
	for _, file := range s.Commands {
		if filepath.Base(file) != file {
			return fmt.Errorf("the command %q is not next to it", file)
		}
		sum.Commands = append(sum.Commands, filepath.Join(folder, file))
	}
	if about := strings.TrimSpace(s.About); about != "" {
		sum.About += "\n\n" + about
	}
	return nil
}

// rule is the one for a host, new or from an earlier set.
func (sum *Sum) rule(host string) *door.Rule {
	i := slices.IndexFunc(sum.Rules, func(r door.Rule) bool { return r.Host == host })
	if i < 0 {
		i, sum.Rules = len(sum.Rules), append(sum.Rules, door.Rule{Host: host})
	}
	return &sum.Rules[i]
}
