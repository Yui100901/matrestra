package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIncidentEngineRunningPortsOnly(t *testing.T) {
	id := strings.Repeat("b", 64)
	allow := true
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
			w.WriteHeader(400)
			return
		}
		switch r.URL.RequestURI() {
		case "/v1.48/info":
			fmt.Fprint(w, `{"ID":"demo","OSType":"linux","Architecture":"amd64"}`)
		case "/v1.48/containers/json":
			calls++
			fmt.Fprintf(w, `[{"Id":%q,"Names":["/api"],"State":"running","Command":"password=secret-fixture","Ports":[
				{"PrivatePort":80,"Type":"tcp","PublicPort":8080,"IP":"0.0.0.0"},
				{"PrivatePort":53,"Type":"udp"},
				{"PrivatePort":7001,"Type":"sctp","PublicPort":7002,"IP":"::"},
				{"PrivatePort":80,"Type":"tcp","PublicPort":0,"IP":"bad"},
				{"PrivatePort":0,"Type":"udp"},{"PrivatePort":1,"Type":"tcp","PublicPort":65536}]},
				{"Id":"short","State":"running"},{"Id":%q,"State":"exited"}]`, id, strings.Repeat("c", 64))
		default:
			t.Error("unexpected engine request")
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	client, err := Open(t.Context(), "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}, Identity{"demo", "linux/amd64"}, func(context.Context) error {
		if !allow {
			return ErrEndpoint
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	out, err := client.IncidentCatalog(t.Context())
	if err != nil || out.Status != "partial" || len(out.Items) != 1 || out.Items[0].ID != id || out.Items[0].Name != "api" || len(out.Items[0].Ports) != 3 {
		t.Fatal(out, err)
	}
	ports := out.Items[0].Ports
	if ports[0].Public != 8080 || ports[1].Public != 0 || ports[1].Protocol != "udp" || ports[2].Address != "::" {
		t.Fatal(ports)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "secret-fixture") {
		t.Fatal("command content leaked")
	}
	allow = false
	if _, err = client.IncidentCatalog(t.Context()); err == nil || calls != 1 {
		t.Fatal("lost grant not checked", err, calls)
	}
}

func TestIncidentBoundedEngineProjection(t *testing.T) {
	var rows []incidentContainer
	for i := 0; i < 65; i++ {
		rows = append(rows, incidentContainer{ID: fmt.Sprintf("%064x", i), Names: []string{"/password-never-show"}, State: "running"})
	}
	b := strings.Repeat(`{"PrivatePort":80,"Type":"tcp"},`, 257)
	if err := json.Unmarshal([]byte("["+strings.TrimSuffix(b, ",")+"]"), &rows[0].Ports); err != nil {
		t.Fatal(err)
	}
	out := incidentCatalog(rows)
	if !out.Limited || len(out.Items) != 64 || len(out.Items[0].Ports) != 256 || strings.Contains(out.Items[0].Name, "never-show") {
		t.Fatal(out.Status, len(out.Items))
	}
	if len(incidentCatalog([]incidentContainer{rows[0], rows[0]}).Items) != 0 {
		t.Fatal("ambiguous identity was accepted")
	}
}
