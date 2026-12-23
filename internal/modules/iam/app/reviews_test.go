package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestR4DistinctEntryPointsDoNotImplyIndependentPeople(t *testing.T) {
	person := func(principal, member, personID string) identity {
		return identity{principal: principal, person: personID, member: api.Member{ID: member, Kind: "person"}}
	}
	first := person("login1", "seat1", "alice")
	second := person("login2", "seat2", "alice")
	peer := person("login3", "seat3", "bob")
	if independent(first, first) || independent(first, second) || independent(first, person("login4", "seat4", "")) || !independent(first, peer) {
		t.Fatal("entry point substituted for person")
	}
	for _, kind := range []string{"automation", "application", "device"} {
		peer.member.Kind = kind
		if independent(first, peer) || independent(peer, first) {
			t.Fatal("machine participated", kind)
		}
	}
}
