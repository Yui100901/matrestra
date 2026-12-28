package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A receiver belongs to one frozen build. Its files have no database
// owner until the complete result and all artifact records commit together.
type intake struct {
	s      *Service
	b      build
	result *api.BuildResult
	space  string
	guard  check
	items  []original
	last   time.Time
	reason string
}

// Save a throttled byte count but never report a publishable artifact ID
// before the entire build has passed. A lost receipt remains inconclusive.
func (in *intake) checkpoint(ctx context.Context, force bool) error {
	if !force && time.Since(in.last) < time.Second {
		return nil
	}
	err := in.s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := in.guard(ctx, tx); err != nil {
			in.reason = "product_access"
			return err
		}
		raw, err := buildReceipt(*in.result, in.b.WorkspaceRoot)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE delivery_builds SET result=?,updated_at=? WHERE space_id=? AND id=? AND status='review'", raw, in.s.Bus.Now().UnixMilli(), in.space, in.result.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		return nil
	})
	if err != nil && in.reason == "" {
		in.reason = "product_store"
	}
	in.last = time.Now()
	return err
}

type counted struct {
	w   io.Writer
	in  *intake
	ctx context.Context
}

func (c counted) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if err != nil {
		c.in.reason = "product_store"
		return n, err
	}
	c.in.result.Progress.Received += int64(n)
	return n, c.in.checkpoint(c.ctx, false)
}

func readProduct(body io.Reader, product api.BuildProduct, exclude []string, w io.Writer) (domain.Measurement, error) {
	m, err := domain.InspectProduct(io.TeeReader(body, w), product, exclude, nil)
	if err != nil {
		return domain.Measurement{}, err
	}
	var expected [32]byte
	if _, err := io.ReadFull(body, expected[:]); err != nil || hex.EncodeToString(expected[:]) != m.Digest {
		return domain.Measurement{}, domain.ErrFrame
	}
	return m, nil
}

func (in *intake) receiver(ctx context.Context) runner.ProductReceiver {
	return func(index int, platform string, body io.Reader) error {
		r, b := in.result, in.b
		if index != len(in.items) || index >= len(b.Definition.Products) || !domain.Platform(platform) || b.Credential != "" {
			return access.ErrDenied
		}
		p := b.Definition.Products[index]
		if r.Progress == nil {
			r.Progress = &api.ProductProgress{Total: len(b.Definition.Products)}
		}
		r.Progress.Product = p.Name
		if err := in.checkpoint(ctx, index == 0); err != nil {
			return err
		}
		v := api.Artifact{ID: rand.Text(), ProjectID: r.ProjectID, BuildID: r.ID, Product: p, ExcludePaths: b.Definition.ExcludePaths, Environment: b.Definition.Machine.Environment, NodeID: r.NodeID, GraphID: r.GraphID, Version: r.Version, RunID: r.RunID, Step: r.Step,
			Repository: r.Repository, WorkspaceArtifact: r.WorkspaceArtifact, Pins: b.Sources.Meta.Pins, InputDigest: r.InputDigest, Platform: platform}
		if v.Pins == nil {
			v.Pins = []api.RepoPin{}
		}
		v.Location = "delivery/" + v.ID
		item := original{Meta: v}
		ref, err := item.key(in.space).Put(ctx, in.s.Bus.DB, func(w io.Writer) error {
			m, err := readProduct(body, p, b.Definition.ExcludePaths, counted{w, in, ctx})
			if err != nil {
				return err
			}
			item.Meta.Bytes, item.Meta.Entries, item.Meta.Executable, item.Meta.Digest = m.Bytes, m.Entries, m.Executable, m.Digest
			return nil
		})
		if err != nil {
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) {
				in.reason = "product_store"
			}
			return err
		}
		item.Ref = ref
		in.items = append(in.items, item)
		r.Progress.Completed = len(in.items)
		return nil
	}
}

func (in *intake) finish(reply runner.Reply) {
	r, b := in.result, in.b
	capture(r, reply, b.Credential != "" || b.Environment.private)
	if r.Status == "success" && (len(in.items) != len(b.Definition.Products) || len(in.items) != reply.ProductCount || b.Credential != "" && len(in.items) > 0) {
		r.Status, r.Output, reply.Failure = "failed", "", "product_stream"
	}
	if r.Status != "failed" || b.Credential != "" {
		return
	}
	if in.reason != "" {
		r.Failure = in.reason
		return
	}
	switch reply.Failure {
	case "product_full", "product_capture", "product_stream":
		r.Failure = reply.Failure
		if n := reply.FailedProduct; n > 0 && n <= len(b.Definition.Products) && r.Progress == nil {
			r.Progress = &api.ProductProgress{Total: len(b.Definition.Products), Product: b.Definition.Products[n-1].Name}
		}
	}
}
