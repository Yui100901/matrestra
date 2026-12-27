package app

import (
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestDirectImageScope(t *testing.T) {
	id := domain.Sum(nil)
	pkg := strings.Repeat("A", 26)
	for _, v := range []api.ContainerPreview{
		{Kind: "tag", Image: id, Tag: "project/orders:v2"},
		{Kind: "untag", Image: id, Tag: "orders:v1"},
		{Kind: "deploy", Image: id, Name: "orders-test"},
		{Kind: "remove", Image: id},
		{Kind: "export", Image: id},
		{Kind: "import", PackageID: pkg},
		{Kind: "push", Image: id, Tag: "prod"},
		{Kind: "pull", Tag: "verified", Manifest: id},
	} {
		v.Reason = "release"
		if !validPreview(v) {
			t.Fatal("rejected", v.Kind)
		}
		var d transition
		d.Change.Action = "execute"
		d.Before.Kind = v.Kind
		d.Before.Host.Stage = "test"
		if d.requiresProof() || d.direct() {
			t.Fatal("missing impact review", v.Kind)
		}
		d.Before.Host.Stage = "production"
		if !d.requiresProof() || d.direct() {
			t.Fatal("missing production proof", v.Kind)
		}
		v.ContainerID = strings.Repeat("a", 64)
		if validPreview(v) {
			t.Fatal("mixed with container control", v.Kind)
		}
	}
	for _, v := range []api.ContainerPreview{
		{Kind: "tag", Image: "repository:latest", Tag: "team/orders:old"},
		{Kind: "untag", Image: id, Tag: ""},
		{Kind: "deploy", Image: id, Name: strings.Repeat("a", 64)},
		{Kind: "deploy", Image: id, Name: "with space"},
		{Kind: "deploy", Image: id, Name: "ok", Tag: "tag"},
		{Kind: "tag", Image: id, Tag: "implicit"},
		{Kind: "push", Image: id, Tag: "other.example/team/orders:bad"},
		{Kind: "pull", Tag: "unverified"},
		{Kind: "pull", Manifest: id},
		{Kind: "pull", Manifest: id, Tag: "ok", Image: id},
		{Kind: "remove", Image: id, Tag: "latest"},
		{Kind: "remove", Image: "latest"},
		{Kind: "import", PackageID: pkg, Image: id},
		{Kind: "export", Image: id, PackageID: pkg},
		{Kind: "build", Image: id},
		{Kind: "stop", Image: id, ContainerID: strings.Repeat("c", 64)},
	} {
		v.Reason = "release"
		if validPreview(v) {
			t.Fatal("accepted", v.Kind)
		}
	}
}
