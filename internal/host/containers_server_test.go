package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"io"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

func TestContainerServerWithoutProject(t *testing.T) {
	h := newContainerLab(t, "test")
	s := h.service
	s.Policies = nil
	s.Freeze = h.svc.Freeze
	id := rand.Text()
	calls := 0
	s.Discover = func(ctx context.Context, _ access.Subject, m remote.Target, guard control.Guard, do func(*ssh.Client) error) error {
		calls++
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		return do(&ssh.Client{Conn: dockerProbeConn{engine: "engine-" + m.Binding.NodeID}})
	}
	cfg := api.ServerDockerConfig{ServerID: id, Enabled: true, Socket: "/var/run/docker.sock", RuntimeUser: "1000:1000", Control: true}
	if _, err := s.ServerDockerReview(h.actor, cfg); err == nil || calls != 0 {
		t.Fatal("probe without bind grant")
	}
	h.bind(t, h.user, h.create(t, "bind Docker", "containers.read", "containers.bind"), domain.Whole)
	restart, _ := enableRestartFixture(t, h)
	bad := cfg
	bad.Socket = "/run/other.sock"
	if _, err := s.ServerDockerReview(h.actor, bad); err == nil || calls != 0 {
		t.Fatal("unexpected socket")
	}
	ticket, err := s.ServerDockerReview(h.actor, cfg)
	if err != nil || ticket.Token == "" || ticket.User != "ci" || calls != 1 {
		t.Fatal("review", err, calls)
	}
	edited := ticket
	edited.Config.RuntimeUser = "root"
	if _, err = s.ServerDockerApply(h.actor, edited); err == nil {
		t.Fatal("accepted changed runtime user")
	}
	if _, err = s.ServerDockerApply(h.actor, ticket); err != nil {
		t.Fatal("apply", err)
	}
	state, err := s.ServerDocker(h.actor, api.NodeRef{ID: id})
	if err != nil || !state.Ready || state.CanImage || !state.CanControl || state.CanArchive || state.Target.ProjectID != "" || state.Config.Revision != 1 {
		t.Fatal("state", err, state)
	}
	if _, err = s.Inventory(h.actor, state.Target); err != nil {
		t.Fatal("inventory", err)
	}
	forged := state.Target
	forged.ProjectID = h.source.ProjectID
	if _, err = s.Inventory(h.actor, forged); err == nil {
		t.Fatal("forged project alias")
	}
	in := api.ContainerPreview{Target: state.Target, ContainerID: strings.Repeat("c", 64), Kind: "restart", Reason: "restart app"}
	op, err := s.Preview(h.actor, in)
	if err != nil {
		t.Fatal("preview", err)
	}
	h.apply(t, op, h.actor, "execute")
	h.worker.Cycle(t.Context())
	records, err := s.ServerDockerRecords(h.actor, api.ServerDockerQuery{ServerID: id})
	if err != nil || len(records.Items) != 1 || records.Items[0].State != "success" || restart.writes != 1 {
		t.Fatal("records", err, records)
	}
	other, err := s.ServerDockerRecords(h.actor, api.ServerDockerQuery{ServerID: rand.Text()})
	if err != nil || len(other.Items) != 0 {
		t.Fatal("record leaked", err)
	}
	if err = h.db.Write(h.actor, func(ctx context.Context, tx *sql.Tx) error {
		ref, err := control.ServerLogTarget(ctx, tx, h.space, state.Target.TargetID)
		if err != nil {
			return err
		}
		if ref.Machine.Target != id || len(control.LogChecks(ref)) != 3 {
			return access.ErrDenied
		}
		return nil
	}); err != nil {
		t.Fatal("log target", err)
	}
	save := func(cfg api.ServerDockerConfig) {
		t.Helper()
		v, err := s.ServerDockerReview(h.actor, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.ServerDockerApply(h.actor, v); err != nil {
			t.Fatal(err)
		}
	}
	cfg = state.Config
	cfg.ProjectID = h.source.ProjectID
	cfg.Images = true
	save(cfg)
	if _, err = s.Inventory(h.actor, state.Target); err == nil {
		t.Fatal("stale server revision accepted")
	}
	page, err := s.List(h.actor, api.ContainerQuery{ProjectID: cfg.ProjectID})
	if err != nil || len(page.Targets) != 1 || page.Targets[0].TargetID != state.Target.TargetID || page.Targets[0].DisabledImages || !page.Targets[0].DisabledTransfer {
		t.Fatal("project engines", err, page.Targets)
	}
	if _, err = s.Inventory(h.actor, page.Targets[0].ContainerTarget); err != nil {
		t.Fatal("project inventory", err)
	}
	server, err := s.ServerDocker(h.actor, api.NodeRef{ID: id})
	if err != nil || server.CanArchive || !server.CanImage {
		t.Fatal("archive capability", err)
	}
	pin := fixtureImage().Pin(server.Platform)
	plan, err := s.Preview(h.actor, api.ContainerPreview{Target: server.Target, Kind: "export", Image: pin.ID, Reason: "archive"})
	if err != nil {
		t.Fatal("standalone export", err)
	}
	h.apply(t, plan, h.actor, "execute")
	h.worker.Cycle(t.Context())
	records, err = s.ServerDockerRecords(h.actor, api.ServerDockerQuery{ServerID: id, ID: plan.ID})
	if err != nil || len(records.Items) != 1 || records.Items[0].State != "success" {
		t.Fatal("standalone export record", err, records)
	}
	out := records.Items[0]
	var data bytes.Buffer
	write := func(int64) io.Writer { return &data }
	if err = s.DownloadArchive(h.actor, out.ContainerRef, write); err == nil || data.Len() != 0 {
		t.Fatal("archive without grant")
	}
	h.bind(t, h.user, h.create(t, "download Docker", "containers.read", "containers.image", "containers.archive"), domain.Whole)
	if err = s.DownloadArchive(h.actor, out.ContainerRef, write); err != nil || int64(data.Len()) != out.Bytes {
		t.Fatal("download", err)
	}
	uploaded, err := s.UploadArchive(h.actor, server.Target, &data)
	if err != nil {
		t.Fatal("upload", err)
	}
	if _, err = s.Preview(h.actor, api.ContainerPreview{Target: server.Target, Kind: "import", PackageID: uploaded.ID, Reason: "load"}); err != nil {
		t.Fatal("import", err)
	}
	if _, err = s.Preview(h.actor, api.ContainerPreview{Target: page.Targets[0].ContainerTarget, Kind: "import", PackageID: uploaded.ID, Reason: "load"}); err == nil {
		t.Fatal("package crossed project boundary")
	}
	request := api.ContainerPreview{Target: server.Target, Kind: "archive", PackageID: uploaded.ID, Name: "images", Reason: "save tar"}
	if _, err = s.Preview(h.actor, request); err == nil {
		t.Fatal("exported without file policy")
	}
	root := "/srv/archives"
	s.ArchiveDestination = func(_ context.Context, _ *sql.Tx, _ access.Subject, node, path string) (string, int64, error) {
		if node != id || !strings.HasPrefix(path, "images/image-") || !strings.HasSuffix(path, ".tar") {
			return "", 0, access.ErrDenied
		}
		return root, 1, nil
	}
	var writes int
	s.ArchiveSend = func(_ *ssh.Client, guard func() error, dir, path, digest string, size int64, body io.Reader) error {
		if err := guard(); err != nil {
			return err
		}
		content, err := io.ReadAll(body)
		if err != nil || int64(len(content)) != size || size != uploaded.Bytes || digest != uploaded.Digest || dir != root {
			return access.ErrConflict
		}
		writes++
		return nil
	}
	for _, changed := range []bool{true, false} {
		archive, err := s.Preview(h.actor, request)
		if err != nil || archive.Name != "images/image-"+archive.ID+".tar" {
			t.Fatal("archive preview", err)
		}
		h.apply(t, archive, h.actor, "execute")
		if changed {
			root = "/srv/new"
		}
		h.worker.Cycle(t.Context())
		records, err = s.ServerDockerRecords(h.actor, api.ServerDockerQuery{ServerID: id, ID: archive.ID})
		if err != nil || len(records.Items) != 1 {
			t.Fatal("archive record", err)
		}
		done := records.Items[0]
		if changed && (writes != 0 || done.State != "failed") || !changed && (writes != 1 || done.State != "success") {
			t.Fatal("archive dispatch", writes, done.State, done.Outcome)
		}
	}
	cfg.Revision++
	cfg.Enabled = false
	save(cfg)
	if _, err = s.Inventory(h.actor, page.Targets[0].ContainerTarget); err == nil {
		t.Fatal("disabled engine accepted")
	}
}
