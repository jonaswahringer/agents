package unit

import (
	"errors"
	"fmt"
	"strings"
)

// Check says everything that is wrong with what a trigger filled in. It does
// not look at the two fields the server fills in, TriggeredBy and TriggeredAt.
func (s Submission) Check() error {
	var wrong []error
	if _, err := ParseKey(s.Key.String()); err != nil {
		wrong = append(wrong, err)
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
