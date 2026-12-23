package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// home is the folder flume keeps its files in: ~/.flume, or $FLUME_HOME.
type home string

func findHome() (home, error) {
	if dir := os.Getenv("FLUME_HOME"); dir != "" {
		dir, err := filepath.Abs(dir)
		return home(dir), err
	}
	dir, err := os.UserHomeDir()
	return home(filepath.Join(dir, ".flume")), err
}

func (h home) socket() string   { return filepath.Join(string(h), "flume.sock") }
func (h home) lock() string     { return filepath.Join(string(h), "lock") }
func (h home) database() string { return filepath.Join(string(h), "flume.db") }
func (h home) config() string   { return filepath.Join(string(h), "config.json") }

// config is what a human sets up on this machine.
type config struct {
	// Projects maps a project's name to a clone of it.
	Projects map[string]string `json:"projects"`
}

func (h home) readConfig() (c config, err error) {
	file, err := os.Open(h.config())
	if errors.Is(err, os.ErrNotExist) {
		return c, fmt.Errorf(`%s is missing; it names each project and its clone: {"projects": {"tiro": "/path/to/tiro"}}`, h.config())
	}
	if err != nil {
		return c, err
	}
	defer file.Close()
	body := json.NewDecoder(file)
	body.DisallowUnknownFields()
	if err := body.Decode(&c); err != nil {
		return c, fmt.Errorf("read %s: %w", h.config(), err)
	}
	for name, folder := range c.Projects {
		if !filepath.IsAbs(folder) {
			return c, fmt.Errorf("read %s: the folder of project %s, %q, must be a full path", h.config(), name, folder)
		}
	}
	return c, nil
}
