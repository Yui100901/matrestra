package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/licenses"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/products"
)

func TestLicenseCalendarUpgrade(t *testing.T) {
	previous := licenses.Bundle
	old := fstest.MapFS{}
	names, err := fs.Glob(previous.Migrations, "migrations/00[1-4]_*.sql")
	if err != nil || len(names) != 4 {
		t.Fatal("previous license schema", err)
	}
	for _, name := range names {
		data, err := fs.ReadFile(previous.Migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		old[name] = &fstest.MapFile{Data: data}
	}
	previous.Migrations = old
	h := newLab(t, catalog.Bundle, nodes.Bundle, identity.Bundle, products.Bundle, previous)
	ctx := t.Context()
	if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO license_registry
 (space_id,id,product_id,revision,generation,status,key_version,digest,hint,issued_at,changed_at,activated_at,expires_at,duration_seconds,binding_limit,seat_limit,entitlements)
 VALUES('east','legacy','product',2,1,'open',1,zeroblob(32),'sample',500,1000,1000,61000,60,3,2,CAST('["pro"]' AS BLOB));
 INSERT INTO license_events(space_id,license_id,revision,action,subject,at,expires_at,duration_seconds)
 VALUES('east','legacy',1,'licenses.issue','seller',500,0,60),
 ('east','legacy',2,'licenses.activate','device',1000,61000,60);`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.bundles[len(h.bundles)-1] = licenses.Bundle
	for range 2 {
		h.reopen()
		var valid bool
		err := h.db.Read().QueryRowContext(ctx, `SELECT duration_seconds=60 AND duration_months=0 AND month_anchor_day=0
 AND activated_at=1000 AND expires_at=61000 AND revision=2
 AND (SELECT count(*) FROM license_events WHERE duration_months=0 AND duration_seconds=60)=2
 FROM license_registry WHERE id='legacy'`).Scan(&valid)
		if err != nil || !valid {
			t.Fatal("legacy seconds or deadlines changed on upgrade", err)
		}
	}
}

func TestLicenseCalendarWireCompatibility(t *testing.T) {
	// Receipt lookup hashes the canonical marshaled command. Existing
	// requests must remain byte-identical, including their field order.
	for _, legacy := range []string{
		`{"id":"","productId":"p","requestId":"issue-request","revision":0,"action":"issue","count":1,"terms":{"durationSeconds":60,"bindingLimit":3,"seatLimit":2,"entitlements":["pro"]}}`,
		`{"id":"l","productId":"p","requestId":"renew-request","revision":1,"action":"renew","seconds":60}`,
	} {
		var c api.LicenseChange
		if err := json.Unmarshal([]byte(legacy), &c); err != nil {
			t.Fatal(err)
		}
		if raw, err := json.Marshal(c); err != nil || string(raw) != legacy {
			t.Fatal("legacy command changed", string(raw), err)
		}
	}
	raw, err := json.Marshal(api.License{MonthAnchorDay: 31})
	if err != nil || bytes.Contains(bytes.ToLower(raw), []byte("anchor")) || bytes.Contains(raw, []byte("durationMonths")) {
		t.Fatal("internal or zero month values exposed", err)
	}
}
