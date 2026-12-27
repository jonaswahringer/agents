package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jonaswahringer/delta-flume/src/internal/client"
)

// home is the folder delta-flume keeps its files in: ~/.delta-flume, or
// $DELTA_FLUME_HOME.
type home string

func findHome() (home, error) {
	if dir := os.Getenv("DELTA_FLUME_HOME"); dir != "" {
		dir, err := filepath.Abs(dir)
		return home(dir), err
	}
	dir, err := os.UserHomeDir()
	return home(filepath.Join(dir, ".delta-flume")), err
}

// The server's files.
func (h home) lock() string     { return filepath.Join(string(h), "server", "lock") }
func (h home) database() string { return filepath.Join(string(h), "server", "delta-flume.db") }
func (h home) clones() string   { return filepath.Join(string(h), "server", "clones") }

// connectionFile says which server this machine's commands use.
func (h home) connectionFile() string { return filepath.Join(string(h), "connection.json") }

// connection is a server and the token to use there.
type connection struct {
	Server string `json:"server"`
	Token  string `json:"token"`
}

// errNotConnected: there is no connection yet.
var errNotConnected = errors.New("this machine is not connected to a server; run: delta-flume connect")

func (h home) readConnection() (c connection, err error) {
	text, err := os.ReadFile(h.connectionFile())
	if errors.Is(err, os.ErrNotExist) {
		return c, errNotConnected
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(text, &c); err != nil {
		return c, fmt.Errorf("read %s: %w", h.connectionFile(), err)
	}
	return c, nil
}

// writeConnection saves a connection so that only its owner can read it. The
// file is replaced in one step, so it is never half written.
func (h home) writeConnection(c connection) error {
	text, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(string(h), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(string(h), "connection-*") // has mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(append(text, '\n'))
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), h.connectionFile())
}

// dial returns a client for the server this machine is connected to. A script
// that has no home sets DELTA_FLUME_SERVER and DELTA_FLUME_TOKEN instead.
func dial() (*client.Client, error) {
	c := connection{os.Getenv("DELTA_FLUME_SERVER"), os.Getenv("DELTA_FLUME_TOKEN")}
	switch {
	case (c.Server == "") != (c.Token == ""):
		return nil, errors.New("set both DELTA_FLUME_SERVER and DELTA_FLUME_TOKEN, or neither")
	case c.Server == "":
		home, err := findHome()
		if err != nil {
			return nil, err
		}
		if c, err = home.readConnection(); err != nil {
			return nil, err
		}
	}
	return client.New(c.Server, c.Token)
}
