package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

func journalArgs(unit, bookmark string) []string {
	args := []string{"--no-pager", "--quiet", "--output=json", "--unit", unit}
	if bookmark != "" {
		return append(args, "--cursor", bookmark)
	}
	return append(args, "--lines", "64")
}

func journalBatch(unit string, b *contract.Batch) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", journalArgs(unit, b.Next.Bookmark)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	err = journalRows(pipe, b)
	if err != nil || b.More {
		// Stop at the lookahead record without advancing past it.
		cancel()
		_ = pipe.Close()
		_ = cmd.Wait()
		return err
	}
	return cmd.Wait()
}

type journalRow struct {
	Cursor    string          `json:"__CURSOR"`
	Epoch     string          `json:"_BOOT_ID"`
	Timestamp json.Number     `json:"__REALTIME_TIMESTAMP"`
	Message   json.RawMessage `json:"MESSAGE"`
}

func journalRows(input io.Reader, b *contract.Batch) error {
	in := bufio.NewReaderSize(input, maxChunk)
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
			return target.ErrUnsafe
		}
		if row == 0 && bookmark != "" {
			if item.Cursor == bookmark {
				continue
			}
			b.Notice = "gap"
		}
		if len(b.Lines) == maxRows {
			b.More = true
			return nil
		}
		if b.Next.Epoch != "" && item.Epoch != b.Next.Epoch {
			b.Notice = "rotation"
		}
		ts, err := item.Timestamp.Int64()
		if err != nil || ts < 0 {
			return target.ErrUnsafe
		}
		b.Next.Epoch, b.Next.Bookmark = item.Epoch, item.Cursor
		var text *string
		value := masked
		if json.Unmarshal(item.Message, &text) == nil && text != nil && utf8.RuneCountInString(*text) <= maxLine {
			value = *text
		}
		b.Lines = append(b.Lines, contract.Entry{At: ts / 1000, Text: value})
	}
}
