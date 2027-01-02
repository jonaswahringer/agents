// Package vessel reads the two files that say how a vessel works: the type,
// which comes with delta-flume, and the instance, which is in the project.
// Both are Markdown for the agent, with front matter for this program.
package vessel

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Ref names one version of a vessel type, such as maintenance@1.
type Ref struct {
	Type    string
	Version int
}

func (r Ref) String() string { return fmt.Sprintf("%s@%d", r.Type, r.Version) }

var refRE = regexp.MustCompile(`^([a-z0-9][a-z0-9._-]*)@([1-9][0-9]{0,5})$`)

func (r *Ref) UnmarshalText(text []byte) error {
	parts := refRE.FindSubmatch(text)
	if parts == nil {
		return fmt.Errorf("vessel %q: want a type and its version, such as maintenance@1", text)
	}
	r.Type = string(parts[1])
	r.Version, _ = strconv.Atoi(string(parts[2]))
	return nil
}

// Type is a vessel type: the rules that all its instances share.
type Type struct {
	Ref Ref
	// Outputs are the kinds of output its agents may hand in, and whether a
	// human has to decide on each.
	Outputs map[string]Decision
	// ReadsWeb: its agents may search the web, and read any public page.
	ReadsWeb bool
	// Text is the file without its front matter. The agent gets it.
	Text string
}

// Decision says whether a human has to decide on an output.
type Decision string

const (
	NeedsDecision Decision = "needs_decision"
	NotNeeded     Decision = "not_needed"
)

// ErrNoType: this version of the type does not exist.
var ErrNoType = errors.New("there is no such vessel type")

// ReadType reads a type from the folder that holds them. See vessels.Files.
func ReadType(from fs.FS, ref Ref) (t Type, err error) {
	file, err := fs.ReadFile(from, ref.String()+".md")
	if errors.Is(err, fs.ErrNotExist) {
		return t, fmt.Errorf("%w: %s", ErrNoType, ref)
	}
	if err != nil {
		return t, err
	}
	var head struct {
		Outputs  map[string]Decision `yaml:"outputs"`
		ReadsWeb bool                `yaml:"reads_web"`
	}
	text, err := split(file, &head)
	if err != nil {
		return t, fmt.Errorf("vessel type %s: %w", ref, err)
	}
	if len(head.Outputs) == 0 {
		return t, fmt.Errorf("vessel type %s: it names no outputs", ref)
	}
	for kind, decision := range head.Outputs {
		if decision != NeedsDecision && decision != NotNeeded {
			return t, fmt.Errorf("vessel type %s: output %s is %q, want %s or %s", ref, kind, decision, NeedsDecision, NotNeeded)
		}
	}
	return Type{Ref: ref, Outputs: head.Outputs, ReadsWeb: head.ReadsWeb, Text: text}, nil
}

// Instance is one vessel of a type in one project.
type Instance struct {
	Vessel Ref
	// Paused: its units wait in the queue.
	Paused bool
	// Allowance is how long one unit should take.
	Allowance time.Duration
	// Needs is what a machine must have to run its units, such as macos.
	Needs []string
	// Schedule is when its agent goes on a round. Other triggers can hand in
	// work at any time.
	Schedule Schedule
	// MayChangeCI: its agents may change what runs in the project's CI. That
	// runs with the project's secrets as soon as it is pushed, before a human
	// has seen it.
	MayChangeCI bool
	// Check is the project's own command that checks a change, such as npm test.
	// Only the default branch counts, so an agent cannot change it for itself.
	Check string
	// Text is the file without its front matter. The agent gets it.
	Text string
}

// DefaultAllowance is for an instance that names none.
const DefaultAllowance = 2 * time.Hour

// ParseInstance reads an instance file.
func ParseInstance(file []byte) (i Instance, err error) {
	head := struct {
		Vessel    *Ref   `yaml:"vessel"`
		Status    string `yaml:"status"`
		Allowance int    `yaml:"allowance_minutes"`
		Needs     words  `yaml:"needs"`
		CI        bool   `yaml:"may_change_ci"`
		Check     string `yaml:"check"`
		Schedule  string `yaml:"schedule"`
	}{Allowance: int(DefaultAllowance / time.Minute)}
	i.Text, err = split(file, &head)
	if err != nil {
		return i, err
	}
	if head.Vessel == nil {
		return i, errors.New("the front matter names no vessel, such as maintenance@1")
	}
	if head.Status != "active" && head.Status != "paused" {
		return i, fmt.Errorf("status is %q, want active or paused", head.Status)
	}
	if head.Allowance < 1 || head.Allowance > 24*60 {
		return i, fmt.Errorf("allowance_minutes is %d, want 1 to %d", head.Allowance, 24*60)
	}
	if head.Schedule != "" {
		if i.Schedule, err = ParseSchedule(head.Schedule); err != nil {
			return i, err
		}
	}
	for _, need := range head.Needs {
		if !wordRE.MatchString(need) {
			return i, fmt.Errorf("needs has %q, want words such as macos, or a list of them: [macos, docker]", need)
		}
	}
	i.Vessel, i.Paused, i.Needs, i.MayChangeCI = *head.Vessel, head.Status == "paused", head.Needs, head.CI
	i.Allowance, i.Check = time.Duration(head.Allowance)*time.Minute, strings.TrimSpace(head.Check)
	return i, nil
}

var wordRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// words is one word or a list of them.
type words []string

func (w *words) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*w = words{node.Value}
		return nil
	}
	return node.Decode((*[]string)(w))
}

var fence = []byte("---\n")

// split reads a file's front matter into head, and returns the text after it.
// It refuses fields that head does not have, so a misspelled one is noticed.
func split(file []byte, head any) (text string, err error) {
	file = bytes.ReplaceAll(file, []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(file, fence)
	if !ok {
		return "", errors.New("the file must start with front matter between two lines of ---")
	}
	front, body, ok := bytes.Cut(rest, append([]byte("\n"), fence...))
	if !ok {
		return "", errors.New("the front matter has no closing line of ---")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(front))
	decoder.KnownFields(true)
	if err := decoder.Decode(head); err != nil && err != io.EOF {
		return "", fmt.Errorf("read the front matter: %w", err)
	}
	return string(bytes.TrimSpace(body)) + "\n", nil
}
