package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type operation struct {
	BuildGrant        string                   `json:",omitempty"`
	ComposeRevision   string                   `json:",omitempty"`
	ComposeInstances  []engine.ComposeInstance `json:",omitempty"`
	TransferSource    *binding                 `json:",omitempty"`
	TransferPlan      *api.ImageTransferPlan   `json:",omitempty"`
	Swap              *engine.RecreatePlan     `json:",omitempty"`
	Location          *api.RuntimeLocation     `json:",omitempty"`
	RetentionRevision int64
	Options           []byte
	api.ContainerOperation
	Binding   binding
	Inspector binding
	Job       string
	Source    engine.Preview
	Process   engine.Process
	Mutation  engine.ImageMutation
}

func load(ctx context.Context, tx *sql.Tx, space, id string) (operation, error) {
	var raw []byte
	var state, project string
	var rev int64
	if err := tx.QueryRowContext(ctx, "SELECT project_id,revision,state,snapshot FROM containers_operations WHERE space_id=? AND id=?", space, id).Scan(&project, &rev, &state, &raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return operation{}, access.ErrConflict
		}
		return operation{}, err
	}
	var o operation
	if json.Unmarshal(raw, &o) != nil || o.Binding.Actor.Space != space || o.ID != id || o.Revision != rev || o.State != state ||
		o.ProjectID != project || o.Host.ProjectID != project || o.Binding.Host != o.Host || o.Applicant != o.Binding.Actor.Member {
		return operation{}, access.ErrConflict
	}
	return o, nil
}

func (s *Service) save(ctx context.Context, tx *sql.Tx, a access.Subject, o *operation) error {
	if err := storeOperation(ctx, tx, a, o); err != nil {
		return err
	}
	return s.Audit(ctx, tx, a, "containers."+o.State, o.ID)
}

func storeOperation(ctx context.Context, tx *sql.Tx, a access.Subject, o *operation) error {
	o.Revision++
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	if o.Revision == 1 {
		_, err = tx.ExecContext(ctx, "INSERT INTO containers_operations(space_id,project_id,id,revision,state,created_at,applicant,snapshot) VALUES(?,?,?,?,?,?,?,?)",
			a.Space, o.ProjectID, o.ID, o.Revision, o.State, o.CreatedAt, o.Applicant, raw)
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx, "UPDATE containers_operations SET revision=?,state=?,snapshot=? WHERE space_id=? AND id=? AND revision=?",
			o.Revision, o.State, raw, a.Space, o.ID, o.Revision-1)
		if err == nil {
			if n, e := result.RowsAffected(); e != nil || n != 1 {
				return access.ErrConflict
			}
		}
	}
	return err
}

func reserve(ctx context.Context, tx *sql.Tx, o operation) error {
	res, err := tx.ExecContext(ctx, "INSERT INTO containers_locks(engine,space_id,operation) VALUES(?,?,?) ON CONFLICT DO NOTHING", o.lockKey(), o.Binding.Actor.Space, o.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}

func owns(ctx context.Context, tx *sql.Tx, o operation) error {
	var one int
	if tx.QueryRowContext(ctx, "SELECT 1 FROM containers_locks WHERE engine=? AND space_id=? AND operation=?", o.lockKey(), o.Binding.Actor.Space, o.ID).Scan(&one) != nil {
		return access.ErrConflict
	}
	return nil
}

func release(ctx context.Context, tx *sql.Tx, o operation) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM containers_locks WHERE engine=? AND space_id=? AND operation=?", o.lockKey(), o.Binding.Actor.Space, o.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}

func contextData(o operation) []byte {
	b, _ := json.Marshal([]string{KeyPurpose, o.Binding.Actor.Space, o.ProjectID, o.ID, o.Kind, o.Digest, o.Image, o.Host.Platform})
	return b
}

func (s *Service) seal(o *operation, data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > domain.MaxPackage || o.Kind != "capture" && o.Kind != "export" {
		return nil, access.ErrInvalid
	}
	o.PackageID = o.ID
	o.Digest = domain.Sum(data)
	o.Bytes = int64(len(data))
	return s.box.Seal(nil, nil, data, contextData(*o)), nil
}

func storePackage(ctx context.Context, tx *sql.Tx, o operation, ciphertext []byte) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO containers_packages(space_id,project_id,id,kind,digest,ciphertext) VALUES(?,?,?,?,?,?)",
		o.Binding.Actor.Space, o.ProjectID, o.ID, o.Kind, o.Digest, ciphertext)
	return err
}

func (s *Service) open(o operation, sealed []byte) ([]byte, error) {
	if len(sealed) > domain.MaxPackage+s.box.Overhead() {
		return nil, access.ErrConflict
	}
	data, err := s.box.Open(nil, nil, sealed, contextData(o))
	if err != nil || domain.Sum(data) != o.Digest || int64(len(data)) != o.Bytes {
		return nil, access.ErrConflict
	}
	return data, nil
}

func readPackage(ctx context.Context, tx *sql.Tx, b binding, id, kind string) (operation, []byte, error) {
	o, err := load(ctx, tx, b.Actor.Space, id)
	if err != nil || o.ProjectID != b.Host.ProjectID || o.Kind != kind || o.PackageID != id || o.Host.Platform != b.Host.Platform || o.State != "success" ||
		o.Host.Stage == "production" && b.Host.Stage != "production" {
		return operation{}, nil, access.ErrConflict
	}
	// Standalone server packages have no project boundary, so they may
	// only be opened on their original server, engine and SSH identity.
	if o.ProjectID == "" && (o.Host.TargetID != b.Host.TargetID || o.Host.Engine != b.Host.Engine || o.Host.Fingerprint != b.Host.Fingerprint) {
		return operation{}, nil, access.ErrDenied
	}
	var sealed []byte
	err = tx.QueryRowContext(ctx, "SELECT ciphertext FROM containers_packages WHERE space_id=? AND project_id=? AND id=? AND digest=? AND kind=?",
		b.Actor.Space, o.ProjectID, id, o.Digest, kind).Scan(&sealed)
	if err != nil {
		return operation{}, nil, access.ErrConflict
	}
	return o, sealed, nil
}
