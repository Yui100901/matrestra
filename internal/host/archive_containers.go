//go:build complete

package host

import (
	"context"
	"database/sql"
	"io"

	containers "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	remoteops "github.com/Yui100901/matrestra/internal/platform/remote/operations"
	"golang.org/x/crypto/ssh"
)

func (p *featurePorts) shareArchiveDestination(s *containers.Service) {
	s.ArchiveDestination = func(ctx context.Context, tx *sql.Tx, a access.Subject, id, path string) (string, int64, error) {
		if p.ops == nil || !constraints.Relative(path) {
			return "", 0, access.ErrDenied
		}
		return p.ops.ArchiveRoot(ctx, tx, a, id)
	}
	s.ArchiveSend = func(client *ssh.Client, recheck func() error, root, path, digest string, size int64, body io.Reader) error {
		return remoteops.Archive(remote.Session{Client: client, Recheck: recheck}, wire.Archive{Root: root, Path: path, Digest: digest, Bytes: size}, body)
	}
}
