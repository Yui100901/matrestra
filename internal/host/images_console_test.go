package host

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	containershttp "github.com/Yui100901/matrestra/internal/modules/containers/http"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

// The normal API, storage, authorization and worker are live. Only the
// external Docker connection is substituted.
func TestContainerImageConsole(t *testing.T) {
	testImageConsole(t, "tests/container-images.mjs")
}

func TestImageArchiveBundleDesktop(t *testing.T) {
	testImageConsole(t, "tests/container-bundles.mjs")
}

func TestImageBuildOriginsDesktop(t *testing.T) {
	testImageConsole(t, "tests/container-image-history.mjs")
}

func testImageConsole(t *testing.T, script string) {
	t.Helper()
	tag := os.Getenv("MATRESTRA_TEST_CONTAINER_WEB")
	if tag == "" {
		t.Skip("requires a built console and Chrome")
	}
	if tag != "complete" && tag != "containers" {
		t.Fatal("unsupported console")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	defer cancel()
	h := newContainerLab(t, "test")
	h.bind(t, h.user, h.create(t, "offline", "containers.read", "containers.image", "containers.archive"), domain.Whole)
	img := fixtureImage()
	file, err := img.Archive(img.Pin("linux/amd64"))
	if err != nil {
		t.Fatal(err)
	}
	name, expectedImports := "fixture.tar", 1
	if script == "tests/container-bundles.mjs" {
		file = archiveFixture(t)
		name = "fixture.tar.gz"
	}
	if script == "tests/container-image-history.mjs" {
		expectedImports = 0
		h.executable(t, []byte("verified original"))
		run := h.runContainers(t, containerNode(h.source, "build", literalInput("artifact", h.file.ID)))
		if run.Run.Status != "success" {
			t.Fatal("fixture build", run.Run.Status)
		}
	}
	src := filepath.Join(t.TempDir(), name)
	if err = os.WriteFile(src, file, 0600); err != nil {
		t.Fatal(err)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	routes := r.With(iamhttp.Protect(h.s))
	index := &search.Registry{Runtime: h.roleLab.runtime()}
	index.RegisterNames("projects", h.projectLab.service.ProjectNames)
	index.Register("containers", h.service.FindImages, "image")
	routes.Post(api.Path("resourceSearch"), httpx.Post(index.Search))
	projectshttp.Mount(routes, h.projectLab.service)
	containershttp.Mount(routes, h.service)
	deliveryhttp.Mount(routes, h.svc)
	dir := filepath.Join("..", "..", "web")
	assets := os.Getenv("MATRESTRA_TEST_CONTAINER_ASSETS")
	if assets == "" {
		assets = filepath.Join(dir, "dist-"+tag)
	}
	root, err := mountConsole(r, assets)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.worker.Cycle(ctx)
			}
		}
	}()
	cmd := exec.CommandContext(ctx, "node", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_CONTAINER_URL="+srv.URL, "TEST_CONTAINER_LOGIN="+operatorProof().Password, "TEST_IMAGE_FILE="+src)
	data, err := cmd.CombinedOutput()
	cancel()
	<-done
	if err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, data)
	}
	if h.runtime.imports != expectedImports || h.runtime.deployments != 0 {
		t.Fatalf("imports=%d deployments=%d", h.runtime.imports, h.runtime.deployments)
	}
}

func TestContainerArchiveAuthorization(t *testing.T) {
	h := newContainerLab(t, "test")
	img := fixtureImage()
	file, err := img.Archive(img.Pin("linux/amd64"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.service.UploadArchive(h.reviewer, h.source, bytes.NewReader(file)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("no image permission", err)
	}
	if _, err = h.service.UploadArchive(h.actor, h.source, bytes.NewReader(file[:len(file)/4])); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("truncated upload", err)
	}
	v, err := h.service.UploadArchive(h.actor, h.source, bytes.NewReader(file))
	if err != nil || v.State != "success" || v.PackageID != v.ID || h.runtime.imports != 0 {
		t.Fatal("offline package must not touch Docker", v, err)
	}
	denied := func(int64) io.Writer { t.Fatal("started unauthorized transfer"); return io.Discard }
	if err = h.service.DownloadArchive(h.actor, v.ContainerRef, denied); !errors.Is(err, access.ErrDenied) {
		t.Fatal("archive permission", err)
	}
	h.bind(t, h.user, h.create(t, "offline", "containers.read", "containers.image", "containers.archive"), domain.Whole)
	wrong := v.ContainerRef
	wrong.Revision++
	if err = h.service.DownloadArchive(h.actor, wrong, denied); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revision", err)
	}
	var data bytes.Buffer
	if err = h.service.DownloadArchive(h.actor, v.ContainerRef, func(size int64) io.Writer {
		if size != int64(len(file)) {
			t.Fatal("wrong archive size")
		}
		return &data
	}); err != nil || !bytes.Equal(file, data.Bytes()) {
		t.Fatal("archive changed", err)
	}
}
