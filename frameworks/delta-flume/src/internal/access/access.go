// Package access says who may call the server. Every caller has a token of
// its own, which can be taken away without touching the others.
package access

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Kind is what a token is for. It decides what the token opens.
type Kind string

const (
	// Device: one of the user's own computers or phones.
	Device Kind = "device"
	// Script: a scan or CI job. It can only hand in triggers.
	Script Kind = "script"
	// Node: a machine that runs agents.
	Node Kind = "node"
	// Browser: a browser that shows the inbox. Its token opens nothing else.
	Browser Kind = "browser"
)

// ParseKind reads the name of a kind that a user can make a token for.
func ParseKind(s string) (Kind, error) {
	switch k := Kind(s); k {
	case Device, Script, Node:
		return k, nil
	}
	return "", fmt.Errorf("kind %q: want device, script or node", s)
}

// Token is what the server keeps about a token: everything except the secret.
type Token struct {
	// Name is the caller's name, such as macbook. There is one token per name.
	Name      string    `json:"name"`
	Kind      Kind      `json:"kind"`
	CreatedAt time.Time `json:"created_at"`
	// Hash finds the token again when a caller shows the secret.
	Hash string `json:"-"`
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

var (
	// ErrTaken: there is a token with this name already.
	ErrTaken = errors.New("there is already a token with this name")
	// ErrUnknown: no token has this name or secret.
	ErrUnknown = errors.New("there is no such token")
	// ErrLast: without this token, nobody could manage the server.
	ErrLast = errors.New("this is the last device token, and without one nobody can manage the server")
)

// ErrName: a name has something in it that it cannot have.
var ErrName = errors.New("a name has small letters, digits and . _ - in it, such as macbook-2")

// CheckName returns nil when a machine can have this name.
func CheckName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("name %q: %w", name, ErrName)
	}
	return nil
}

// New makes a token. The secret is shown once and stored nowhere.
func New(name string, kind Kind, now time.Time) (token Token, secret string, err error) {
	if err := CheckName(name); err != nil {
		return token, "", err
	}
	secret = start(kind) + base64.RawURLEncoding.EncodeToString(random())
	return Token{Name: name, Kind: kind, CreatedAt: now, Hash: Hash(secret)}, secret, nil
}

// start is how every secret of a kind begins. It makes one easy to spot, for a
// person and for a secret scanner.
func start(kind Kind) string { return "dfl_" + string(kind) + "_" }

// IsSecretOf says whether a secret was made for this kind of token.
func IsSecretOf(kind Kind, secret string) bool { return strings.HasPrefix(secret, start(kind)) }

func random() []byte {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	return b
}

// Hash is what the server stores in place of a secret. A secret holds 256
// random bits, so nobody can guess it from its hash.
func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Bearer is the secret in an Authorization header, or "".
func Bearer(header string) string {
	scheme, secret, _ := strings.Cut(header, " ")
	if !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	return strings.TrimSpace(secret)
}
