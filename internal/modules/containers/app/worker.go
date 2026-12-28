package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) Register(w *work.Worker) {
	w.Handlers[work.Route{Module: "containers", Name: "transfer"}] = s.transfer
}

func (o operation) current() binding {
	if o.State == "inspecting" {
		return o.Inspector
	}
	return o.Binding
}

func (s *Service) workerAccess(ctx context.Context, tx *sql.Tx, o operation) (Policy, error) {
	if o.State == "inspecting" {
		b := o.Inspector
		point, scope := "delivery.reconcile", projects.Scope(o.ProjectID)
		if o.ProjectID == "" {
			point, scope = "containers.bind", serverScope(strings.TrimPrefix(o.Host.TargetID, serverPrefix))
		}
		if err := s.Background(ctx, tx, b.Actor, point, scope); err != nil {
			return Policy{}, err
		}
		return s.recheck(ctx, tx, b)
	}
	return s.authorized(ctx, tx, o)
}

func (s *Service) leased(ctx context.Context, tx *sql.Tx, j work.Job) (operation, error) {
	if err := s.Bus.CheckLease(ctx, tx, j); err != nil {
		return operation{}, err
	}
	o, err := load(ctx, tx, j.Space, j.Target)
	if err != nil {
		return operation{}, err
	}
	a := o.current().Actor
	if o.Job != j.ID || a.Member != j.Subject || a.Principal != j.Actor {
		return operation{}, work.ErrLease
	}
	return o, nil
}

func (s *Service) finish(ctx context.Context, tx *sql.Tx, a access.Subject, o *operation, status, reason string, ciphertext []byte) error {
	if err := owns(ctx, tx, *o); err != nil {
		return err
	}
	if o.Kind == "compose" && (status == "success" || status == "failed" && reason == "restored_original") {
		if err := s.recordStack(ctx, tx, *o, status != "success"); err != nil {
			return err
		}
	}
	if status == "success" && ciphertext != nil {
		if err := storePackage(ctx, tx, *o, ciphertext); err != nil {
			return err
		}
	}
	if status != "review" {
		if err := release(ctx, tx, *o); err != nil {
			return err
		}
		o.FinishedAt = s.Bus.Now().UnixMilli()
	}
	o.State, o.Outcome = status, reason
	return s.save(ctx, tx, a, o)
}

type dispatch struct {
	op, source operation
	policy     Policy
	sealed     []byte
	lookup     bool
}

// The first worker commits a write intent before opening SSH. After lease
// loss a running operation is only observable, never dispatched again.
func (s *Service) begin(ctx context.Context, tx *sql.Tx, j work.Job) (dispatch, error) {
	var d dispatch
	o, err := s.leased(ctx, tx, j)
	if err != nil {
		return d, err
	}
	if o.State != "queued" && o.State != "running" && o.State != "inspecting" {
		return d, nil
	}
	if err = owns(ctx, tx, o); err != nil {
		return d, err
	}
	d.lookup = o.State != "queued"
	a := o.current().Actor
	blocked := func(reason string) (dispatch, error) {
		status := "failed"
		if d.lookup {
			status = "review"
		}
		return dispatch{}, s.finish(ctx, tx, a, &o, status, reason, nil)
	}
	if d.lookup && o.Kind != "restore" && o.Kind != "deploy" && o.Kind != "create" && o.Kind != "compose" && !standalone(o.Kind) {
		return blocked("lost_receipt")
	}
	if d.policy, err = s.workerAccess(ctx, tx, o); err != nil {
		return blocked("stale_or_denied")
	}
	if o.Kind == "import" || o.Kind == "archive" {
		d.source, d.sealed, err = readPackage(ctx, tx, o.Binding, o.PackageID, "export")
		if err != nil || d.source.Digest != o.Digest || d.source.Manifest != o.Manifest || d.source.Image != o.Image || d.source.Bytes != o.Bytes {
			return blocked("invalid_package")
		}
	}
	if o.Kind == "restore" {
		d.source, d.sealed, err = readPackage(ctx, tx, o.Binding, o.PackageID, "capture")
		if err != nil || d.source.Digest != o.Digest || d.source.Image != o.Image {
			return blocked("invalid_package")
		}
	}
	if !d.lookup {
		o.State = "running"
		if err = s.save(ctx, tx, a, &o); err != nil {
			return dispatch{}, err
		}
	}
	d.op = o
	return d, nil
}

func (s *Service) workerGuard(j work.Job, o operation) Guard {
	return func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.leased(ctx, tx, j)
		if err != nil {
			return err
		}
		if o.Revision != live.Revision || live.State != o.State || live.ID != o.ID {
			return work.ErrLease
		}
		if err = owns(ctx, tx, live); err != nil {
			return err
		}
		_, err = s.workerAccess(ctx, tx, live)
		return err
	}
}

