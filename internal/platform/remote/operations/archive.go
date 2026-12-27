package operations

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/Yui100901/matrestra/internal/platform/remote"
)

// Archive streams a fixed-mode request. Accept the receipt only when the
// executor returns the exact header and successfully closes the SSH channel.
func Archive(client remote.Session, header any, body io.Reader) error {
	raw, err := json.Marshal(header)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return bundle.Stream(client, "archive", io.MultiReader(bytes.NewReader(raw), body, &archiveCommit{session: client}), func(r io.Reader) error {
		receipt, err := io.ReadAll(io.LimitReader(r, int64(len(raw)+1)))
		if err != nil || !bytes.Equal(receipt, raw) {
			return remote.ErrRemote
		}
		return nil
	})
}

// The executor only publishes after receiving this final marker. A revoked
// grant or truncated transfer cannot turn a staged file into a usable export.
type archiveCommit struct {
	session remote.Session
	sent    bool
}

func (c *archiveCommit) Read(p []byte) (int, error) {
	if c.sent {
		return 0, io.EOF
	}
	if err := c.session.Recheck(); err != nil {
		return 0, err
	}
	c.sent = true
	p[0] = 1
	return 1, nil
}
