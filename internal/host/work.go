package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func worker(b *work.Bus) *work.Worker {
	w := work.NewWorker(b)
	w.Timers = []work.Schedule{{ID: "storage.check", Spec: work.Spec{Module: "platform", Kind: "integrity", Recovery: work.Retry}, Every: 24 * time.Hour}}
	w.Handlers[work.Route{Module: "platform", Name: "integrity"}] = func(ctx context.Context, _ work.Job) (work.Command, error) {
		return nil, b.DB.Check(ctx)
	}
	w.OnError = func(err error) { log.Print(workerNotice(err)) }
	return w
}

func workerNotice(err error) string {
	phase := "unknown"
	var cycle *work.CycleError
	if errors.As(err, &cycle) {
		phase = cycle.Phase()
	}
	reason := "failed"
	if store.IsBusy(err) {
		reason = "storage_busy"
	} else if errors.Is(err, work.ErrLease) {
		reason = "lease_lost"
	}
	return "worker phase=" + phase + " reason=" + reason
}

func expireRestored(bundles []module.Bundle) work.Command {
	return func(ctx context.Context, tx *sql.Tx) error {
		if err := app.ExpireRestored(ctx, tx); err != nil {
			return err
		}
		for _, b := range bundles {
			if b.BeforeResume != nil {
				if err := b.BeforeResume(ctx, tx); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// Reconcile requires local access to the stopped instance and its key.
func Reconcile(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return work.ErrReview
	}
	n := map[string]int{"list": 1, "resume": 2, "job": 3, "event": 4, "request": 3}[args[0]]
	if n == 0 || len(args) < n {
		return work.ErrReview
	}
	c, err := config.Load(args[n:], os.LookupEnv)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(c.Data, store.DatabaseFile)); err != nil {
		return errors.New("database missing")
	}
	db, err := Open(ctx, c)
	if err != nil {
		return err
	}
	defer db.Close()
	b := work.New(db)
	switch args[0] {
	case "list":
		report, err := b.Report(ctx)
		if err != nil {
			return work.ErrReview
		}
		return json.NewEncoder(out).Encode(report)
	case "resume":
		b.BeforeResume = expireRestored(installed())
		if b.Resume(ctx, args[1]) != nil {
			return work.ErrReview
		}
		return nil
	default:
		item := work.Pending{Kind: args[0], ID: args[1]}
		if n == 4 {
			item.Consumer = args[2]
		}
		verdict := args[n-1]
		if verdict != "confirmed" && verdict != "abandoned" {
			return work.ErrReview
		}
		if err := b.Reconcile(ctx, item, verdict == "confirmed"); err != nil {
			return work.ErrReview
		}
		return nil
	}
}
