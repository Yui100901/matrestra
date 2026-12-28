package engine

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestMountEngineOnlyVerifiedLocalStore(t *testing.T) {
	root := "/mnt/store"
	layer := root + "/overlay2/" + strings.Repeat("1", 64) + "/diff"
	other := root + "/overlay2/" + strings.Repeat("2", 64) + "/diff"
	bad := []string{"/elsewhere/" + strings.Repeat("1", 64) + "/diff", layer + "/../diff", root + "/overlay2/l/short", root + "/other/" + strings.Repeat("1", 64) + "/diff"}
	for _, name := range bad {
		if len(imageLayers(root, layer, name)) > 0 {
			t.Fatal("unverified layer", name)
		}
	}
	image := domain.Sum([]byte("test"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("write request")
			w.WriteHeader(400)
			return
		}
		switch r.URL.RequestURI() {
		case "/v1.48/info":
			fmt.Fprintf(w, `{"ID":"engine","OSType":"linux","Architecture":"amd64","DockerRootDir":%q,"Driver":"overlay2"}`, root)
		case "/v1.48/containers/json?all=1":
			fmt.Fprintf(w, `[{"ImageID":%q,"Mounts":[{"Name":"data","Type":"volume"}]}]`, image)
		case "/v1.48/images/json?all=1":
			fmt.Fprintf(w, `[{"Id":%q,"Size":100},{"Id":%q,"Size":100}]`, image, image)
		case "/v1.48/images/" + image + "/json":
			fmt.Fprintf(w, `{"Id":%q,"GraphDriver":{"Name":"overlay2","Data":{"UpperDir":%q,"LowerDir":%q}}}`, image, layer, other+":"+other)
		case "/v1.48/volumes":
			fmt.Fprint(w, `{"Volumes":[
			{"Name":"data","Driver":"local","Scope":"local","CreatedAt":"t","Mountpoint":"/mnt/store/volumes/data/_data"},
			{"Name":"elsewhere","Driver":"local","Scope":"local","CreatedAt":"t","Mountpoint":"/etc"},
			{"Name":"nfs","Driver":"local","Scope":"local","CreatedAt":"t","Mountpoint":"/mnt/store/volumes/nfs/_data","Options":{"type":"nfs"}}
			]}`)
		default:
			t.Error(r.URL)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	c, err := Open(t.Context(), "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}, Identity{"engine", "linux/amd64"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	data, err := c.MountCatalog(t.Context())
	if err != nil || len(data.Images) != 1 || !data.Images[0].Referenced || len(data.Images[0].Layers) != 2 || len(data.Volumes) != 3 ||
		!data.Volumes[0].Referenced || data.Volumes[0].Path != "/mnt/store/volumes/data/_data" || data.Volumes[1].Path != "" || data.Volumes[2].Path != "" {
		t.Fatal(data, err)
	}
}
