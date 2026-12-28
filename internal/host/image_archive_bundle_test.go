package host

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func archiveFixture(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	z := gzip.NewWriter(&data)
	var entries []domain.ArchiveEntry
	for i, platform := range []string{"amd64", "amd64", "arm64"} {
		v := fixtureImage()
		v.Config = bytes.Replace(v.Config, []byte("amd64"), []byte(platform), 1)
		v.Config = append(v.Config, bytes.Repeat([]byte(" "), i)...)
		m, _ := domain.ParseManifest(v.Manifest, domain.Sum(v.Manifest))
		m.Config = domain.Describe(domain.Config, v.Config)
		v.Manifest, _ = json.Marshal(m)
		entries = append(entries, domain.ArchiveEntry{Image: v, Pin: v.Pin("linux/" + platform)})
	}
	if err := domain.WriteArchiveBundle(t.Context(), z, entries); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestImageArchiveBundlePermissionsAndIsolation(t *testing.T) {
	h := newContainerLab(t, "test")
	file := archiveFixture(t)
	read := func() *bytes.Reader { return bytes.NewReader(file) }
	if _, err := h.service.UploadBundle(h.reviewer, h.source, read()); !errors.Is(err, access.ErrDenied) {
		t.Fatal("upload permission", err)
	}
	if _, err := h.service.UploadBundle(h.actor, h.source, bytes.NewReader(file[:len(file)-2])); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("gzip truncation", err)
	}
	list, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
	if err != nil || len(list.Items) != 0 {
		t.Fatal("partial archive published", err)
	}
	out, err := h.service.UploadBundle(h.actor, h.source, read())
	if err != nil || len(out.Items) != 3 || !out.Gzip || out.Digest != domain.Sum(file) || out.Bytes != int64(len(file)) {
		t.Fatal("bundle", err)
	}
	if out.Items[2].Platform != "linux/arm64" || out.Items[2].PackageID != "" || h.runtime.imports != 0 {
		t.Fatal("incompatible image published or Docker used")
	}
	in := api.ImageArchiveSelection{Gzip: true}
	for _, item := range out.Items[:2] {
		op := h.get(t, item.PackageID)
		if op.Image != item.Image || op.Manifest != item.Manifest || op.State != "success" || op.Kind != "export" {
			t.Fatal("archive row identity")
		}
		in.Items = append(in.Items, op.ContainerRef)
	}
	deny := func() io.Writer { t.Fatal("download started before every member was authorized"); return io.Discard }
	if err = h.service.DownloadBundle(h.actor, in, deny); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing export grant", err)
	}
	h.bind(t, h.user, h.create(t, "archive-grant", "containers.read", "containers.image", "containers.archive"), iam.Whole)
	first, second := in.Items[0], in.Items[1]
	for _, change := range []func(*api.ContainerRef){
		func(v *api.ContainerRef) { v.Revision++ }, func(v *api.ContainerRef) { v.ProjectID += "other" }, func(v *api.ContainerRef) { *v = first },
	} {
		invalid := api.ImageArchiveSelection{Items: []api.ContainerRef{first, second}}
		change(&invalid.Items[1])
		if err = h.service.DownloadBundle(h.actor, invalid, deny); err == nil {
			t.Fatal("invalid bundle approved")
		}
	}
	for _, compressed := range []bool{false, true} {
		var data bytes.Buffer
		in.Gzip = compressed
		if err = h.service.DownloadBundle(h.actor, in, func() io.Writer { return &data }); err != nil {
			t.Fatal(err)
		}
		round, err := domain.StageArchiveBundle(t.Context(), &data)
		if err != nil || len(round.Entries) != 2 || round.Gzip != compressed {
			t.Fatal("collection export", err)
		}
		for i, v := range round.Entries {
			if v.Pin.ID != out.Items[i].Image || len(v.Tags) != 0 {
				t.Fatal("identity changed or untrusted tags retained")
			}
		}
		round.Close()
	}
	if h.runtime.imports != 0 {
		t.Fatal("unconfirmed engine import")
	}
	plan, err := h.service.Preview(h.actor, api.ContainerPreview{Kind: "import", Target: h.destination, PackageID: first.ID, Reason: "核验归档内所选镜像"})
	if err != nil || plan.State != "preview" || plan.Image != out.Items[0].Image {
		t.Fatal("selection", err)
	}
	h.apply(t, plan, h.actor, "execute")
	h.worker.Cycle(t.Context())
	if op := h.get(t, plan.ID); op.State != "success" || h.runtime.imports != 1 {
		t.Fatal("selected archive import", op.State, op.Outcome)
	}
}
