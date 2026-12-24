package app

import (
	"database/sql"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestAppPreflightScope(t *testing.T) {
	s := new(Service)
	tx := new(sql.Tx)
	ref := api.OperationRef{InstanceID: "room", Key: "meeting", Version: 1}
	ctx := s.AppPreflight(t.Context(), tx, ref)
	chosen := selected(ctx, tx, ref)
	if chosen == nil || chosen.space != "" || chosen.resolved.Op.View.Source != "" {
		t.Fatal("a preflight cannot authorize itself")
	}
	if selected(ctx, nil, ref) != nil || selected(ctx, new(sql.Tx), ref) != nil || selected(t.Context(), tx, ref) != nil {
		t.Fatal("preflight crossed a transaction or request")
	}
	for _, other := range []api.OperationRef{
		{InstanceID: "other", Key: ref.Key, Version: ref.Version},
		{InstanceID: ref.InstanceID, Key: "dim", Version: ref.Version},
		{InstanceID: ref.InstanceID, Key: ref.Key, Version: 2},
	} {
		if selected(ctx, tx, other) != nil {
			t.Fatal("different operation reused the selection")
		}
	}
}
