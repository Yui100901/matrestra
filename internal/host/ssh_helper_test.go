//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

func (r *sshLab) helper(program string, request, result any) error {
	return r.withFixture(func(client *ssh.Client) error { return remote.Python(client, program, request, result) })
}

// Fixed test commands only. Pass fixture names as data, never as shell source.
func (r *sshLab) readFixture(program string, args ...string) (string, error) {
	var data []byte
	for _, arg := range args {
		if strings.ContainsAny(arg, "\r\n") {
			return "", errors.New("invalid fixture argument")
		}
	}
	err := r.withFixture(func(client *ssh.Client) error {
		session, err := client.NewSession()
		if err != nil {
			return err
		}
		defer session.Close()
		session.Stdin = strings.NewReader(strings.Join(args, "\n") + "\n")
		data, err = session.Output("set -eu\n" + program)
		return err
	})
	return string(data), err
}

func (r *sshLab) withFixture(run func(*ssh.Client) error) error {
	var actor access.Subject
	var target contract.Target
	err := r.svc.Run(r.actor, "ssh.fixture", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		actor = a
		var err error
		target, err = r.svc.Freeze(ctx, tx, a, r.binding.NodeID)
		return err
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.actor, 10*time.Second)
	defer cancel()
	return r.svc.Connect(ctx, actor, target, func(ctx context.Context, tx *sql.Tx) error {
		return r.svc.Background(ctx, tx, actor, "ssh.use", api.Scope{Project: "inventory", Environment: "server", Node: r.binding.NodeID, Object: r.binding.NodeID})
	}, run)
}
