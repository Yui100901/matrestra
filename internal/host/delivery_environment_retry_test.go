//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
)

func TestDeliveryEnvironmentRetry(t *testing.T) {
	for _, drift := range []bool{false, true} {
		name := "pinned"
		if drift {
			name = "target environment changed"
		}
		t.Run(name, func(t *testing.T) {
			var writes []string
			region := "west"
			h := retryLabForService(t, "test", "aborted", "app", func(r *retryLab, d *api.GraphDraft) {
				r.g.CheckEnvironmentSources = r.svc.CheckEnvironmentSources
				r.svc.Variables = func(context.Context, *sql.Tx, access.Subject, api.SettingScope) ([]api.Setting, error) {
					return []api.Setting{{Name: "REGION", Value: region}}, nil
				}
				if err := r.svc.EnableEnvironmentFiles(r.keyFor(t, ship.EnvironmentKeyPurpose)); err != nil {
					t.Fatal(err)
				}
				sha := commitSource(t, r.dir, "CHANNEL=canary\n")
				lock, err := r.svc.Lock(r.actor, api.RepoRef{ProjectID: r.set.ProjectID, Revision: r.set.Revision})
				if err != nil {
					t.Fatal(err)
				}
				source, err := r.svc.EnvironmentPreview(r.actor, api.GraphEnvironmentQuery{ProjectID: r.set.ProjectID, Sources: []api.GraphEnvironmentSource{
					{Kind: "file", LockID: lock.ID, Alias: "app", Commit: sha, Path: "demo.txt"},
				}})
				if err != nil {
					t.Fatal(err)
				}
				d.Nodes[0].Environment = source.Sources
				r.svc.Transfer = func(session remote.Session, v relay.Transfer) (relay.Receipt, error) {
					if v.Action == "stage" {
						if !maps.Equal(v.Variables, map[string]string{"CHANNEL": "canary", "REGION": "west"}) {
							t.Error("lost or changed pinned environment")
						}
						writes = append(writes, r.target)
					} else if len(v.Variables) > 0 {
						t.Error("transferred environment outside stage")
					}
					return r.remote(session, v)
				}
			})
			if !slices.Equal(writes, []string{"remote", "second"}) {
				t.Fatal("initial targets", writes)
			}
			apply := h.review(t)
			h.fault = ""
			if drift {
				region = "east"
			}
			next, err := h.g.RetryDeploy(h.actor, apply)
			if drift {
				if err == nil || len(writes) != 2 {
					t.Fatal("changed target settings were reused")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			done := h.progress(t, next.ID)
			if done.Run.Status != "success" || !slices.Equal(writes, []string{"remote", "second", "second"}) {
				t.Fatal("wrong retry", done.Run.Status, writes)
			}
		})
	}
}
