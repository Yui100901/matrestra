package host

import (
	"context"
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/licenses"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/products"
)

func TestLicenseReconfirmUpgrade(t *testing.T) {
	old := licenses.Bundle
	files := fstest.MapFS{}
	for _, name := range []string{"001_licenses.sql", "002_bindings.sql", "003_leases.sql", "004_cutovers.sql", "005_calendar_months.sql"} {
		path := "migrations/" + name
		body, err := fs.ReadFile(old.Migrations, path)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = &fstest.MapFile{Data: body}
	}
	old.Migrations = files
	h := newLab(t, catalog.Bundle, nodes.Bundle, identity.Bundle, products.Bundle, old)
	err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for space, generation := range map[string]int{"east": 1, "west": 7} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO license_registry(space_id,id,product_id,revision,generation,status,key_version,digest,hint,issued_at,changed_at,activated_at,expires_at,duration_seconds,binding_limit,seat_limit,entitlements)
 VALUES(?,'license','product',2,1,'open',1,randomblob(32),'sample',1,2,2,60002,60,1,1,'[]')`, space); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO license_bindings(space_id,id,product_id,license_id,installation_id,device_id,generation,bound_at)
 VALUES(?,'binding','product','license','installation','device',?,2)`, space, generation); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO license_activations(space_id,device_id,request_hash,command_hash,binding_id,at)
 VALUES(?,'device',zeroblob(32),zeroblob(32),'binding',2)`, space); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.bundles[len(h.bundles)-1] = licenses.Bundle
	for range 2 {
		h.reopen()
		var count int
		err = h.db.Read().QueryRow(`SELECT count(*) FROM license_activations a JOIN license_bindings b
 ON b.space_id=a.space_id AND b.id=a.binding_id WHERE b.reactivation_required=0 AND b.bound_at=2 AND b.ended_at=0
 AND b.generation=a.binding_generation AND ((a.space_id='east' AND a.binding_generation=1) OR (a.space_id='west' AND a.binding_generation=7))`).Scan(&count)
		if err != nil || count != 2 {
			t.Fatal("old receipt pinned to incorrect generation", count, err)
		}
	}
}
