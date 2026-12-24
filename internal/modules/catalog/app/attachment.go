package app

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"image/png"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

const attachmentLimit = 512 << 10

var reservedFile = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)

func plain(v string) bool {
	if !utf8.ValidString(v) {
		return false
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(v, "\r\n", "\n"), "\n") {
		if sanitize.Redact(line) != line {
			return false
		}
	}
	return true
}

// The name is display data only. Never form a path from it. Download clients
// receive an opaque attachment and must explicitly save it outside the DOM.
func attachment(name, content string) (string, []byte, error) {
	if name == "" && content == "" {
		return "", []byte{}, nil
	}
	if !label(name, 100) || strings.HasPrefix(name, ".") || strings.Contains(name, "..") || reservedFile.MatchString(name) ||
		strings.ContainsAny(name, "<>:\"/\\|?*") || strings.IndexFunc(name, func(r rune) bool { return unicode.In(r, unicode.Cf) }) >= 0 ||
		len(content) == 0 || len(content) > base64.StdEncoding.EncodedLen(attachmentLimit) {
		return "", nil, access.ErrInvalid
	}
	data, err := base64.StdEncoding.Strict().DecodeString(content)
	if err != nil || len(data) == 0 || len(data) > attachmentLimit {
		return "", nil, access.ErrInvalid
	}
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".txt", ".md":
		if plain(string(data)) {
			return "text/plain", data, nil
		}
	case ".png":
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err == nil && dimensions(cfg.Width, cfg.Height) {
			if _, err := png.Decode(bytes.NewReader(data)); err == nil {
				return "image/png", data, nil
			}
		}
	case ".jpg", ".jpeg":
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err == nil && dimensions(cfg.Width, cfg.Height) {
			if _, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
				return "image/jpeg", data, nil
			}
		}
	case ".pdf":
		// Require a PDF envelope and reject active or embedded content markers.
		// This is a file-type check, not a malware scanner. Never render inline.
		if bytes.HasPrefix(data, []byte("%PDF-")) && bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) &&
			bytes.Contains(data, []byte("startxref")) && bytes.Contains(data, []byte(" obj")) {
			for _, marker := range []string{"/JavaScript", "/JS", "/Launch", "/OpenAction", "/EmbeddedFile", "/RichMedia", "/Encrypt"} {
				if bytes.Contains(data, []byte(marker)) {
					return "", nil, access.ErrInvalid
				}
			}
			return "application/pdf", data, nil
		}
	}
	return "", nil, access.ErrInvalid
}

func dimensions(w, h int) bool {
	return w > 0 && h > 0 && w <= 8192 && h <= 8192 && w*h <= 8_000_000
}
