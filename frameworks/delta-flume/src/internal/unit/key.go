package unit

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
)

// Key names a unit: <vessel>/<project>/<instance>/<subject>, for example
// maintenance/tiro/dependencies/lodash. It leaves out whatever changes from
// one message to the next, such as a version, so they all reach the same unit.
type Key struct {
	Vessel  string
	Project string
	// Instance is the vessel instance that owns the unit in its project, such
	// as dependencies.
	Instance string
	// Subject may contain slashes, as in @types/node.
	Subject string
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// ValidName says whether a vessel, project, instance or trigger can have this
// name.
func ValidName(s string) bool { return nameRE.MatchString(s) }

// ParseKey reads a key and rejects one that is not in the framework's form.
func ParseKey(s string) (Key, error) {
	parts := strings.SplitN(s, "/", 4)
	if len(parts) != 4 {
		return Key{}, fmt.Errorf("key %q: want <vessel>/<project>/<instance>/<subject>", s)
	}
	k := Key{Vessel: parts[0], Project: parts[1], Instance: parts[2], Subject: parts[3]}
	for _, f := range []struct{ name, value string }{
		{"vessel", k.Vessel}, {"project", k.Project}, {"instance", k.Instance},
	} {
		if !nameRE.MatchString(f.value) {
			return Key{}, fmt.Errorf("key %q: %s %q must match %s", s, f.name, f.value, nameRE)
		}
	}
	for _, part := range strings.Split(k.Subject, "/") {
		if part == "" {
			return Key{}, fmt.Errorf("key %q: subject has an empty part", s)
		}
	}
	for _, r := range k.Subject {
		if r <= ' ' || r == 0x7f {
			return Key{}, fmt.Errorf("key %q: subject has a space or control character", s)
		}
	}
	return k, nil
}

func (k Key) String() string {
	return k.Vessel + "/" + k.Project + "/" + k.Instance + "/" + k.Subject
}

// MarshalText writes a key as its string, so JSON shows one string and not
// four fields.
func (k Key) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

func (k *Key) UnmarshalText(text []byte) error {
	parsed, err := ParseKey(string(text))
	if err != nil {
		return err
	}
	*k = parsed
	return nil
}

// Branch is where an agent works on the unit, for example
// vessel/maintenance/dependencies/lodash-1f0c9a3e-3. The middle part tells
// units apart whose subjects look the same once they are safe for git. The
// number is the run the work began in: once it is merged or turned down, new
// work gets a new branch.
func (k Key) Branch(run int) string {
	sum := sha256.Sum256([]byte(k.String()))
	return fmt.Sprintf("vessel/%s/%s/%s-%x-%d", refPart(k.Vessel), refPart(k.Instance), refPart(k.Subject), sum[:4], run)
}

var notForRefs = regexp.MustCompile(`[^a-z0-9]+`)

// refPart is a readable part of a branch name that every git and every file
// system takes.
func refPart(s string) string {
	s = notForRefs.ReplaceAllString(strings.ToLower(s), "-")
	return strings.Trim(s[:min(len(s), 40)], "-")
}
