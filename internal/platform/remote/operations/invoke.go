// Package operations embeds the single fixed program used by the two
// SSH adapters. Local log readers and non-SSH installations never import it.
package operations

import (
	"bytes"
	"embed"
	"encoding/json"
	"io"

	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

//go:embed payload
var images embed.FS
var bundle = remote.NewBundle(images)

// Invoke waits for both a complete bounded receipt and a successful SSH
// exit before publishing any result. Never retry an ambiguous outcome.
func Invoke(client *ssh.Client, mode string, request, response any) error {
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var reply []byte
	err = bundle.Stream(client, mode, bytes.NewReader(raw), func(r io.Reader) error {
		const limit = 1 << 20
		data, err := io.ReadAll(io.LimitReader(r, limit+1))
		if err != nil || len(data) > limit || len(data) == 0 || data[0] != '{' {
			return remote.ErrRemote
		}
		reply = data
		return nil
	})
	if err != nil {
		return err
	}
	if json.Unmarshal(reply, response) != nil {
		return remote.ErrRemote
	}
	return nil
}
