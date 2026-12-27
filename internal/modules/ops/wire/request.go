// Package wire is the private one-operation protocol between an authorized
// controller and the SSH executor. No HTTP request is decoded as a Request.
package wire

type Request struct {
	Kind, Root, Path, Content, Expected, Baseline string
	Check                                         bool
	Args                                          []string
	Timeout                                       int
}
