package app

import (
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDifferentRolesCannotSeparateOnePerson(t *testing.T) {
	applicant := access.Subject{Space: "one", Principal: "primary", Person: "person", Member: "member", MemberRevision: 1}
	other := access.Subject{Space: "one", Principal: "another", Person: "other", Member: "administration", MemberRevision: 2}
	if !distinct(applicant, other) {
		t.Fatal("distinct reviewer")
	}
	for _, alias := range []access.Subject{
		{Space: "one", Principal: "admin", Person: applicant.Person, Member: "administrator", MemberRevision: 9},
		{Space: "one", Principal: applicant.Principal, Person: "other", Member: "another"},
		{Space: "one", Principal: "admin", Person: "other", Member: applicant.Member},
		{Space: "one", Principal: "admin", Member: "unverified"},
		{Space: "elsewhere", Principal: "admin", Person: "other", Member: "administrator"},
	} {
		if distinct(applicant, alias) {
			t.Fatal("self or foreign review", alias)
		}
	}
}
