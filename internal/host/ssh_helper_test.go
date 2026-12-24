//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

func (r *sshLab) helper(program string, request, result any) error {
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
	}, func(client *ssh.Client) error { return remote.Python(client, program, request, result) })
}
