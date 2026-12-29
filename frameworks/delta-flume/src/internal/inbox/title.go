package inbox

import (
	"strings"
	"unicode"

	"github.com/jonaswahringer/delta-flume/src/internal/schedule"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// longestTitle is how many characters of a message fit into a title.
const longestTitle = 50

// title names a unit in the words it was handed in with: the first sentence of
// its message. The subject of its key is made for programs, and only stands in
// when there is no message.
func title(key unit.Key, message string) string {
	if key.Subject == schedule.Subject {
		return "Regular round of " + key.Instance
	}
	line, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	line = strings.TrimSpace(strings.TrimLeft(line, "#*->• "))
	if line == "" {
		return key.Subject
	}
	return shorten(sentence(line), longestTitle)
}

// sentence is the first one of a line, without its full stop. A dot inside a
// version or an abbreviation like "e.g. this" does not end it.
func sentence(line string) string {
	runes := []rune(line)
	for i := 1; i+2 < len(runes); i++ {
		if strings.ContainsRune(".!?", runes[i]) && unicode.IsSpace(runes[i+1]) && !unicode.IsLower(runes[i+2]) {
			line = string(runes[:i+1])
			break
		}
	}
	if strings.HasSuffix(line, "..") {
		return line
	}
	return strings.TrimSuffix(line, ".")
}

// shorten cuts a text after a word.
func shorten(text string, most int) string {
	runes := []rune(text)
	if len(runes) <= most {
		return text
	}
	cut := string(runes[:most])
	if space := strings.LastIndexFunc(cut, unicode.IsSpace); space > 0 {
		cut = cut[:space]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}
