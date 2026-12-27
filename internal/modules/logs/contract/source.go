// Package contract defines the provider-side log protocol. Browser cursors
// never contain provider coordinates, file names or journal positions.
package contract

import (
	"strings"

	"github.com/Yui100901/matrestra/api"
)

func Scope(v api.LogSource) api.Scope {
	return api.Scope{Project: "logs", Environment: v.Kind, Node: v.Target, Object: v.ID}
}

// Cursor is private to one source and frozen collection identity.
// Offset is a task, service or device sequence, or the byte offset in a file.
// Epoch names the file inode, boot, container instance or device connection.
// Bookmark carries the opaque journal cursor or a provider checkpoint.
type Cursor struct {
	Offset          int64
	Epoch, Bookmark string
}

// ValidHost validates the stored checkpoint before either SSH transport uses it.
func (c Cursor) ValidHost() bool {
	return c.Offset >= 0 && len(c.Epoch) <= 256 && len(c.Bookmark) <= 1024 &&
		!strings.ContainsAny(c.Bookmark, "\x00\r\n")
}

type Entry struct {
	At   int64
	Text string
}
type Batch struct {
	Next  Cursor
	Lines []Entry
	// Notice is a closed vocabulary, never an upstream error.
	Notice string
	More   bool
}

// HostRequest contains only an authorized host selector and a private
// checkpoint. The SSH target never receives a browser cursor or identity.
type HostRequest struct {
	Kind, Selector string
	Cursor         Cursor
}