func (s *Service) transfer(ctx context.Context, j work.Job) (work.Command, error) {
	var d dispatch
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		d, err = s.begin(ctx, tx, j)
		return err
	})
	if err != nil || d.op.ID == "" {
		return nil, err
	}
	defer clear(d.sealed)
	o := d.op
	b := o.current()
	guard := s.workerGuard(j, o)
	var ciphertext, data []byte
	var receipt engine.Receipt
	if o.Kind == "restore" {
		data, err = s.open(d.source, d.sealed)
		defer clear(data)
	}
	status, reason := "review", "lost_receipt"
	if err != nil {
		reason = "invalid_package"
		if !d.lookup {
			status = "failed"
		}
	} else if o.transferKind() {
		call, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
		status, reason = s.runTransfer(call, &o, guard)
	} else if o.Kind == "archive" {
		call, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
		err = s.publishArchive(call, d, guard)
		if err == nil {
			status, reason = "success", "verified"
		}
	} else {
		call, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		err = s.Connect(call, b.Actor, b.Machine, d.policy, guard, func(c Engine) error {
			if directImage(o.Kind) && !d.lookup {
				var err error
				ciphertext, err = s.runImage(call, c, &o, d, guard)
				return err
			}
			switch o.Kind {
			case "compose":
				if !d.lookup {
					return access.ErrDenied
				}
				return s.dispatchCompose(call, c, &o, true)
			case "recreate", "recover":
				if d.lookup {
					return access.ErrDenied
				}
				return o.runRecreation(call, c)
			case "remove_volume":
				cleaner, ok := c.(volumeCleaner)
				if !ok || d.lookup || b.ControlStamp == "" || b.Permission != "containers.image" {
					return access.ErrDenied
				}
				return cleaner.RemoveVolume(call, o.Name, o.Configuration)
			case "rename", "remove_container":
				return o.runStandalone(call, c, d.lookup)
			case "start", "stop", "restart":
				controller, ok := c.(Controller)
				if d.lookup || !ok || b.Permission != "containers.control" || o.Process.ID != o.ContainerID || o.Process.Name != o.Name || o.Process.Image != o.Image {
					return access.ErrDenied
				}
				var err error
				o.AfterState, err = controller.Control(call, o.Process, o.Kind)
				return err
			case "capture":
				if d.lookup {
					return access.ErrDenied
				}
				bundle, err := c.Capture(call, o.Source)
				if err != nil {
					return err
				}
				if (bundle.Pin.ID != o.Image && bundle.Pin.Manifest != o.Image) || bundle.Source != o.Host.Engine || bundle.Container != o.ContainerID {
					return access.ErrConflict
				}
				raw, err := bundle.Encode()
				if err != nil {
					return err
				}
				defer clear(raw)
				o.Image, o.Manifest = bundle.Pin.ID, bundle.Pin.Manifest
				ciphertext, err = s.seal(&o, raw)
				return err
			case "restore":
				var err error
				if d.lookup {
					receipt, err = c.Reconcile(call, o.target(), data)
				} else {
					receipt, err = c.Restore(call, o.target(), data)
				}
				if err != nil {
					return err
				}
				if receipt.Configuration != o.Configuration {
					return access.ErrConflict
				}
			case "create":
				if !d.lookup {
					return access.ErrDenied
				}
				return s.launch(call, c, &o, false, true)
			case "deploy":
				if !d.lookup || b.Host.Stage != "test" {
					return access.ErrDenied
				}
				var err error
				receipt, err = c.Deploy(call, o.target(), true)
				if err != nil {
					return err
				}
			default:
				return access.ErrInvalid
			}
			if receipt.Image != o.Image || receipt.Health != "healthy" || receipt.Container == "" {
				return access.ErrConflict
			}
			o.ContainerID, o.Health, o.Configuration = receipt.Container, receipt.Health, receipt.Configuration
			return nil
		})
		if err == nil {
			status, reason = "success", "verified"
			if d.lookup && standalone(o.Kind) {
				reason = "observed"
			}
		} else if o.Kind == "export" {
			status, reason = "failed", "export_failed"
		} else if (directImage(o.Kind) || o.Kind == "remove_volume") && errors.Is(err, engine.ErrImageChanged) {
			status, reason = "failed", "image_changed"
		} else if o.Kind == "recreate" && errors.Is(err, engine.ErrRestored) {
			status, reason = "failed", "restored_original"
		} else if (control(o.Kind) || recreation(o.Kind) || standalone(o.Kind)) && errors.Is(err, engine.ErrProcessChanged) {
			// No write was sent. A stale plan does not hold the host lock.
			status, reason = "failed", "process_changed"
		}
	}
	err = s.Bus.RecordResult(ctx, j, func(ctx context.Context, tx *sql.Tx, stopped bool) error {
		if stopped {
			// The pause moved this exact operation into review. Preserve a
			// verified receipt, but never publish a package from a stopped run.
			live, err := load(ctx, tx, j.Space, j.Target)
			if err != nil {
				return err
			}
			if live.Job != j.ID || live.ID != o.ID || b.Actor.Space != j.Space || b.Actor.Principal != j.Actor ||
				b.Actor.Member != j.Subject || live.Revision != o.Revision+1 || live.State != "review" || live.Outcome != "space_paused" {
				return work.ErrLease
			}
			if ciphertext != nil {
				status, reason = "review", "postcheck_failed"
			}
			if status != "success" {
				o = live
			}
			o.Revision = live.Revision
			return s.finish(ctx, tx, b.Actor, &o, status, reason, nil)
		}
		live, err := s.leased(ctx, tx, j)
		if err != nil {
			return err
		}
		if live.Revision != o.Revision || live.State != o.State {
			return work.ErrLease
		}
		if _, err = s.workerAccess(ctx, tx, live); err != nil {
			if o.transferKind() && status == "failed" {
				reason = "stale_or_denied"
			} else {
				status, reason = "review", "postcheck_failed"
			}
		}
		if status != "success" && reason != "restored_original" {
			o = live
		}
		return s.finish(ctx, tx, b.Actor, &o, status, reason, ciphertext)
	})
	if o.Kind == "export" && ciphertext != nil && (err != nil || status != "success") {
		s.discardImage(o)
	}
	return nil, err
}
