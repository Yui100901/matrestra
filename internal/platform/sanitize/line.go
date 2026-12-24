package sanitize

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hide the entire matching line, including all continuation fragments. Unknown
// binary records, long lines and control sequences are never shown partially.
var sensitive = regexp.MustCompile(`(?i)(password|passphrase|passwd|pwd|secret|credential|token|bearer|authorization|cookie|private[ _-]?key|access[ _-]?key|api[ _-]?key|signature|session[ _-]?id|密钥|口令|密码|://[^ /]+@|[?&][^= ]+=|[a-zA-Z0-9+/=_-]{40,})`)

func Redact(line string) string {
	if len(line) > 2048 || !utf8.ValidString(line) || strings.IndexFunc(line, func(r rune) bool { return r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf)) }) >= 0 || sensitive.MatchString(line) {
		return "[已脱敏]"
	}
	return line
}
