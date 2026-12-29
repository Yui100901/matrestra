//go:build complete

package host

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// Each process gets only the fixture configuration over a private pipe. EOF
// cancels Serve's context through the same graceful shutdown path as the CLI.
type restartInput struct {
	Config                                       config.Config
	Broker, Device, Enroll, NodePass, ServerPass string
}

func runRestartChild(t *testing.T) {
	var in restartInput
	dec := json.NewDecoder(os.Stdin)
	if dec.Decode(&in) != nil {
		t.Fatal("child configuration")
	}
	if in.Broker == "" {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
		if err := Serve(ctx, in.Config, io.Discard); err != nil {
			t.Fatal("host stopped unexpectedly")
		}
		return
	}
	b := brokerLab{address: in.Broker, cfg: in.Config, acl: &testACL{
		device: in.Device, enroll: in.Enroll, serverPass: in.ServerPass, nodePass: in.NodePass, ready: make(chan struct{}, 1),
	}}
	b.listen(t, api.DeviceResult{})
	fmt.Println("listening")
	var wait bool
	for dec.Decode(&wait) == nil {
		b.wait(t)
		fmt.Println("subscribed")
	}
}

type restartChild struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Scanner
}

func startRestartChild(t *testing.T, input restartInput) *restartChild {
	t.Helper()
	name, err := os.Executable()
	if err != nil {
		t.Fatal("test executable")
	}
	cmd := exec.Command(name, "-test.run=^TestCapacityProcessRecovery$", "-test.timeout=120s")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"MATRESTRA_RECOVERY_CHILD=1", "GOMAXPROCS=2", "TMP=" + cmd.Dir, "TEMP=" + cmd.Dir, "TMPDIR=" + cmd.Dir}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal("child input")
	}
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		t.Fatal("child start")
	}
	c := &restartChild{cmd, in, bufio.NewScanner(out)}
	t.Cleanup(func() { c.stop(t) })
	if json.NewEncoder(in).Encode(input) != nil {
		t.Fatal("child configuration")
	}
	if input.Broker != "" {
		c.expect(t, "listening")
	}
	return c
}

func (c *restartChild) expect(t *testing.T, want string) {
	t.Helper()
	if !c.out.Scan() || c.out.Text() != want {
		t.Fatalf("broker did not confirm %s", want)
	}
}

func (c *restartChild) subscriptions(t *testing.T) {
	t.Helper()
	if json.NewEncoder(c.in).Encode(true) != nil {
		t.Fatal("broker control")
	}
	c.expect(t, "subscribed")
}

func (c *restartChild) stop(t *testing.T) {
	t.Helper()
	if c.cmd.ProcessState == nil {
		_ = c.in.Close()
		if c.cmd.Wait() != nil {
			t.Fatal("child did not exit gracefully")
		}
	}
}

func capacityRestartFixture(t *testing.T) (*sampleNetwork, restartInput, string) {
	h := newSampleLab(t)
	issue := h.issueChange(1)
	issue.Terms.DurationSeconds = sampleInitialSeconds
	key := h.writeLicense(t, issue).Keys[0]
	session, err := h.s.Login(t.Context(), api.Login{Space: "east", Handle: "issuer", Password: operatorProof().Password})
	if err != nil {
		t.Fatal("synthetic operator")
	}
	cfg, roots := tlsFixture(t)
	cfg.WebDir = ""
	var path string
	if h.db.Read().QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path) != nil {
		t.Fatal("fixture database")
	}
	cfg.Data = filepath.Dir(path)
	cfg.KeyFile = filepath.Join(filepath.Dir(cfg.Data), "key")
	in := restartInput{NodePass: rand.Text(), ServerPass: rand.Text()}
	for _, address := range []*string{&cfg.Listen, &cfg.DeviceListen, &in.Broker} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal("loopback address")
		}
		defer ln.Close()
		*address = ln.Addr().String()
	}
	cfg.MQTTURL, cfg.MQTTUser, cfg.MQTTCA = "mqtts://"+in.Broker, "server", cfg.DeviceCert
	cfg.MQTTPasswordFile = filepath.Join(t.TempDir(), "broker-pass")
	if os.WriteFile(cfg.MQTTPasswordFile, []byte(in.ServerPass+"\n"), 0600) != nil {
		t.Fatal("broker credential")
	}
	in.Config = cfg
	n := &sampleNetwork{lab: h, origin: "https://" + cfg.DeviceListen, roots: roots,
		broker: brokerLab{cfg: cfg, roots: roots, acl: &testACL{nodePass: in.NodePass}},
		acl:    sampleACL{accounts: map[string]sampleAccount{"node": {password: in.NodePass}}}}
	for _, name := range sampleProtocols {
		c := &sampleClient{key: key, username: "node"}
		c.wireClient = h.inviteClient(t, func(ctx context.Context, data []byte) (device.Response, error) {
			return c.send(ctx, data)
		}, name)
		n.clients = append(n.clients, c)
	}
	admission := n.clients[2].device.invite
	in.Device = "device." + admission.Device.ID
	in.Enroll, err = device.KeyID(admission.Code)
	if err != nil || h.db.Close() != nil {
		t.Fatal("fixture handover")
	}
	return n, in, session
}

