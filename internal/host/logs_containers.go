//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	containers "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (p *featurePorts) shareContainerLogs(s *containers.Service) {
	p.containers = s
	if p.logs == nil {
		return
	}
	s.CheckLogSource = p.logs.ContainerLogCheck
	s.CheckLocation = p.logs.CheckLocation
	targetScope := func(ctx context.Context, tx *sql.Tx, space, id string) (api.DeployConfig, error) {
		if strings.HasPrefix(id, "server.") {
			return containers.ServerLogTarget(ctx, tx, space, id)
		}
		return delivery.TargetScope(ctx, tx, space, id)
	}
	s.ContainerSelectors = func(ctx context.Context, tx *sql.Tx, space, server string) ([]string, error) {
		return p.logs.ContainerSelectors(ctx, tx, space, func(target string) bool {
			if id, ok := strings.CutPrefix(target, "server."); ok {
				return id == "" || id == server
			}
			// A missing project target cannot prove this selector is free.
			ref, err := targetScope(ctx, tx, space, target)
			return err != nil || ref.Machine.Target == "" || ref.Machine.Target == server
		})
	}
	resolve := func(ctx context.Context, tx *sql.Tx, a access.Subject, v api.LogSource) (containers.LogReader, error) {
		ref, err := targetScope(ctx, tx, a.Space, v.Target)
		if err != nil {
			return containers.LogReader{}, err
		}
		return s.FreezeLogs(ctx, tx, a, ref, v.Selector)
	}
	p.logs.Providers["container"] = logs.Adapter{
		Module: "containers",
		Resources: func(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) ([]access.ObjectCheck, error) {
			ref, err := targetScope(ctx, tx, space, v.Target)
			if err != nil {
				return nil, err
			}
			return containers.LogChecks(ref), nil
		},
		Freeze: func(ctx context.Context, tx *sql.Tx, a access.Subject, v api.LogSource) (string, error) {
			reader, err := resolve(ctx, tx, a, v)
			return reader.Identity(), err
		},
		Read: func(ctx context.Context, c logs.Collection, cur contract.Cursor, guard func(context.Context, *sql.Tx) error) (contract.Batch, error) {
			byName := strings.HasPrefix(c.Source.Selector, "name:")
			if !byName && cur != (contract.Cursor{}) && cur.Epoch != c.Source.Selector {
				return contract.Batch{}, access.ErrDenied
			}
			var reader containers.LogReader
			err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				if err := guard(ctx, tx); err != nil {
					return err
				}
				var err error
				reader, err = resolve(ctx, tx, c.Actor, c.Source)
				if err != nil || reader.Identity() != c.Identity {
					return access.ErrDenied
				}
				return nil
			})
			if err != nil {
				return contract.Batch{}, err
			}
			page, err := reader.Read(ctx, engine.LogPosition{Epoch: cur.Epoch, Stamp: cur.Bookmark, Count: cur.Offset}, guard)
			if errors.Is(err, transport.ErrNetwork) || errors.Is(err, context.DeadlineExceeded) {
				return contract.Batch{}, logs.ErrOffline
			}
			if err != nil {
				return contract.Batch{}, err
			}
			b := contract.Batch{More: page.More, Next: contract.Cursor{Epoch: c.Source.Selector, Bookmark: page.Next.Stamp, Offset: page.Next.Count}}
			if byName {
				b.Next.Epoch = page.Next.Epoch
				if cur.Epoch != "" && b.Next.Epoch != cur.Epoch {
					b.Notice = "rotation"
				}
			}
			if page.Gap {
				b.Notice = "gap"
			}
			for _, line := range page.Lines {
				b.Lines = append(b.Lines, contract.Entry{At: line.At, Text: line.Text})
			}
			return b, nil
		},
	}
}
