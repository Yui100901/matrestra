package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
)

func TestInstanceMetrics(t *testing.T) {
	b, root, admin := backupFixture(t)
	token := make([]byte, 32)
	rand.Read(token)
	header := "Bearer " + hex.EncodeToString(token)
	guest := t.Context()
	path := api.Path("instanceMetrics")
	mount := func(secret []byte) http.Handler {
		r := router(func() bool { return true })
		mountInstanceMetrics(r.With(iamhttp.Protect(b.accounts)), b.accounts, b.bus, secret)
		return r
	}
	r := mount(nil)
	get := func(ctx context.Context, addr, url string, want int, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, "GET", url, nil)
		req.RemoteAddr = addr
		for _, h := range headers {
			req.Header.Add("Authorization", h)
		}
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		if res.Code != want || !strings.Contains(res.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("unexpected status %d, want %d", res.Code, want)
		}
		for _, v := range []string{header[7:], "CANARY", testSecret, "default", "east", "root"} {
			if strings.Contains(res.Body.String(), v) {
				t.Fatal("data leaked")
			}
		}
		return res
	}
	const local = "127.0.0.1:4372"
	get(guest, local, "/metrics", 404, header)
	get(guest, local, path, 401)
	get(admin, local, path, 403)
	get(root, local, path+"?value=CANARY", 400)
	var data api.InstanceMetrics
	if json.Unmarshal(get(root, local, path, 200).Body.Bytes(), &data) != nil || data.ScrapeEnabled || data.Reads.Limit < 1 || data.Writes.Limit != 1 || data.At < 1 || data.Goroutines < 1 || data.HeapBytes < 1 {
		t.Fatal("missing installation metrics")
	}
	r = mount(token)
	clear(token)
	get(guest, local, path, 401, header)
	get(guest, local, "/metrics?token=CANARY", 400)
	get(root, local, "/metrics", 401)
	get(guest, local, "/metrics", 401, "Bearer CANARY")
	get(guest, local, "/metrics", 401, "Bearer "+strings.Repeat("00", 32))
	get(guest, local, "/metrics", 401, header, header)
	get(guest, "192.0.2.1:8877", "/metrics", 403, header)
	b.bus.Devices.Accepted.Add(17)
	b.bus.Devices.Unavailable.Add(2)
	if json.Unmarshal(get(root, local, path, 200).Body.Bytes(), &data) != nil || !data.ScrapeEnabled || data.Devices.Accepted != 17 || data.Devices.Unavailable != 2 {
		t.Fatal("live traffic")
	}
	// A scrape cannot take either a writer lock or read a business table.
	if err := b.bus.DB.Write(guest, func(ctx context.Context, tx *sql.Tx) error {
		before := b.bus.DB.Stats()
		res := get(guest, local, "/metrics", 200, header)
		if after := b.bus.DB.Stats(); after != before {
			t.Fatal("scrape changed database stats")
		}
		if !strings.HasPrefix(res.Header().Get("Content-Type"), "text/plain; version=0.0.4") {
			t.Fatal("media type")
		}
		for _, line := range []string{`matrestra_db_in_use{pool="write"} 1`, `matrestra_device_exchanges_total{result="accepted"} 17`, `matrestra_device_exchanges_total{result="unavailable"} 2`, "# TYPE matrestra_db_wait_seconds_total counter"} {
			if !bytes.Contains(res.Body.Bytes(), []byte(line+"\n")) {
				t.Fatalf("missing %s", line)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.accounts.Logout(root); err != nil {
		t.Fatal(err)
	}
	get(root, local, path, 401)
}
