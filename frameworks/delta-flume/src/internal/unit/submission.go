package unit

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

const maxKey = 300

// Check says everything that is wrong with what a trigger filled in. It does
// not look at the two fields the server fills in, TriggeredBy and TriggeredAt.
func (s Submission) Check() error {
	var wrong []error
	if _, err := ParseKey(s.Key.String()); err != nil {
		wrong = append(wrong, err)
	}
	// ParseKey does not check these, because it also reads stored keys.
	if len(s.Key.String()) > maxKey {
		wrong = append(wrong, fmt.Errorf("the key is longer than %d characters", maxKey))
	}
	if strings.ContainsFunc(s.Key.Subject, func(r rune) bool { return !unicode.IsPrint(r) }) {
		wrong = append(wrong, fmt.Errorf("key %q: the subject has a character that cannot be printed", s.Key))
	}
	if strings.TrimSpace(s.Message) == "" {
		wrong = append(wrong, errors.New("the message is empty"))
	}
	if _, ok := priorityNames[s.Priority]; !ok {
		wrong = append(wrong, errors.New("the priority is missing: want low, normal, high or critical"))
	}
	if !nameRE.MatchString(s.TriggerName) {
		wrong = append(wrong, fmt.Errorf("trigger name %q must match %s; a one-off is \"manual\"", s.TriggerName, nameRE))
	}
	return errors.Join(wrong...)
}
