package registry

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

type layerData struct{}

func (layerData) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestLargeRegistryRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("sends a large layer twice over loopback TLS")
	}
	const size = 65<<20 + 1
	const prefix = "/v2/lab/image/"
	hash := sha256.New()
	if _, err := io.CopyN(hash, layerData{}, size); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("sha256:%x", hash.Sum(nil))
	cfg := []byte(fmt.Sprintf(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":[%q]}}`, digest))
	meta := domain.Manifest{SchemaVersion: 2, MediaType: domain.OCI, Config: domain.Describe(domain.Config, cfg), Layers: []domain.Descriptor{{MediaType: domain.Raw, Size: size, Digest: digest}}}
	manifest, _ := json.Marshal(meta)
	pin := domain.Sum(manifest)
	var received, deny atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, prefix)
		switch {
		case r.Method == "GET" && (path == "manifests/"+pin || path == "manifests/build"):
			w.Header().Set("Docker-Content-Digest", pin)
			w.Write(manifest)
		case r.Method == "GET" && path == "blobs/"+meta.Config.Digest:
			w.Write(cfg)
		case r.Method == "GET" && path == "blobs/"+digest:
			w.Header().Set("Content-Length", strconv.Itoa(size))
			if _, err := io.CopyN(w, layerData{}, size); err != nil {
				t.Error(err)
			}
		case r.Method == "POST" && path == "blobs/uploads/":
			w.Header().Set("Location", prefix+"blobs/uploads/id")
			w.WriteHeader(http.StatusAccepted)
		case r.Method == "PUT" && (path == "blobs/uploads/id" || path == "manifests/build"):
			h := sha256.New()
			n, err := io.Copy(h, r.Body)
			want := r.URL.Query().Get("digest")
			if path == "manifests/build" {
				want = pin
			}
			if err != nil || fmt.Sprintf("sha256:%x", h.Sum(nil)) != want || n != r.ContentLength {
				t.Error("bad upload", n, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if want == digest && n == size {
				received.Store(true)
			}
			w.Header().Set("Docker-Content-Digest", want)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := Open(Server{Host: strings.TrimPrefix(server.URL, "https://"), Repository: "lab/image", Username: "test", CA: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}, func(context.Context) error {
		if deny.Load() {
			return ErrRegistry
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	password := []byte("synthetic")
	img, err := client.Pull(t.Context(), password, pin, "linux/amd64")
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	if len(img.Layers) != 0 {
		t.Fatal("retained an entire layer")
	}
	p := img.Pin("linux/amd64")
	if err = client.Push(t.Context(), password, "build", img, p); err != nil || !received.Load() {
		t.Fatal("missing large upload", err)
	}
	deny.Store(true)
	if err = client.Push(t.Context(), password, "build", img, p); err == nil {
		t.Fatal("ignored revocation")
	}
}
