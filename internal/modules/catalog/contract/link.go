// Package contract defines the stable reference supplied by a resource owner.
package contract

type Link struct {
	Space, Owner, Kind, ID, Target string
	Revision                       int64
}
