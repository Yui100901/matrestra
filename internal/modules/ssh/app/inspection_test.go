package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestInspectionWindowsAndSnapshots(t *testing.T) {
	m := &api.SSHMaintenance{StartsAt: 10, EndsAt: 20}
	if maintenanceActive(m, 9) || !maintenanceActive(m, 10) || maintenanceActive(m, 20) {
		t.Fatal("maintenance boundary")
	}
	m.EndedAt = 11
	if maintenanceActive(m, 12) {
		t.Fatal("ended window still active")
	}
	n := api.SSHInspectionTarget{Target: api.SSHRef{NodeID: "server"}}
	req := api.SSHInspectionRequest{Targets: []api.SSHInspectionTarget{n}, Action: "maintenance", Reason: "upgrade", StartsAt: 10, EndsAt: 20}
	if !validateInspection(req, 5) || validateInspection(req, 20) {
		t.Fatal("maintenance request")
	}
	req.Targets = append(req.Targets, n)
	if validateInspection(req, 5) {
		t.Fatal("duplicate target")
	}
	v := api.SSHInspections{Baseline: &api.SSHInspectionSnapshot{ID: "initial", Sample: &api.SSHServerSample{Kernel: "old"}}}
	item := api.SSHInspectionSnapshot{Sample: &api.SSHServerSample{Kernel: "latest"}}
	for i := 1; i <= inspectionLimit+5; i++ {
		item.CreatedAt = int64(i)
		item.Collection.Status = "ready"
		recordInspection(&v, item)
	}
	item.Collection.Status = "timeout"
	recordInspection(&v, item)
	v.Baseline = &api.SSHInspectionSnapshot{ID: "new", Sample: &api.SSHServerSample{Kernel: "new"}}
	if len(v.History) != inspectionLimit || v.History[0].Sample != nil || v.History[1].Sample.Kernel != "latest" || v.History[1].BaselineID != "initial" || v.History[1].Baseline.Kernel != "old" {
		t.Fatal("failed/retained snapshot changed", v)
	}
}
