package host

import (
	"context"
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
)

func TestEventInboxUpgrade(t *testing.T) {
	old := events.Bundle
	files := fstest.MapFS{}
	for _, file := range []string{"migrations/001_feed.sql", "migrations/002_topic.sql"} {
		body, err := fs.ReadFile(old.Migrations, file)
		if err != nil {
			t.Fatal(err)
		}
		files[file] = &fstest.MapFile{Data: body}
	}
	old.Migrations = files
	h := newLab(t, catalog.Bundle, nodes.Bundle, identity.Bundle, telemetry.Bundle, old)
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO event_feed(seq,id,space_id,node_id,field,kind,record_id,body) VALUES
 (14,'first','east','node','event.alert','event','a','{}'),
 (18,'second','west','node','event.alert','event','b','{}'),
 (27,'third','east','node','event.alert','event','c','{}')`); err != nil {
			return err
		}
		// Two members may receive the same event. The outbox can deliver newer
		// events first, so neither the delivery rowid nor the event ID is a cursor.
		_, err := tx.ExecContext(ctx, `INSERT INTO event_deliveries(space_id,member_id,event_id,revision) VALUES
 ('east','one','third',3), ('west','one','second',2), ('east','two','first',1), ('east','one','first',1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.bundles[len(h.bundles)-1] = events.Bundle
	for range 2 {
		h.reopen()
		var total, matches int
		if err := h.db.Read().QueryRow(`SELECT count(*),count(f.id) FROM event_deliveries d LEFT JOIN event_feed f
 ON d.space_id=f.space_id AND d.event_seq=f.seq AND d.event_id=f.id`).Scan(&total, &matches); err != nil || total != 4 || matches != 4 {
			t.Fatal("historical delivery cursor", total, matches, err)
		}
		var id string
		var rev int
		if err := h.db.Read().QueryRow(`SELECT event_id,revision FROM event_deliveries WHERE space_id='east' AND member_id='one'
 AND event_seq<27 ORDER BY event_seq DESC LIMIT 1`).Scan(&id, &rev); err != nil || id != "first" || rev != 1 {
			t.Fatal("legacy page", id, rev, err)
		}
	}
}
