package unit

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	if err := submission("lodash 4.17.20 → 4.17.21").Check(); err != nil {
		t.Errorf("a good submission was refused: %v", err)
	}
	for want, spoil := range map[string]func(*Submission){
		"key":          func(s *Submission) { s.Key.Project = "" },
		"longer than":  func(s *Submission) { s.Key.Subject = strings.Repeat("x", 300) },
		"printed":      func(s *Submission) { s.Key.Subject = "x\u009b2J\u202ey" },
		"message":      func(s *Submission) { s.Message = " \n" },
		"priority":     func(s *Submission) { s.Priority = 0 },
		"trigger name": func(s *Submission) { s.TriggerName = "Weekly scan" },
	} {
		s := submission("lodash 4.17.20 → 4.17.21")
		spoil(&s)
		if err := s.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a bad %s: got %v", want, err)
		}
	}
	// A caller sees everything that is wrong at once.
	if err := (Submission{}).Check(); strings.Count(err.Error(), "\n") != 3 {
		t.Errorf("an empty submission: want four problems, got %v", err)
	}
}
