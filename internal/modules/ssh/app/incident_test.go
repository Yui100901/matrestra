package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func TestIncidentBoundary(t *testing.T) {
	const fixture = `{"intervalMs":830,"cpu":[{"pid":82,"name":"worker --password","rss":345,"cpu":112.2,"unit":"invalid service"}],"memory":[],"ports":[{"address":"::1","port":8000,"protocol":"tcp6","process":"unverified"}],"notes":["owner_partial"]}`
	v, err := decodeIncident([]byte(fixture))
	if err != nil || v.Status != "partial" || v.CPU[0].Name != "…" || v.CPU[0].Unit != "" || v.Ports[0].Process != "" {
		t.Fatal(v, err)
	}
	for old, invalid := range map[string]string{
		"830": "0", "82": "-1", "345": "-1", "8000": "65536", "::1": "unknown", "tcp6": "unknown", "owner_partial": "bad payload", `"memory":[]`: `"memory":null`,
	} {
		if _, err := decodeIncident([]byte(strings.Replace(fixture, old, invalid, 1))); err == nil {
			t.Fatalf("accepted invalid %q", old)
		}
	}
}

func TestSelectedFactsAndMinuteCadence(t *testing.T) {
	target := api.SSHInspectionTarget{Target: api.SSHRef{NodeID: "a"}, SnapshotID: "same"}
	in := api.SSHInspectionRequest{Action: "baseline", ReferenceID: "a", Fields: []string{"kernel", "disks"}, Targets: []api.SSHInspectionTarget{target}}
	if !validateInspection(in, 0) {
		t.Fatal("selected baseline rejected")
	}
	sample := &api.SSHServerSample{Kernel: "5", System: "other", Disks: []api.SSHDisk{{Mount: "/var", TotalBytes: 2000, UsedBytes: 980}}}
	v := factsOnly(sample, in.Fields)
	if v.Kernel != "5" || v.System != "" || len(v.Disks) != 1 || v.Disks[0].TotalBytes != 2000 || v.Disks[0].UsedBytes != 0 || sample.Disks[0].UsedBytes != 980 {
		t.Fatal("unselected facts", v)
	}
	in.ReferenceID = "b"
	if validateInspection(in, 0) {
		t.Fatal("unselected server")
	}
	in.ReferenceID = ""
	for _, field := range []string{"kernel", "uptime", "password"} {
		in.Fields = []string{"kernel", field}
		if validateInspection(in, 0) {
			t.Fatal("invalid field", field)
		}
	}
	in = api.SSHInspectionRequest{Action: "schedule", IntervalMinutes: 5, Targets: []api.SSHInspectionTarget{target}}
	if !validateInspection(in, 0) || inspectionCadence(0, 5) != int64(5*time.Minute/time.Millisecond) {
		t.Fatal("minute interval")
	}
	in.IntervalHours = 1
	if validateInspection(in, 0) {
		t.Fatal("ambiguous duration")
	}
	in.IntervalHours = 0
	in.Targets[0].Services = []api.ServiceRef{{ID: "a"}}
	if validateInspection(in, 0) {
		t.Fatal("schedule included service silencing")
	}
}
