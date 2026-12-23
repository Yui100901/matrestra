// Package domain contains the authorization predicates. It is independent of
// HTTP, persistence, browser capabilities and business implementations.
package domain

import (
	"regexp"

	"github.com/Yui100901/matrestra/api"
)

var stable = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
var Whole = api.Scope{Project: "*", Environment: "*", Node: "*", Object: "*"}

func Identifier(value string) bool { return stable.MatchString(value) }

func Valid(sc api.Scope, wildcard bool) bool {
	for _, v := range []string{sc.Project, sc.Environment, sc.Node, sc.Object} {
		if !(wildcard && v == "*") && !stable.MatchString(v) {
			return false
		}
	}
	return true
}

// Covers compares one complete tuple. It cannot combine the project in
// one row with the node or environment of any other row.
func Covers(limit, target api.Scope) bool {
	fits := func(a, b string) bool { return a == "*" || a == b }
	return Valid(limit, true) && Valid(target, true) && fits(limit.Project, target.Project) && fits(limit.Environment, target.Environment) && fits(limit.Node, target.Node) && fits(limit.Object, target.Object)
}

func Active(now, start, end int64) bool { return now >= start && (end == 0 || now < end) }
func Contains(start, end, from, until int64) bool {
	return start <= from && (end == 0 || until != 0 && until <= end)
}
