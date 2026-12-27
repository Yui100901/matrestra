package runner

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

type Transfer = wire.Transfer
type Receipt = wire.Receipt

func Deploy(c *ssh.Client, in Transfer) (Receipt, error) {
	var out Receipt
	raw, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	var input io.Reader = bytes.NewReader(append(raw, '\n'))
	if in.Action == "stage" {
		if in.Content == nil {
			return out, remote.ErrRemote
		}
		input = io.MultiReader(input, in.Content)
	}
	err = bundle.Stream(c, "deploy", input, func(r io.Reader) error {
		body, err := io.ReadAll(io.LimitReader(r, (64<<10)+1))
		if err != nil || len(body) > 64<<10 || json.Unmarshal(body, &out) != nil {
			return remote.ErrRemote
		}
		return nil
	})
	return out, err
}
