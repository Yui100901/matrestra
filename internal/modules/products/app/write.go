package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Yui100901/matrestra/api"
	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func changed(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) apply(ctx context.Context, tx *sql.Tx, a access.Subject, x decision) (string, string, error) {
	c := x.Change
	if c.Action == "create" {
		id := rand.Text()
		err := changed(tx.ExecContext(ctx, `INSERT INTO product_registry(space_id,id,name,revision,state,features)
 VALUES(?,?,?,1,'active',?) ON CONFLICT(space_id,name) DO NOTHING`, a.Space, id, c.Name, []byte("[]")))
		return id, id, err
	}
	p := *x.Impact.Current
	target := p.ID
	var err error
	switch c.Action {
	case "rename":
		p.Name = c.Name
	case "pause":
		p.State = "paused"
	case "resume":
		p.State = "active"
	case "policy":
		p.Grace = c.Grace
		p.Features = c.Features
	case "minimum":
		p.Minimum = c.ReleaseID
	case "draft":
		target = rand.Text()
		err = changed(tx.ExecContext(ctx, `INSERT INTO product_releases(space_id,id,product_id,label,state) VALUES(?,?,?,?,'draft')`, a.Space, target, p.ID, c.Label))
	case "install", "upgrade", "uninstall":
		target, err = s.saveInstallation(ctx, tx, a.Space, c, x.Install)
	default:
		target = c.ReleaseID
		err = s.changeRelease(ctx, tx, a, c)
	}
	if err != nil {
		return "", "", err
	}
	return p.ID, target, saveProduct(ctx, tx, a.Space, p)
}

func saveProduct(ctx context.Context, tx *sql.Tx, space string, p api.Product) error {
	data, err := json.Marshal(p.Features)
	if err != nil {
		return err
	}
	return changed(tx.ExecContext(ctx, `UPDATE product_registry SET name=?,revision=revision+1,state=?,minimum=?,grace=?,features=?
 WHERE space_id=? AND id=? AND revision=? AND NOT EXISTS(SELECT 1 FROM product_registry WHERE space_id=? AND name=? AND id!=?)`,
		p.Name, p.State, p.Minimum, p.Grace, data, space, p.ID, p.Revision, space, p.Name, p.ID))
}

func (s *Service) saveInstallation(ctx context.Context, tx *sql.Tx, space string, c api.ProductChange, i api.Installation) (string, error) {
	if c.Action == "install" {
		i.ID = rand.Text()
	}
	link := catalog.Link{Space: space, Owner: "products", Kind: "installation", ID: i.ID, Target: i.NodeID, Revision: i.Revision}
	if c.Action == "uninstall" {
		if err := s.Unlink(ctx, tx, link); err != nil {
			return "", err
		}
		return i.ID, changed(tx.ExecContext(ctx, `UPDATE product_installations SET state='disabled',revision=revision+1
 WHERE space_id=? AND id=? AND revision=?`, space, i.ID, i.Revision))
	}
	link.Revision++
	if err := s.Link(ctx, tx, link); err != nil {
		return "", err
	}
	if c.Action == "install" {
		return i.ID, changed(tx.ExecContext(ctx, `INSERT INTO product_installations(space_id,id,product_id,release_id,device_id,node_id,revision,state)
 VALUES(?,?,?,?,?,?,1,'active')`, space, i.ID, i.ProductID, c.ReleaseID, i.DeviceID, i.NodeID))
	}
	return i.ID, changed(tx.ExecContext(ctx, `UPDATE product_installations SET state='active',revision=revision+1,release_id=?
 WHERE space_id=? AND id=? AND revision=?`, c.ReleaseID, space, i.ID, i.Revision))
}

var publication = work.Route{Module: "products", Name: "publish"}

func (s *Service) changeRelease(ctx context.Context, tx *sql.Tx, a access.Subject, c api.ProductChange) error {
	if c.Action == "schedule" {
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		id, err := s.Bus.Enqueue(ctx, tx, a.Trace(c.ReleaseID), work.Spec{Module: publication.Module, Kind: publication.Name, Recovery: work.Retry}, time.UnixMilli(c.ScheduledAt))
		if err != nil {
			return err
		}
		return changed(tx.ExecContext(ctx, `UPDATE product_releases SET state='scheduled',scheduled_at=?,job=?,publisher=?
 WHERE space_id=? AND id=? AND state='draft'`, c.ScheduledAt, id, actor, a.Space, c.ReleaseID))
	}
	if c.Action == "publish" || c.Action == "cancel" {
		var job sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT job FROM product_releases WHERE space_id=? AND id=?", a.Space, c.ReleaseID).Scan(&job); err != nil {
			return err
		}
		if job.Valid {
			if err := s.Bus.CancelQueued(ctx, tx, a.Trace(c.ReleaseID), publication, job.String); err != nil {
				return err
			}
		}
		if c.Action == "publish" {
			return publish(ctx, tx, a.Space, c.ID, c.ReleaseID, s.Bus.Now().UnixMilli())
		}
	}
	state := map[string]string{"disable": "disabled", "restore": "published", "deprecate": "deprecated", "cancel": "draft"}[c.Action]
	if state == "" {
		return access.ErrInvalid
	}
	return changed(tx.ExecContext(ctx, `UPDATE product_releases SET state=?,scheduled_at=0,job=NULL,publisher=NULL
 WHERE space_id=? AND id=?`, state, a.Space, c.ReleaseID))
}

func publish(ctx context.Context, tx *sql.Tx, space, product, id string, now int64) error {
	var order, last int64
	if err := tx.QueryRowContext(ctx, `SELECT max(release_order),max(published_at) FROM product_releases
 WHERE space_id=? AND product_id=?`, space, product).Scan(&order, &last); err != nil {
		return err
	}
	if now <= 0 || last > now {
		return access.ErrConflict
	}
	return changed(tx.ExecContext(ctx, `UPDATE product_releases SET state='published',scheduled_at=0,published_at=?,release_order=?,job=NULL,publisher=NULL
 WHERE space_id=? AND product_id=? AND id=? AND state IN ('draft','scheduled') AND release_order=0`, now, order+1, space, product, id))
}
