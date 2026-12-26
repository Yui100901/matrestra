package access

import (
	"errors"
	"testing"
)

func TestCreationID(t *testing.T) {
	const key = "6be52a60-6834-448b-b40b-dc309f1fa664"
	a := Subject{Space: "east", Member: "alice", MemberRevision: 1}
	get := func(actor Subject, kind, request string) string {
		t.Helper()
		id, err := CreationID(actor, kind, request)
		if err != nil || len(id) != 26 {
			t.Fatal("creation ID", id, err)
		}
		return id
	}
	const op = "projects.create"
	original := get(a, op, key)
	a.MemberRevision++
	if get(a, op, key) != original {
		t.Fatal("a new session or grant revision must not make a duplicate")
	}
	for _, other := range []string{
		get(a, "nodes.create", key),
		get(Subject{Space: "west", Member: a.Member}, op, key),
		get(Subject{Space: a.Space, Member: "bob"}, op, key),
		get(a, op, "6be52a60-6834-448b-b40b-dc309f1fa665"),
	} {
		if other == original {
			t.Fatal("crossed creation scopes")
		}
	}
	if get(a, op, "") == get(a, op, "") {
		t.Fatal("legacy IDs must remain independent")
	}
	for _, bad := range []string{"x", key + " ", "00000000-0000-0000-0000-000000000000"} {
		if id, err := CreationID(a, op, bad); id != "" || !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted invalid request ID", err)
		}
	}
}
