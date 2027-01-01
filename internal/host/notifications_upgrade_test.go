package host

import (
	"context"
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/vault"
)

func TestNotificationEmailMinimumUpgrade(t *testing.T) {
	old := notifications.Bundle
	files := fstest.MapFS{}
	for _, name := range []string{"001_mail.sql", "002_verification_queue.sql", "003_inbox.sql", "004_external_jobs.sql"} {
		path := "migrations/" + name
		body, err := fs.ReadFile(old.Migrations, path)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = &fstest.MapFile{Data: body}
	}
	old.Migrations = files
	h := newLab(t, vault.Bundle, old)
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO notification_subscriptions(space_id,member_id,revision,minimum,connection,mounts,operations,incidents,external_jobs)
 VALUES ('east','same',4,'failure',1,0,1,0,0)`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO notification_email(space_id,member_id,actor,revision,devices,services)
 VALUES ('east','same','{}',3,0,1),('west','same','{}',7,1,0)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.bundles[len(h.bundles)-1] = notifications.Bundle
	for range 2 {
		h.reopen()
		var count int
		err := h.db.Read().QueryRow(`SELECT count(*) FROM notification_email WHERE minimum='normal' AND mounts=0 AND workflow_mail=0
 AND ((space_id='east' AND revision=3 AND devices=0 AND services=1) OR
 (space_id='west' AND revision=7 AND devices=1 AND services=0))`).Scan(&count)
		if err != nil || count != 2 {
			t.Fatal("upgrade changed delivery preferences", count, err)
		}
		err = h.db.Read().QueryRow(`SELECT count(*) FROM notification_subscriptions
 WHERE space_id='east' AND member_id='same' AND revision=4 AND minimum='failure'
 AND connection=1 AND mounts=0 AND operations=1 AND incidents=0 AND external_jobs=0 AND workflows='[]'`).Scan(&count)
		if err != nil || count != 1 {
			t.Fatal("upgrade changed inbox subscriptions", count, err)
		}
	}
}
