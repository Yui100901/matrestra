// Package executor provides bounded host log reads on Linux.
package executor

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/domain"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

const (
	maxRows  = 128
	maxChunk = 64 << 10
	maxLine  = 2048
	masked   = "[已脱敏]"
)

func Read(input io.Reader, output io.Writer) error {
	var req contract.HostRequest
	if target.Request(input, &req) != nil || !domain.ValidHost(req.Kind, req.Selector) ||
		req.Cursor.Offset < 0 || len(req.Cursor.Epoch) > 256 || len(req.Cursor.Bookmark) > 1024 ||
		strings.ContainsAny(req.Cursor.Bookmark, "\x00\r\n") {
		return target.ErrUnsafe
	}
	b := contract.Batch{Next: req.Cursor, Lines: []contract.Entry{}}
	var err error
	switch req.Kind {
	case "file":
		err = fileBatch(req.Selector, &b)
	case "journal":
		err = journalBatch(req.Selector, &b)
	default:
		return target.ErrUnsafe
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(b)
}
