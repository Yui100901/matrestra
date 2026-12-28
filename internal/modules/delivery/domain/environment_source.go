package domain

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
)

// This is the dotenv format limit, independent of repository and artifact size.
const MaxEnvironmentFile = 64 << 10

// ParseEnvironment reads data, never shell code. A malformed line or unsafe
// value invalidates the whole source, even when a later line would override it.
func ParseEnvironment(raw []byte) (map[string]string, bool) {
	if len(raw) > MaxEnvironmentFile || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, false
	}
	text := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n")
	result := map[string]string{}
	for text != "" {
		line, rest, _ := strings.Cut(text, "\n")
		text = rest
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		key = strings.TrimSpace(key)
		if !ok || key == "__proto__" || key == "constructor" || key == "prototype" {
			return nil, false
		}
		value = strings.TrimSpace(value)
		if len(value) > 0 && (value[0] == 39 || value[0] == 34 || value[0] == 96) {
			quote := value[0]
			part, tail, closed := strings.Cut(value[1:], string(quote))
			if !closed {
				end := strings.IndexByte(text, quote)
				if end < 0 {
					return nil, false
				}
				part += "\n" + text[:end]
				tail, text, _ = strings.Cut(text[end+1:], "\n")
			}
			if extra := strings.TrimSpace(tail); extra != "" && !strings.HasPrefix(extra, "#") {
				return nil, false
			}
			value = part
			if quote == 34 {
				value = strings.ReplaceAll(value, "\\n", "\n")
			}
		} else {
			value, _, _ = strings.Cut(value, "#")
			value = strings.TrimSpace(value)
		}
		if !runtimeenv.Valid(key, value) {
			return nil, false
		}
		result[key] = value
	}
	return result, true
}
