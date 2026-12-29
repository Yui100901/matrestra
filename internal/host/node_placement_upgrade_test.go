package host

import (
	"context"
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
)

func TestInventoryGroupPlacementUpgrade(t *testing.T) {
	old := nodes.Bundle
	names, err := fs.Glob(old.Migrations, "migrations/00[1-6]_*.sql")
	if err != nil || len(names) != 6 {
		t.Fatal("legacy node migrations", err)
	}
	files := fstest.MapFS{}
	for _, name := range names {
		raw, err := fs.ReadFile(old.Migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: raw}
	}
	old.Migrations = files
	h := newLab(t, catalog.Bundle, old)
	// An earlier placement cannot be inferred from an identical device and
	// role. The old schema only proves the group's last revision per space.
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO node_types VALUES
 ('east','type','device','lamp',1),('west','type','device','lamp',1);
INSERT INTO node_releases VALUES ('east','type',1,'lamp','{}',1),('west','type',1,'lamp','{}',1);
INSERT INTO node_instances VALUES ('east','device','lamp','type',1,1,0),('west','device','lamp','type',1,1,0);
INSERT INTO node_groups(space_id,id,name,revision,retired) VALUES ('east','room','group',3,0),('west','room','group',5,0);
INSERT INTO node_members VALUES ('east','room','device','main'),('west','room','device','main');`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.bundles[len(h.bundles)-1] = nodes.Bundle
	for range 2 {
		h.reopen()
		for space, want := range map[string]int{"east": 3, "west": 5} {
			var got int
			err := h.db.Read().QueryRow(`SELECT placement_revision FROM node_members
 WHERE space_id=? AND group_id='room' AND node_id='device' AND scene_role='main'`, space).Scan(&got)
			if err != nil || got != want {
				t.Fatal("legacy member", space, got, err)
			}
		}
	}
}
