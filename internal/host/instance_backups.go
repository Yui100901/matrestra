package host

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type instanceBackups struct {
	accounts *app.Service
	bus      *work.Bus
	data     *store.InstanceBackups
	key      func() ([]byte, error)
	busy     atomic.Bool
}

const backupPermission = "platform.modules"

type backupCommand struct{ Operation, ID string }

func (c backupCommand) action() string { return "instance.backup." + c.Operation }

func (b *instanceBackups) root(ctx context.Context, tx *sql.Tx, a access.Subject) error {
	ok, err := b.accounts.IsInstallationRoot(ctx, tx, a)
	if err != nil {
		return err
	}
	if !ok {
		return access.ErrDenied
	}
	return nil
}

func (b *instanceBackups) review(ctx context.Context, in api.InstanceBackupReview) (api.Ticket, error) {
	c := backupCommand{in.Operation, in.ID}
	if !(c.Operation == "create" && c.ID == "" || c.Operation == "download" && store.ValidBackupID(c.ID)) {
		return api.Ticket{}, access.ErrInvalid
	}
	if err := b.accounts.Run(ctx, c.action()+".review", backupPermission, b.root); err != nil {
		return api.Ticket{}, err
	}
	return b.accounts.Confirm(ctx, in.Proof, c.action(), backupPermission, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return c, b.root(ctx, tx, a)
	})
}

func (b *instanceBackups) failed(ctx context.Context, trace work.Trace, action string) error {
	return b.bus.DB.Write(context.WithoutCancel(ctx), func(ctx context.Context, tx *sql.Tx) error {
		return b.bus.Audit(ctx, tx, trace, action, "failed")
	})
}

// Consume and audit before starting filesystem work. The service retains
// no master key between operations. Revalidate the exact session before
// disclosing any metadata or releasing a verified file for download.
func (b *instanceBackups) run(ctx context.Context, c backupCommand, token string, perform func(key []byte, id string) error) (work.Trace, error) {
	var actor access.Subject
	var trace work.Trace
	var locked bool
	defer func() {
		if locked {
			b.busy.Store(false)
		}
	}()
	err := b.accounts.Run(ctx, c.action(), backupPermission, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := b.root(ctx, tx, a); err != nil {
			return err
		}
		id := c.ID
		switch c.Operation {
		case "create":
			if c.ID != "" {
				return access.ErrInvalid
			}
			id = store.NewBackupID()
		case "verify", "download":
			if !store.ValidBackupID(id) {
				return access.ErrInvalid
			}
		case "list":
			id = "instance"
		default:
			return access.ErrInvalid
		}
		if c.Operation != "list" {
			locked = b.busy.CompareAndSwap(false, true)
			if !locked {
				return store.ErrBusy
			}
		}
		if c.Operation == "create" || c.Operation == "download" {
			if err := b.accounts.Consume(ctx, tx, token, c.action(), c); err != nil {
				return err
			}
		}
		actor, trace = a, a.Trace(id)
		if c.Operation == "list" {
			return nil
		}
		return b.bus.Audit(ctx, tx, trace, c.action()+".start", "ok")
	})
	if err != nil {
		return trace, err
	}
	err = func() error {
		key, err := b.key()
		defer clear(key)
		if err != nil {
			return err
		}
		return perform(key, trace.Target)
	}()
	if err == nil {
		err = b.accounts.Run(ctx, c.action(), backupPermission, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			if err := b.root(ctx, tx, a); err != nil {
				return err
			}
			if a != actor {
				return access.ErrDenied
			}
			return b.bus.Audit(ctx, tx, trace, c.action(), "ok")
		})
	}
	if err != nil {
		return trace, errors.Join(err, b.failed(ctx, trace, c.action()))
	}
	return trace, nil
}

func publicBackup(r store.BackupRecord) api.InstanceBackup {
	return api.InstanceBackup{ID: r.ID, CreatedAt: r.Created, Bytes: r.Bytes, Files: r.Files, Modules: r.Modules}
}

func (b *instanceBackups) list(ctx context.Context) (api.InstanceBackups, error) {
	out := api.InstanceBackups{Items: []api.InstanceBackup{}}
	_, err := b.run(ctx, backupCommand{Operation: "list"}, "", func(key []byte, _ string) error {
		items, skipped, err := b.data.List(ctx, key)
		if err != nil {
			return err
		}
		out.Skipped = skipped
		for _, item := range items {
			out.Items = append(out.Items, publicBackup(item))
		}
		return nil
	})
	if err != nil {
		return api.InstanceBackups{}, err
	}
	return out, nil
}

func (b *instanceBackups) create(ctx context.Context, in api.InstanceBackupCreate) (api.InstanceBackup, error) {
	var item store.BackupRecord
	_, err := b.run(ctx, backupCommand{Operation: "create"}, in.Ticket, func(key []byte, id string) error {
		var err error
		item, err = b.data.Create(ctx, id, key)
		return err
	})
	if err != nil {
		return api.InstanceBackup{}, err
	}
	return publicBackup(item), nil
}

func (b *instanceBackups) verify(ctx context.Context, in api.InstanceBackupRef) (api.InstanceBackup, error) {
	var item store.BackupRecord
	_, err := b.run(ctx, backupCommand{"verify", in.ID}, "", func(key []byte, id string) error {
		var err error
		item, err = b.data.Verify(ctx, id, key)
		return err
	})
	if err != nil {
		return api.InstanceBackup{}, err
	}
	return publicBackup(item), nil
}
