package app

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"io"
	"path"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

//go:embed mount_scan.py
var mountScript string

var mountTool = remote.Script{Ready: "matrestra-mount-v1", Source: "command -v python3 >/dev/null || unavailable\necho matrestra-mount-v1\nexec timeout -k 2 18 python3 -I -c '" + strings.ReplaceAll(strings.ReplaceAll(mountScript, "\r\n", "\n"), "'", "'\\''") + "'"}

type mountRow struct {
	Paths []string `json:"paths"`
	Run   string   `json:"run,omitempty"`
}
type mountCatalog struct {
	mountEvidence
	Mount string     `json:"mount"`
	Rows  []mountRow `json:"rows"`
}
type mountReply struct {
	mountEvidence
	Used *int64 `json:"used"`
	Rows []struct {
		State string `json:"state"`
		Bytes *int64 `json:"bytes"`
	} `json:"rows"`
}

func mountRequest(p mountPlan, sources contract.MountSources, out *api.SSHMountAttribution) (mountCatalog, []int) {
	req := mountCatalog{mountEvidence: p.evidence, Mount: p.query.Mount}
	var rows []int
	// Leave space for the mount identity and JSON envelope. A partial
	// multi-layer image is never counted as a complete observation.
	remaining := 60 << 10
	for _, obj := range sources.Objects {
		item := obj.Item
		if len(obj.Paths) > 0 {
			row := mountRow{Paths: obj.Paths, Run: obj.WorkspaceRun}
			raw, _ := json.Marshal(row)
			valid := true
			for _, dir := range obj.Paths {
				if (!path.IsAbs(dir) && (row.Run == "" || !strings.HasPrefix(dir, "~/"))) || path.Clean(dir) != dir || dir == "/" || strings.ContainsAny(dir, "\x00\r\n") || len(dir) > 2048 {
					valid = false
					break
				}
			}
			if !valid {
				item.State = "unverified"
			} else if len(raw)+1 > remaining || len(req.Rows) >= 256 {
				sources.Limited = true
				item.State = "budget"
			} else {
				remaining -= len(raw) + 1
				rows = append(rows, len(out.Items))
				req.Rows = append(req.Rows, row)
				item.State = "unknown"
			}
		}
		out.Items = append(out.Items, item)
	}
	if sources.Limited {
		out.Notes = append(out.Notes, "limited")
	}
	return req, rows
}

func (s *Service) scanMount(ctx context.Context, p mountPlan, request mountCatalog) ([]byte, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	active, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	guard := func(ctx context.Context, tx *sql.Tx) error { return s.mountGuard(ctx, tx, p) }
	var output []byte
	err = s.Connect(active, p.actor, p.host, guard, func(c *ssh.Client) error {
		session := remote.Session{Client: c, Recheck: func() error { return s.Bus.DB.Write(active, guard) }}
		code, err := mountTool.RunCatalog(session, string(raw)+"\n", io.Discard, func(r io.Reader) error {
			var err error
			output, err = io.ReadAll(io.LimitReader(r, (64<<10)+1))
			if len(output) > 64<<10 {
				return access.ErrConflict
			}
			return err
		})
		if code != 0 || err != nil {
			return access.ErrConflict
		}
		return nil
	})
	return output, err
}

func mountResult(out api.SSHMountAttribution, request mountCatalog, indexes []int, raw []byte) (api.SSHMountAttribution, bool) {
	var reply mountReply
	if json.Unmarshal(raw, &reply) != nil || reply.mountEvidence != request.mountEvidence ||
		reply.Used == nil || *reply.Used < 0 || *reply.Used > request.Total || len(reply.Rows) != len(indexes) || len(indexes) != len(request.Rows) {
		return out, false
	}
	items := append([]api.SSHMountObject(nil), out.Items...)
	var total int64
	for i, row := range reply.Rows {
		switch row.State {
		case "measured":
			if row.Bytes == nil || *row.Bytes < 0 || *row.Bytes > *reply.Used-total {
				return out, false
			}
			total += *row.Bytes
		case "other", "missing", "unreadable", "changed", "budget":
			if row.Bytes != nil {
				return out, false
			}
		default:
			return out, false
		}
		items[indexes[i]].State, items[indexes[i]].Bytes = row.State, row.Bytes
	}
	out.Items = []api.SSHMountObject{}
	out.Status = "ready"
	if len(out.Notes) > 0 {
		out.Status = "partial"
	}
	for _, item := range items {
		if item.State == "other" {
			continue
		}
		if item.State != "measured" && item.State != "shared" {
			out.Status = "partial"
		}
		out.Items = append(out.Items, item)
	}
	remaining := *reply.Used - total
	out.UsedBytes, out.AttributedBytes, out.UnattributedBytes = reply.Used, &total, &remaining
	return out, true
}
