//go:build ops || complete

package host

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/reader"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	sshcontract "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

func attachHostLogs(ctx context.Context, s *logs.Service, init startup) error {
	remote, err := sshService(ctx, s.Runtime, init.master)
	if err != nil {
		return err
	}
	p := logs.Adapter{Module: "ssh", Resources: func(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) ([]access.ObjectCheck, error) {
		n, err := remote.Resolve(ctx, tx, space, v.Target)
		return []access.ObjectCheck{{Point: "nodes.read", Target: nodes.Scope(n.Node)}}, err
	},
		Freeze: func(ctx context.Context, tx *sql.Tx, a access.Subject, v api.LogSource) (string, error) {
			t, err := remote.Freeze(ctx, tx, a, v.Target)
			if err != nil {
				return "", err
			}
			raw, err := json.Marshal(t)
			sum := sha256.Sum256(raw)
			return hex.EncodeToString(sum[:]), err
		},
		Read: func(ctx context.Context, c logs.Collection, cur contract.Cursor, guard func(context.Context, *sql.Tx) error) (contract.Batch, error) {
			var t sshcontract.Target
			var b contract.Batch
			err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				if err := guard(ctx, tx); err != nil {
					return err
				}
				var err error
				t, err = remote.Freeze(ctx, tx, c.Actor, c.Source.Target)
				return err
			})
			if err != nil {
				return b, err
			}
			err = remote.Connect(ctx, c.Actor, t, guard, func(client *ssh.Client) error {
				var err error
				session := sshexec.Session{Client: client, Recheck: func() error { return s.Bus.DB.Write(ctx, guard) }}
				b, err = reader.Host(session, c.Source, cur)
				return err
			})
			if errors.Is(err, transport.ErrNetwork) || errors.Is(err, context.DeadlineExceeded) {
				return contract.Batch{}, logs.ErrOffline
			}
			return b, err
		}}
	s.Providers["file"], s.Providers["journal"] = p, p
	return nil
}
