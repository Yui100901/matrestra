package device

import (
	"encoding/json"
	"time"
)

const (
	WSSPath     = "/device/v1/stream"
	WSSProtocol = "matrestra.device.v1"
)

// EncodeReply is shared by all device adapters. Current replies (including
// bounded action inputs) fit the stricter control budget.
func EncodeReply(r Response) []byte {
	if r.Valid() {
		if b, err := json.Marshal(r); err == nil && len(b) <= ControlLimit {
			return b
		}
	}
	b, _ := json.Marshal(Reply(time.Now(), Request{}, Unavailable))
	return b
}
