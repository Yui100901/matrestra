// Package app owns admission, operation snapshots and encrypted packages.
// Only the composition root provides project, delivery, SSH and vault access.
package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"io"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const KeyPurpose = "containers/packages/aes-256-gcm"

type Delivery interface {
	VerifiedTarget(context.Context, *sql.Tx, access.Subject, string, string, int64, api.GraphRef) (api.DeployTarget, remote.Target, error)
	VerifiedExecutable(context.Context, *sql.Tx, access.Subject, api.ArtifactRef) (api.Artifact, func(context.Context, io.Writer) error, error)
	VerifiedBuildDirectory(context.Context, *sql.Tx, access.Subject, api.ArtifactRef) (api.Artifact, domain.BuildDirectory, error)
	Targets(context.Context, api.ProjectRef) (api.TargetPage, error)
	VisibleTargets(context.Context, *sql.Tx, access.Subject, string) ([]api.DeployTarget, error)
}

type Vault interface {
	Resolve(context.Context, *sql.Tx, access.Subject, string, api.VaultUse) (api.VaultUse, error)
	WithConsumer(context.Context, access.Subject, string, api.VaultUse, func(context.Context, *sql.Tx) error, func([]byte) error) error
}

type Graph interface {
	CheckProjectScope(context.Context, *sql.Tx, string, string, string) error
	GuardTask(context.Context, *sql.Tx, contract.Task) error
	GuardArtifact(context.Context, *sql.Tx, contract.Task, string) error
}

type Controller interface {
	PlanControl(context.Context, string, string) (engine.Process, error)
	Control(context.Context, engine.Process, string) (string, error)
}

type Engine interface {
	Inventory(context.Context) (engine.Inventory, error)
	Logs(context.Context, string, engine.LogPosition) (engine.LogPage, error)
	Preview(context.Context, string) (engine.Preview, error)
	Capture(context.Context, engine.Preview) (domain.Bundle, error)
	PreviewRestore(context.Context, engine.Target, []byte) (engine.Receipt, error)
	Restore(context.Context, engine.Target, []byte) (engine.Receipt, error)
	Reconcile(context.Context, engine.Target, []byte) (engine.Receipt, error)
	Build(context.Context, engine.Executable, string, string) (string, error)
	Export(context.Context, string) (domain.Image, error)
	Import(context.Context, domain.Image, domain.Pin) error
	LocalID(context.Context, domain.Pin) (string, error)
	Deploy(context.Context, engine.Target, bool) (engine.Receipt, error)
}
type Guard = func(context.Context, *sql.Tx) error
type SSHConnect func(context.Context, access.Subject, remote.Target, Guard, func(*ssh.Client) error) error
type Connect func(context.Context, access.Subject, remote.Target, Policy, Guard, func(Engine) error) error

type Service struct {
	ContainerSelectors func(context.Context, *sql.Tx, string, string) ([]string, error)
	CheckLogSource     func(context.Context, api.ContainerLogQuery) (api.ContainerLogCheck, error)
	CheckLocation      func(context.Context, *sql.Tx, access.Subject, api.RuntimeLocation, string, string) error
	ArchiveDestination ArchiveDestination
	ArchiveSend        ArchiveSend
	Freeze             func(context.Context, *sql.Tx, access.Subject, string) (remote.Target, error)
	Discover           SSHConnect
	access.Runtime
	Policies []Policy
	Project  func(context.Context, *sql.Tx, string, string) (api.Project, error)
	Delivery Delivery
	Vault    Vault
	Graph    Graph
	Connect  Connect
	box      cipher.AEAD
}

func New(rt access.Runtime, key []byte, policies []Policy, connect SSHConnect) (*Service, error) {
	if len(key) != 32 || connect == nil {
		return nil, access.ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	s := &Service{Runtime: rt, Policies: policies, box: box, Discover: connect}
	s.Connect = func(ctx context.Context, a access.Subject, t remote.Target, p Policy, guard Guard, do func(Engine) error) error {
		return connect(ctx, a, t, guard, func(client *ssh.Client) error {
			e, err := engine.Open(ctx, p.Socket, client.DialContext, engine.Identity{ID: p.Engine, Platform: p.Platform}, func(ctx context.Context) error {
				return s.Bus.DB.Write(ctx, guard)
			})
			if err != nil {
				return err
			}
			defer e.Close()
			return do(e)
		})
	}
	return s, nil
}
