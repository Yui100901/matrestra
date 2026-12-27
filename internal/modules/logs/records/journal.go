// Package records decodes bounded host log records on either side of SSH.
package records

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
)

const (
	MaxRows  = 128
	MaxChunk = 64 << 10
	MaxLine  = 2048
	Masked   = "[已脱敏]"
)

var errRecord = errors.New("invalid journal record")

type journalRow struct {
	Cursor    string          `json:"__CURSOR"`
	Epoch     string          `json:"_BOOT_ID"`
	Timestamp json.Number     `json:"__REALTIME_TIMESTAMP"`
	Message   json.RawMessage `json:"MESSAGE"`
}

// Journal reads a bounded batch including a cursor match and one lookahead.
// The lookahead is never committed to the returned cursor.
func Journal(input io.Reader, b *contract.Batch) error {
	in := bufio.NewReaderSize(input, MaxChunk)
	bookmark := b.Next.Bookmark
	for row := 0; ; row++ {
		raw, err := in.ReadSlice('\n')
		if errors.Is(err, io.EOF) && len(raw) == 0 {
			if row == 0 && bookmark != "" {
				b.Notice = "gap"
				b.Next.Epoch, b.Next.Bookmark = "", ""
			}
			return nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		var item journalRow
		if !utf8.Valid(raw) || json.Unmarshal(raw, &item) != nil || item.Cursor == "" || len(item.Cursor) > 1024 ||
			strings.ContainsAny(item.Cursor, "\x00\r\n") || len(item.Epoch) > 256 {
			return errRecord
		}
		if row == 0 && bookmark != "" {
			if item.Cursor == bookmark {
				continue
			}
			b.Notice = "gap"
		}
		if len(b.Lines) == MaxRows {
			b.More = true
			return nil
		}
		if b.Next.Epoch != "" && item.Epoch != b.Next.Epoch {
			b.Notice = "rotation"
		}
		ts, err := item.Timestamp.Int64()
		if err != nil || ts < 0 {
			return errRecord
		}
		b.Next.Epoch, b.Next.Bookmark = item.Epoch, item.Cursor
		var text *string
		value := Masked
		if json.Unmarshal(item.Message, &text) == nil && text != nil && utf8.RuneCountInString(*text) <= MaxLine {
			value = *text
		}
		b.Lines = append(b.Lines, contract.Entry{At: ts / 1000, Text: value})
	}
}
