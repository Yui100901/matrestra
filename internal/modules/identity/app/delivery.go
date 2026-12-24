package app

import "github.com/Yui100901/matrestra/protocol/device"

// Project only transport milestones. Inputs, outputs, attempts, session
// references and business outcomes remain outside identity.read.
func delivery(req device.Request, body []byte) string {
	if req.Operation != "action" {
		return ""
	}
	var q device.ActionRequest
	var reply device.ActionReply
	if device.Decode(req.Body, &q) != nil || device.Decode(body, &reply) != nil {
		return ""
	}
	switch {
	case q.Mode == "pull" && reply.Command != nil:
		return "issued"
	case q.Mode == "received" && reply.Status != nil && reply.Status.State == "received":
		return "received"
	case q.Mode == "result" && reply.Status != nil:
		return "returned"
	}
	return ""
}
