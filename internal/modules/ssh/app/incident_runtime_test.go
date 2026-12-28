package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestIncidentCgroupNeedsEngineEvidence(t *testing.T) {
	id := strings.Repeat("a", 64)
	inactive := strings.Repeat("b", 64)
	sample, err := decodeIncident([]byte(`{"intervalMs":800,"cpu":[{"pid":10,"name":"worker"},{"pid":20,"name":"helper"},{"pid":21,"name":"worker"}],"memory":[{"pid":11,"name":"worker","unit":"other.service"}],"ports":[{"address":"::1","port":81,"protocol":"tcp6","pid":8,"process":"worker"}],"notes":[],"docker":{"items":[{"id":"forged"}]}}`))
	if err != nil || sample.Docker != nil {
		t.Fatal("unverified engine response", err)
	}
	raw, _ := json.Marshal(map[string]any{"owners": map[int]string{8: id, 10: id, 11: id, 42: id, 88: inactive}})
	report := api.SSHIncidentDocker{Status: "ready", Items: []api.SSHIncidentContainer{{ID: id}, {ID: strings.Repeat("c", 64)}}}
	attachIncidentProcesses(&sample, raw, &report)
	if len(report.Items) != 1 || len(report.Items[0].PIDs) != 2 || report.Items[0].PIDs[0] != 8 || report.Items[0].PIDs[1] != 10 {
		t.Fatal("unobserved pid or conflicting service", report)
	}
	report.Items[0].Ports = []api.SSHIncidentMapping{{Public: 81, Private: 80, Protocol: "tcp"}}
	attachIncidentProcesses(&sample, []byte(`{"owners":{"8":"short"}}`), &report)
	if len(report.Items) != 1 || len(report.Items[0].PIDs) != 0 {
		t.Fatal("matched by port or abbreviated ID", report)
	}
}
