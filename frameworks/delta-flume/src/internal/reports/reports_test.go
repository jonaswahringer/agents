package reports

import (
	"strings"
	"testing"
)

func TestPublish(t *testing.T) {
	c := Command{"sh", "-c", `echo "Published $1"; echo "URL: https://reports/x"; echo "Raw: https://reports/x/raw"`, "sh"}
	if url, err := c.Publish(t.Context(), "a file"); err != nil || url != "https://reports/x" {
		t.Errorf("got %q, %v", url, err)
	}
	for script, want := range map[string]string{"echo done": "printed no address", "echo no key >&2; exit 1": "no key"} {
		if _, err := (Command{"sh", "-c", script}).Publish(t.Context(), "x"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", script, err)
		}
	}
}
