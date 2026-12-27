package domain

import (
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

var target = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var journal = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,100}\.service$`)

func Valid(s api.LogSource) bool {
	if s.NotifyCollector && (!s.Enabled || s.Kind != "device") {
		return false
	}
	if strings.TrimSpace(s.Name) != s.Name || len(s.Name) == 0 || utf8.RuneCountInString(s.Name) > 80 || strings.IndexFunc(s.Name, unicode.IsControl) >= 0 || !target.MatchString(s.Target) {
		return false
	}
	switch s.Kind {
	case "service", "task", "build", "operation":
		return s.Selector == ""
	case "container", "device":
		return target.MatchString(s.Selector)
	case "file":
		if path.Clean(s.Selector) != s.Selector || !strings.HasPrefix(s.Selector, "/var/log/") || len(s.Selector) > 240 {
			return false
		}
		for _, part := range strings.Split(s.Selector[9:], "/") {
			if !target.MatchString(part) {
				return false
			}
		}
		return true
	case "journal":
		return journal.MatchString(s.Selector)
	}
	return false
}

func Redact(line string) string { return sanitize.Redact(line) }
