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
var containerID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var containerName = regexp.MustCompile(`^name:[a-zA-Z0-9][a-zA-Z0-9_.-]{1,119}$`)
var journal = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,100}\.service$`)

func Valid(s api.LogSource) bool {
	if s.RetentionDays < 0 || s.RetentionDays > 30 || s.RetentionDays > 0 && (!s.Follow || !s.Enabled || s.Kind != "journal" && s.Kind != "container") {
		return false
	}
	if s.NotifyCollector && (!s.Enabled || s.Kind != "device") {
		return false
	}
	if strings.TrimSpace(s.Name) != s.Name || len(s.Name) == 0 || utf8.RuneCountInString(s.Name) > 80 || strings.IndexFunc(s.Name, unicode.IsControl) >= 0 || !target.MatchString(s.Target) {
		return false
	}
	switch s.Kind {
	case "service", "task", "build", "operation":
		return s.Selector == ""
	case "container":
		return containerID.MatchString(s.Selector) || containerName.MatchString(s.Selector)
	case "device":
		return target.MatchString(s.Selector)
	default:
		return ValidHost(s.Kind, s.Selector)
	}
}

// ValidHost is shared by the controller and the Linux reader.
func ValidHost(kind, selector string) bool {
	switch kind {
	case "file":
		if path.Clean(selector) != selector || !strings.HasPrefix(selector, "/var/log/") || len(selector) > 240 {
			return false
		}
		for _, part := range strings.Split(selector[9:], "/") {
			if !target.MatchString(part) {
				return false
			}
		}
		return true
	case "journal":
		return journal.MatchString(selector)
	}
	return false
}

func Redact(line string) string { return sanitize.Redact(line) }
