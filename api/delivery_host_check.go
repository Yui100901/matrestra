package api

// DeliveryHostCheck is a local, read-only check of one authorized project
// reference. It never returns a login name, address, fingerprint or secret.
type DeliveryHostCheck struct {
	Build  string `json:"build"`
	Deploy string `json:"deploy"`
}
