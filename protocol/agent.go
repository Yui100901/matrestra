// Package protocol describes the optional agent boundary. The platform never
// starts a Node process unless the separate agent integration is installed.
package protocol

const (
	AgentVersion       = 1
	MaxAgentFrameBytes = 1 << 20
)

type AgentEnvelope struct {
	Version   int    `json:"version"`
	SessionID string `json:"sessionId"`
	RequestID string `json:"requestId"`
	Kind      string `json:"kind"`
}
