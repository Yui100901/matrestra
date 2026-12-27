package runner

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

//go:embed deploy.py
var deployProgram string

type Transfer struct {
	Action, ID, Root, Service, Probe string
	Before, Expected                 api.DeployBaseline
	Content                          io.Reader `json:"-"`
}

type Receipt struct {
	State, Reason string
	Actual        api.DeployBaseline
}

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
	err = remote.PythonStream(c, tree+"\n"+deployProgram, input, func(r io.Reader) error {
		body, err := io.ReadAll(io.LimitReader(r, (64<<10)+1))
		if err != nil || len(body) > 64<<10 || json.Unmarshal(body, &out) != nil {
			return remote.ErrRemote
		}
		return nil
	})
	return out, err
}
