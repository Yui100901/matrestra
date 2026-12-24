package domain

import (
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

var target = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var journal = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,100}\.service$`)

func Valid(s api.LogSource) bool {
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

// Hide the entire matching line, including all continuation fragments. Unknown
// binary records, long lines and control sequences are never shown partially.
var sensitive = regexp.MustCompile(`(?i)(password|passphrase|passwd|pwd|secret|credential|token|bearer|authorization|cookie|private[ _-]?key|access[ _-]?key|api[ _-]?key|signature|session[ _-]?id|密钥|口令|密码|://[^ /]+@|[?&][^= ]+=|[a-zA-Z0-9+/=_-]{40,})`)

func Redact(line string) string {
	if len(line) > 2048 || !utf8.ValidString(line) || strings.IndexFunc(line, func(r rune) bool { return r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf)) }) >= 0 || sensitive.MatchString(line) {
		return "[已脱敏]"
	}
	return line
}
