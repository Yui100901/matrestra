package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
)

func TestMountProjectionBoundToAuthorizedPaths(t *testing.T) {
	p := mountPlan{query: api.SSHMountQuery{Mount: "/srv"}, evidence: mountEvidence{Boot: "trusted", Identity: "1 8:1", Total: 500}}
	items := contract.MountSources{Objects: []contract.MountSource{
		{Item: api.SSHMountObject{Kind: "artifact"}, Paths: []string{"/srv/private-slot/payload"}},
		{Item: api.SSHMountObject{Kind: "image", State: "unverified"}},
		{Item: api.SSHMountObject{Kind: "volume"}, Paths: []string{"/unknown"}},
		{Item: api.SSHMountObject{Kind: "workspace"}, Paths: []string{"~/build/project"}, WorkspaceRun: "run"},
		{Item: api.SSHMountObject{Kind: "ops"}, Paths: []string{"/srv/../etc"}},
	}}
	var out api.SSHMountAttribution
	req, indexes := mountRequest(p, items, &out)
	if len(req.Rows) != 3 || len(indexes) != 3 || req.Rows[2].Run != "run" {
		t.Fatal(req)
	}
	raw := `{"boot":"trusted","identity":"1 8:1","total":500,"used":300,"rows":[
		{"state":"measured","bytes":100,"path":"hidden-engine-location"},{"state":"other"},{"state":"changed"}]}`
	got, ok := mountResult(out, req, indexes, []byte(raw))
	if !ok || got.Status != "partial" || len(got.Items) != 4 || got.Items[2].State != "changed" ||
		got.Items[1].Bytes != nil || got.Items[3].State != "unverified" || *got.AttributedBytes != 100 || *got.UnattributedBytes != 200 {
		t.Fatal(got)
	}
	visible, _ := json.Marshal(got)
	for _, s := range []string{"hidden-engine-location", "private-slot", "/etc", "~/build", "/unknown"} {
		if strings.Contains(string(visible), s) {
			t.Fatal("internal path leaked")
		}
	}
	for _, bad := range []string{
		strings.Replace(raw, "trusted", "other", 1),
		strings.Replace(raw, "1 8:1", "2 8:1", 1),
		strings.Replace(raw, "500", "600", 1),
		strings.Replace(raw, "100", "-1", 1),
		strings.Replace(raw, "100", "301", 1),
		strings.Replace(raw, "changed", "secret", 1),
		strings.Replace(raw, "100", "null", 1),
		strings.Replace(raw, "300", "501", 1),
		strings.Replace(raw, `{"state":"other"},`, "", 1),
	} {
		if _, ok := mountResult(out, req, indexes, []byte(bad)); ok {
			t.Fatal("accepted changed evidence or malformed response")
		}
	}
	if out.Items[0].Bytes != nil {
		t.Fatal("partial mutation escaped validation")
	}
}

func TestMountScanBoundedWithoutPartialLayerGroups(t *testing.T) {
	var in contract.MountSources
	for i := 0; i < 300; i++ {
		in.Objects = append(in.Objects, contract.MountSource{Paths: []string{"/" + strings.Repeat("a", 481), "/" + strings.Repeat("b", 510)}})
	}
	var out api.SSHMountAttribution
	req, _ := mountRequest(mountPlan{}, in, &out)
	raw, _ := json.Marshal(req)
	if len(raw) >= 64<<10 || len(req.Rows) == 0 || len(req.Rows) >= len(in.Objects) || len(out.Notes) != 1 || out.Notes[0] != "limited" {
		t.Fatal(len(raw), len(req.Rows), out.Notes)
	}
	for _, row := range req.Rows {
		if len(row.Paths) != 2 {
			t.Fatal("partial layers")
		}
	}
}
