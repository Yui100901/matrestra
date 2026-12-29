package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestVersionSummaryUsesComparableMeasurements(t *testing.T) {
	image := func(platform, name, digest string) api.VersionImage {
		return api.VersionImage{Platform: platform, Stack: "shop", Service: name, Name: name + "-1", Actual: digest, State: "match"}
	}
	report := api.ServiceVersionReport{Rows: []api.VersionReportRow{
		{State: "match", Images: []api.VersionImage{image("linux/amd64", "db", "db"), image("linux/amd64", "web", "one")}},
		{State: "match", Images: []api.VersionImage{image("linux/arm64", "web", "two")}},
		{State: "unreachable", Previous: &api.VersionObservation{Actual: api.DeployBaseline{Digest: "historic"}}},
	}}
	summarizeVersions(&report)
	if report.Mixed || report.Counts.Unreachable != 1 || report.Counts.Match != 2 {
		t.Fatal("compared architectures, different components or old observations", report)
	}
	report.Rows[1].Images[0].Platform = "linux/amd64"
	summarizeVersions(&report)
	if !report.Mixed {
		t.Fatal("ignored real split across replicas")
	}
}

func TestVersionRowPriority(t *testing.T) {
	for _, tc := range []struct{ file, container, want string }{
		{"match", "unknown", "unknown"}, {"unknown", "unreachable", "unreachable"},
		{"unreachable", "missing", "different"}, {"match", "stopped", "different"},
		{"not_checked", "match", "match"}, {"stale", "different", "stale"}, {"different", "stale", "stale"},
	} {
		got := combinedState(api.VersionReportRow{File: api.ServiceVersionResult{State: tc.file}, Images: []api.VersionImage{{State: tc.container}}})
		if got != tc.want {
			t.Errorf("file %q runtime %q got %q want %q", tc.file, tc.container, got, tc.want)
		}
	}
}
