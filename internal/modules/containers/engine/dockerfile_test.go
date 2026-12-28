package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestDockerfilePinnedTransport(t *testing.T) {
	id := domain.Sum([]byte("image"))
	var calls atomic.Int32
	var revoked, wrongImage atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.48/info":
			fmt.Fprint(w, `{"ID":"expected","OSType":"linux","Architecture":"amd64"}`)
		case "/v1.48/build":
			call := calls.Add(1)
			q := r.URL.Query()
			if call == 2 {
				if q.Get("buildargs") != `{"APP_CHANNEL":"release + 2"}` {
					t.Error("expected explicit build argument")
				}
				q.Del("buildargs")
			}
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-tar" || q.Get("dockerfile") != "assembly/Custom file" ||
				q.Get("platform") != "linux/amd64" || q.Get("networkmode") != "none" || q.Get("version") != "1" || len(q) != 6 {
				t.Error("unexpected Docker API request")
			}
			if n, err := io.Copy(io.Discard, r.Body); err != nil || n == 0 {
				t.Error("missing context")
			}
			fmt.Fprintln(w, `{"stream":"Step 1/2 : RUN echo private-value"}`)
			fmt.Fprintln(w, `{"stream":"sensitive-log=private-value"}`)
			fmt.Fprintf(w, `{"aux":{"ID":%q}}`+"\n", id)
		case "/v1.48/images/" + id + "/json":
			image := id
			if wrongImage.Load() {
				image = domain.Sum(nil)
			}
			fmt.Fprintf(w, `{"Id":%q,"Os":"linux","Architecture":"amd64"}`, image)
		default:
			t.Error("unexpected engine endpoint")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := Open(t.Context(), "/run/test.sock", func(ctx context.Context, network, path string) (net.Conn, error) {
		if network != "unix" || path != "/run/test.sock" {
			return nil, ErrEndpoint
		}
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}, Identity{"expected", "linux/amd64"}, func(context.Context) error {
		if revoked.Load() {
			return ErrEndpoint
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	walk := func(_ context.Context, visit func(string, int64, bool, bool, io.Reader) error) error {
		src := "FROM scratch\n"
		return visit("assembly/Custom file", int64(len(src)), false, false, strings.NewReader(src))
	}
	input, err := domain.PrepareBuild(t.Context(), walk, ".", "assembly/Custom file")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	var log []string
	build := func() (string, error) {
		return c.BuildDockerfile(t.Context(), input, "linux/amd64", func(line string) error {
			log = append(log, line)
			return nil
		})
	}
	if got, err := build(); err != nil || got != id || len(log) != 1 || log[0] != "步骤 1/2 · RUN" {
		t.Fatal("build or log mismatch", got, err, log)
	}
	input.Arguments = map[string]string{"DOCKER_HOST": "invalid"}
	if _, err := build(); err == nil || calls.Load() != 1 {
		t.Fatal("forwarded a reserved build arg")
	}
	input.Arguments = map[string]string{"APP_CHANNEL": "release + 2"}
	wrongImage.Store(true)
	if got, err := build(); got != "" || err == nil {
		t.Fatal("accepted wrong inspected ID")
	}
	revoked.Store(true)
	if _, err := build(); err == nil || calls.Load() != 2 {
		t.Fatal("request despite revocation")
	}
}

func TestDockerfileResultAndRedaction(t *testing.T) {
	ok := fmt.Sprintf(`{"aux":{"ID":%q}}`+"\n", domain.Sum(nil))
	emit := func(v string) error {
		if strings.Contains(v, "private") {
			t.Fatal("raw output")
		}
		return nil
	}
	failed := `{"errorDetail":{"message":"private: no space left on device"}}`
	if _, err := dockerfileEvents(strings.NewReader(failed), emit); !errors.Is(err, ErrBuildFailed) {
		t.Fatal(err)
	}
	for _, s := range []string{"", ok + ok, ok + failed, ok + "broken", `{"aux":{"ID":"not-a-digest"}}`, `{"stream":"private"}`} {
		if _, err := dockerfileEvents(strings.NewReader(s), emit); !errors.Is(err, ErrReply) {
			t.Error("unconfirmed receipt", err)
		}
	}
}