func (n *sampleNetwork) checkOnlineSeats(t *testing.T, d api.LicenseDetail) {
	t.Helper()
	if d.Occupied != 2 || len(d.Bindings) != 3 {
		t.Fatalf("shared license: %d occupied for %d bindings", d.Occupied, len(d.Bindings))
	}
	for i, c := range n.clients {
		found := false
		for _, b := range d.Bindings {
			if b.ID == c.binding.BindingID {
				found = b.InstallationID == c.ref.InstallationID && b.Generation == c.binding.BindingGeneration &&
					b.SeatSince == c.lease.StartedAt && b.LastHeartbeat == c.lease.RefreshedAt && b.SeatUntil == c.lease.ExpiresAt
			}
		}
		if !found {
			t.Fatalf("%s binding or seat differs from SDK receipt", sampleProtocols[i])
		}
	}
}

// A detached stream has no online seat in Detail. Check the original SDK
// receipts against SQLite before Connect can replace either generation.
// Never hold a connection across the host shutdown.
func (n *sampleNetwork) checkStoredLeases(t *testing.T, dir string) {
	t.Helper()
	path := filepath.ToSlash(filepath.Join(dir, store.DatabaseFile))
	if filepath.VolumeName(dir) != "" {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(750)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal("read-only ledger")
	}
	defer db.Close()
	for _, i := range []int{1, 2} {
		c := n.clients[i]
		var matches bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS(SELECT 1 FROM license_leases
 WHERE license_id=? AND binding_id=? AND binding_generation=? AND installation_id=? AND device_id=?
 AND started_at=? AND refreshed_at=? AND expires_at=? AND expires_at>?)`,
			c.key.ID, c.binding.BindingID, c.binding.BindingGeneration, c.ref.InstallationID, c.Identity().ID,
			c.lease.StartedAt, c.lease.RefreshedAt, c.lease.ExpiresAt, time.Now().UnixMilli()).Scan(&matches)
		if err != nil || !matches {
			t.Fatalf("%s unexpired lease missing or changed", sampleProtocols[i])
		}
	}
}

// HTTPS must be refused before either holder proves a fresh generation.
func (n *sampleNetwork) checkQuota(t *testing.T) {
	t.Helper()
	feature := device.Feature{Key: "edit", Capability: 2}
	waiting := n.clients[0]
	if _, err := waiting.Heartbeat(t.Context(), waiting.binding); !errors.Is(err, terminal.Rejection{Code: device.SeatQuota}) {
		t.Fatal("missing quota rejection")
	}
	if err := waiting.Authorize(t.Context(), waiting.binding, feature); !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) {
		t.Fatal("unseated entitlement")
	}
}

func (n *sampleNetwork) checkHolders(t *testing.T, expiry int64) {
	t.Helper()
	feature := device.Feature{Key: "edit", Capability: 2}
	for _, i := range []int{1, 2} {
		c := n.clients[i]
		b := n.pulse(t.Context(), i, time.Now())
		if !b.OK || b.LicenseMS != expiry || c.Authorize(t.Context(), c.binding, feature) != nil {
			t.Fatalf("%s missing lease or entitlement", sampleProtocols[i])
		}
	}
}

func TestCapacityProcessRecovery(t *testing.T) {
	if os.Getenv("MATRESTRA_RECOVERY_CHILD") == "1" {
		runRestartChild(t)
		return
	}
	t.Logf("build %s, %s", sampleBuild(t), sampleBroker(t))
	n, input, session := capacityRestartFixture(t)
	broker := startRestartChild(t, input)
	service := restartInput{Config: input.Config}
	host := startRestartChild(t, service)
	broker.subscriptions(t)
	t.Cleanup(n.closeClients)
	for i := range n.clients {
		n.dial(t, i)
	}
	_, rows := n.register(t)
	for _, row := range rows {
		if !row.OK {
			t.Fatalf("%s enrollment", row.Protocol)
		}
	}
	web := &clientWeb{url: "http://" + input.Config.Listen, http: &http.Client{
		Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	post := func(route string, body any) reply {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal("management request")
		}
		r := web.request(t, "POST", api.Path(route), string(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", web.url)
		r.AddCookie(&http.Cookie{Name: iamhttp.CookieName, Value: session})
		return web.send(t, r)
	}
	ref := api.LicenseRef{ID: n.clients[0].key.ID, ProductID: n.lab.productA.ID}
	detail := func() api.LicenseDetail {
		t.Helper()
		var d api.LicenseDetail
		post("licenseDetail", ref).expect(t, http.StatusOK, &d)
		return d
	}
	initial := detail()
	if initial.Occupied != 0 || len(initial.Bindings) != 3 {
		t.Fatal("unexpected seats at activation")
	}
	n.checkHolders(t, initial.License.ExpiresAt)
	n.checkQuota(t)
	before := detail()
	n.checkOnlineSeats(t, before)
	change := changeLicense(before.License, "renew", sampleRenewSeconds)
	var ticket api.Ticket
	post("licensePreview", change).expect(t, http.StatusOK, &api.LicenseImpact{})
	post("licenseReview", api.LicenseReview{Change: change}).expect(t, http.StatusOK, &ticket)
	cmd := api.ApplyLicense{Change: change, Token: ticket.Token}
	expiry := before.License.ExpiresAt + sampleRenewSeconds*1000
	apply := func(replay bool) {
		t.Helper()
		var result api.LicenseResult
		post("licenseApply", cmd).expect(t, http.StatusOK, &result)
		if replay {
			altered := cmd
			altered.Change.Seconds++
			post("licenseApply", altered).expect(t, http.StatusConflict, nil)
		}
		d := detail()
		if result.Repeated != replay || len(result.Keys) != 0 || !slices.Equal(result.IDs, []string{ref.ID}) || result.Revision != before.License.Revision+1 ||
			d.License.ExpiresAt != expiry || d.License.Revision != result.Revision {
			t.Fatal("renewal applied incorrectly")
		}
	}
	apply(false)
	// Detail only counts live sessions. A limits preview uses all unexpired
	// persisted leases, even when the WSS or MQTT session is detached.
	preview := func() []string {
		t.Helper()
		change := changeLicense(detail().License, "limits", 0)
		change.Limits = &api.LicenseLimits{BindingLimit: 3, SeatLimit: 1}
		var impact api.LicenseImpact
		post("licensePreview", change).expect(t, http.StatusOK, &impact)
		if len(impact.Occupied) != 2 || !slices.Contains(impact.Occupied, n.clients[1].ref.InstallationID) ||
			!slices.Contains(impact.Occupied, n.clients[2].ref.InstallationID) || !slices.Equal(impact.Displaced, impact.Occupied[1:]) {
			t.Fatal("wrong holders in limits preview")
		}
		return impact.Occupied
	}
	reconnect := func(i int) {
		t.Helper()
		n.dial(t, i)
		if n.clients[i].Connect(t.Context()) != nil {
			t.Fatalf("%s reconnect", sampleProtocols[i])
		}
	}
	for _, target := range []string{"host", "broker"} {
		holders := preview()
		wssStart := n.clients[1].lease.StartedAt
		start := time.Now()
		affected := 3
		if target == "host" {
			host.stop(t)
			host = startRestartChild(t, service)
		} else {
			affected = 1
			broker.stop(t)
			if !slices.Equal(holders, preview()) {
				t.Fatal("lost holders while broker stopped")
			}
			broker = startRestartChild(t, input)
		}
		broker.subscriptions(t)
		n.checkStoredLeases(t, input.Config.Data)
		if !slices.Equal(holders, preview()) {
			t.Fatal("lost holders after restart")
		}
		apply(true)
		if target == "host" {
			reconnect(0)
		}
		n.checkQuota(t)
		if target == "host" {
			reconnect(1)
		}
		reconnect(2)
		n.checkHolders(t, expiry)
		elapsed := time.Since(start)
		n.checkOnlineSeats(t, detail())
		if target == "broker" && wssStart != n.clients[1].lease.StartedAt {
			t.Fatal("unaffected WSS lease restarted")
		}
		t.Logf("%s restart: %d affected, recovery %v, 2 unchanged leases before reconnect, 2 seats after, 1 quota rejection, 1 renewal replay, 1 changed request rejected", target, affected, elapsed)
		if elapsed > time.Minute {
			t.Fatal("recovery exceeded 60 seconds")
		}
	}
	n.closeClients()
	host.stop(t)
	broker.stop(t)
	db, err := Open(t.Context(), input.Config)
	if err != nil {
		t.Fatal("reopen ledger")
	}
	defer db.Close()
	n.lab.db = db
	if ledger := n.reconcile(t); !ledger.matches(3, 2, 1) {
		t.Fatalf("final ledger mismatch: %+v", ledger)
	}
	t.Log("final ledger: 3 activations, 3 bindings, 2 matching seats, 1 renewal, 60 seconds added")
}
