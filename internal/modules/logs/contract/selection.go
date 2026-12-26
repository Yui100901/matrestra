package contract

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

func Levels() []string { return []string{"DEBUG", "INFO", "WARN", "ERROR", "FATAL"} }

type Selection struct {
	Field, Level, Contains string
	Seconds                int64
	Limit                  int
}

func (q Selection) Valid() bool {
	return q.Seconds >= 1 && q.Seconds <= 86400 && q.Limit >= 1 && q.Limit <= 100 &&
		slices.Contains(Levels(), q.Level) && len(q.Contains) <= 128 && q.Contains == strings.TrimSpace(q.Contains) &&
		strings.IndexFunc(q.Contains, unicode.IsControl) < 0 && sanitize.Redact(q.Contains) == q.Contains
}
