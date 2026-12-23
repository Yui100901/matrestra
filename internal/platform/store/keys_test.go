package store

import (
	"bytes"
	"errors"
	"testing"
)

func TestSubkeysAreBoundToInstanceAndPurpose(t *testing.T) {
	ctx := t.Context()
	master := key()
	db := database(t, t.TempDir(), master)
	other := database(t, t.TempDir(), master)
	derive := func(db *DB, purpose string) []byte {
		k, err := db.Subkey(ctx, master, purpose)
		if err != nil || len(k) != 32 {
			t.Fatal("derivation failed", err)
		}
		return k
	}
	key1 := derive(db, "vault")
	if !bytes.Equal(key1, derive(db, "vault")) || bytes.Equal(key1, master) || bytes.Equal(key1, derive(db, "license")) || bytes.Equal(key1, derive(other, "vault")) {
		t.Fatal("domain separation")
	}
	for _, invalid := range [][]byte{nil, key()} {
		if k, err := db.Subkey(ctx, invalid, "vault"); k != nil || !errors.Is(err, ErrKey) {
			t.Fatal("accepted foreign key")
		}
	}
}
