package host

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (f *stackFixture) Inventory(context.Context) (docker.Inventory, error) {
	v := docker.Inventory{Containers: []docker.Item{{Name: "foreign-container", Image: domain.Sum([]byte("private")), State: "running"}}}
	for i, s := range f.last.Services {
		item := docker.Item{ID: strings.Repeat("d", 64), Name: "/" + s.Container, Image: s.Image, State: "running",
			Config: &api.ContainerConfig{Environment: []string{"private-setting-value"}}}
		if i == 1 {
			switch f.behavior {
			case "drift":
				item.Image = domain.Sum([]byte("unexpected"))
			case "stopped":
				item.State = "exited"
			case "missing":
				continue
			case "unknown":
				item.Image = "foreign-container:latest"
			}
		}
		v.Containers = append(v.Containers, item)
	}
	return v, nil
}

func TestServiceVersionComposeInventory(t *testing.T) {
	h, f, m := composeLab(t, "test")
	ref, err := h.service.FreezeCompose(h.actor, m)
	if err != nil {
		t.Fatal(err)
	}
	released := runStack(t, h, stackNode(h, ref))
	if released.State != "success" {
		t.Fatal(released)
	}
	h.svc.Versions = h.service
	in := pinnedVersions(h.target)
	var first api.ServiceVersionReport
	for _, caseRow := range []struct{ mode, state, machine string }{
		{"", "match", "match"}, {"drift", "different", "different"}, {"stopped", "stopped", "different"},
		{"missing", "missing", "different"}, {"unknown", "unknown", "unknown"}, {"transport", "unreachable", "unreachable"},
	} {
		f.behavior = caseRow.mode
		report, err := h.svc.ServiceVersionCheckBatch(h.actor, in)
		if err != nil || len(report.Rows) != 1 || len(report.Rows[0].Images) != 2 || report.Rows[0].State != caseRow.machine || report.Mixed {
			t.Fatal(caseRow.mode, report, err)
		}
		if caseRow.mode == "" {
			first = report
		}
		image := report.Rows[0].Images[1]
		if (caseRow.mode == "transport" || caseRow.mode == "unknown") && (image.Previous == nil || image.Previous.Actual != domain.Sum([]byte("web")) || image.Previous.CheckedAt == 0) {
			t.Fatal("missing prior observation", image)
		}
		if image.State != caseRow.state || image.Name != "shop-web-1" || image.Stack != "shop" || image.Service != "web" || image.Operation != released.ID || image.Expected != domain.Sum([]byte("web")) || image.CheckedAt == 0 {
			t.Fatal(caseRow.mode, image)
		}
		if caseRow.mode == "drift" && image.Actual != domain.Sum([]byte("unexpected")) || (caseRow.mode == "transport" || caseRow.mode == "unknown" || caseRow.mode == "missing") && image.Actual != "" {
			t.Fatal("receipt substituted for observation", image)
		}
		raw, _ := json.Marshal(report)
		if strings.Contains(string(raw), "private-setting-value") || strings.Contains(string(raw), "foreign-container") || strings.Contains(string(raw), "engine-") {
			t.Fatal("unrelated engine metadata in report")
		}
	}
	if f.releases != 1 {
		t.Fatal("version check re-ran compose", f.releases)
	}
	if v, err := h.svc.ServiceVersionReport(h.reviewer, first.VersionReportRef); !errors.Is(err, access.ErrDenied) || len(v.Rows) != 0 {
		t.Fatal("engine access required", v, err)
	}
	if v, err := h.svc.ServiceVersionReport(h.actor, first.VersionReportRef); err != nil || v.Counts.Stale != 1 || v.Rows[0].Images[1].State != "match" {
		t.Fatal("retained genuine observation", v, err)
	}
	h.activate(t, "containers", false)
	if v, err := h.svc.ServiceVersionReport(h.actor, first.VersionReportRef); !errors.Is(err, access.ErrDenied) || len(v.Rows) != 0 {
		t.Fatal("disabled runtime disclosed archived images", v, err)
	}
}

func TestServiceVersionDockerInventory(t *testing.T) {
	h := newContainerLab(t, "test")
	expected := fixtureImage().Pin("linux/amd64").ID
	released := runStack(t, h, containerNode(h.source, "deploy", literalInput("image", expected), literalInput("name", "app")))
	if released.State != "success" {
		t.Fatal(released)
	}
	h.svc.Versions = h.service
	report, err := h.svc.ServiceVersionCheckBatch(h.actor, pinnedVersions(h.target))
	if err != nil || report.Counts.Match != 1 || len(report.Rows) != 1 || len(report.Rows[0].Images) != 1 {
		t.Fatal(report, err)
	}
	img := report.Rows[0].Images[0]
	if img.Expected != expected || img.Actual != expected || img.Name != "app" || img.Operation != released.ID || h.runtime.deployments != 1 {
		t.Fatal(img)
	}
}
