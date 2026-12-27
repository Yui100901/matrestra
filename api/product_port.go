package api

import (
	"regexp"
	"strings"
)

// ProductPort is the wire name of a named delivery.shell artifact.
// The suffix keeps valid file aliases such as "token" outside credential
// parameter syntax. Published v1 step definitions stay byte-for-byte stable.
func ProductPort(name string) string { return "product_" + name + "_id" }

var namedProduct = regexp.MustCompile(`^product_[a-z][a-z0-9_]{0,39}_id$`)

func PortProduct(port string) (string, bool) {
	if !namedProduct.MatchString(port) {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimPrefix(port, "product_"), "_id"), true
}
