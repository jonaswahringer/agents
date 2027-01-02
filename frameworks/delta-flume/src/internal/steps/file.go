package steps

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Load reads how far a unit is. One without a file has not begun.
func Load(file string) (p Progress, err error) {
	text, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(text, &p)
}

// Save writes how far a unit is. Whatever happens meanwhile, the file says
// either that or what it said before.
func (p Progress) Save(file string) error {
	text, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	half, err := os.CreateTemp(filepath.Dir(file), "steps-*.new")
	if err != nil {
		return err
	}
	defer os.Remove(half.Name())
	_, err = half.Write(text)
	if err := errors.Join(err, half.Sync(), half.Close()); err != nil {
		return err
	}
	return os.Rename(half.Name(), file)
}
