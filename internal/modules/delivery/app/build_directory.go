package app

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// VerifiedBuildDirectory is an in-process port for building from an immutable
// directory. Only the framed stream is exposed, never a workspace path.
// Callers must finish a successful walk before dispatching any remote effect.
func (s *Service) VerifiedBuildDirectory(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ArtifactRef) (api.Artifact, func(context.Context, func(string, int64, bool, bool, io.Reader) error) error, error) {
	check := func(ctx context.Context, tx *sql.Tx) (original, error) {
		for _, point := range []string{"delivery.artifacts", "delivery.build"} {
			if _, err := s.authorize(ctx, tx, a, ref.ProjectID, point); err != nil {
				return original{}, err
			}
		}
		v, err := s.readOriginal(ctx, tx, a.Space, ref)
		if err != nil || v.Meta.Product.Kind != "directory" || v.Meta.Entries < 1 || v.Meta.Bytes < 1 {
			return original{}, access.ErrConflict
		}
		return v, nil
	}
	v, err := check(ctx, tx)
	if err != nil {
		return api.Artifact{}, nil, err
	}
	walk := func(call context.Context, visit func(string, int64, bool, bool, io.Reader) error) error {
		if visit == nil {
			return access.ErrInvalid
		}
		if err := s.Bus.DB.Write(call, func(ctx context.Context, tx *sql.Tx) error {
			live, err := check(ctx, tx)
			if err != nil || !reflect.DeepEqual(live.Meta, v.Meta) || !bytes.Equal(live.Ref, v.Ref) {
				return access.ErrConflict
			}
			return nil
		}); err != nil {
			return err
		}
		stream, err := v.open(call, s, a.Space)
		if err != nil {
			return err
		}
		defer stream.Close()
		filter, err := domain.WorkspacePaths([]api.BuildProduct{v.Meta.Product}, v.Meta.ExcludePaths)
		if err != nil {
			return err
		}
		m, err := domain.InspectDirectory(stream, func(e domain.Entry, r io.Reader) error {
			if filter.Excludes(e.Path) {
				return domain.ErrWorkspaceExcluded
			}
			if err := call.Err(); err != nil {
				return err
			}
			return visit(e.Path, e.Size, e.Directory, e.Executable, r)
		})
		if err != nil {
			return err
		}
		if !m.Matches(v.Meta) || domain.EndOfStream(stream) != nil {
			return blob.ErrIntegrity
		}
		return nil
	}
	return v.Meta, walk, nil
}
