package app

import (
	"context"
	"io"

	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

// RecoverStreams runs once under the exclusive installation lock before
// mounting HTTP handlers and starting workers. Crash leftovers are never
// counted as locks or artifacts. Keep damaged but referenced files.
func (s *Service) RecoverStreams(ctx context.Context) error {
	rows, err := s.Bus.DB.Read().QueryContext(ctx, `SELECT space_id,id,0 FROM delivery_locks
 UNION ALL SELECT space_id,id,1 FROM delivery_artifacts`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var live []blob.Key
	for rows.Next() {
		var k blob.Key
		if err := rows.Scan(&k.Space, &k.ID, &k.Artifact); err != nil {
			return err
		}
		live = append(live, k)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return blob.Recover(s.Bus.DB, live)
}

func (b bundle) key() blob.Key { return blob.Key{Space: b.Context.Actor.Space, ID: b.Meta.ID} }
func (v original) key(space string) blob.Key {
	return blob.Key{Space: space, ID: v.Meta.ID, Artifact: true}
}

// Keep legacy JSON confined to the original row. Frame it on demand so
// every consumer can use the exact same path and digest checks.
func (v original) open(ctx context.Context, s *Service, space string) (io.ReadCloser, error) {
	if v.Ref != nil {
		return v.key(space).Open(ctx, s.Bus.DB, v.Ref)
	}
	r, w := io.Pipe()
	go func() { _ = w.CloseWithError(v.Content.Encode(w)) }()
	return r, nil
}

// Verification must finish outside the SQL writer. If dst is present this
// also streams a single executable to an authorized container build.
func (v original) check(ctx context.Context, s *Service, space string, dst io.Writer) error {
	stream, err := v.open(ctx, s, space)
	if err != nil {
		return err
	}
	defer stream.Close()
	m, err := domain.Inspect(stream, v.Meta.Product.Kind, dst)
	if err != nil {
		return err
	}
	if !m.Matches(v.Meta) || domain.EndOfStream(stream) != nil {
		return blob.ErrIntegrity
	}
	return nil
}

// prepareProducts finishes all disk writes before the short publication
// transaction. A later error cannot publish just a prefix of a build.
func (s *Service) prepareProducts(ctx context.Context, space string, items []original) error {
	for i := range items {
		v := &items[i]
		ref, err := v.key(space).Put(ctx, s.Bus.DB, func(w io.Writer) error { return v.Content.Encode(w) })
		if err != nil {
			return err
		}
		v.Ref = ref
	}
	return nil
}

func (s *Service) discardProducts(space string, items []original) {
	for _, v := range items {
		if v.Ref != nil {
			_ = v.key(space).Remove(s.Bus.DB)
		}
	}
}
