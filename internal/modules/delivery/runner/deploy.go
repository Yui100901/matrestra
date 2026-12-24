package runner

import (
	_ "embed"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

//go:embed deploy.py
var deployProgram string

type Transfer struct {
	Action, ID, Root, Service, Probe string
	Before, Expected                 api.DeployBaseline
	Content                          domain.Content
}

type Receipt struct {
	State  string
	Actual api.DeployBaseline
}

func Deploy(c *ssh.Client, in Transfer) (Receipt, error) {
	var out Receipt
	err := remote.Python(c, tree+"\n"+deployProgram, in, &out)
	return out, err
}
