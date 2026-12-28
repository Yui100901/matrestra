package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

func TestProjectRestoredRelease(t *testing.T) {
	target := api.DeployTarget{DeployConfig: api.DeployConfig{ID: "service-a", Service: "app", Revision: 3, ProjectID: "project",
		Machine: api.ProjectUse{ProjectID: "project", Target: "server", Reference: "binding"}}, Path: "/srv/app", Fingerprint: "verified"}
	publish := func(id, version, digest string, start int64, before api.DeployBaseline) deployment {
		var v deployment
		v.Actor.Space = "space"
		v.Target = target
		v.Artifact = api.Artifact{ID: version, Product: api.BuildProduct{Kind: "file"}, ProjectID: target.ProjectID, Digest: digest, Platform: "linux/amd64"}
		v.Input = api.DeployInput{ProjectID: target.ProjectID, TargetID: target.ID, Revision: target.Revision, ArtifactID: version}
		v.ID, v.Phase, v.Status, v.Healthy = id, "confirmed", "success", true
		v.CreatedAt, v.FinishedAt = start, start+1
		v.Before, v.After = before, domain.Expected(id, v.Artifact)
		return v
	}
	a := publish("first", "A", "one", 1, api.DeployBaseline{})
	b := publish("second", "B", "two", 3, a.After)
	c := publish("third", "A", "one", 5, b.After)
	if !restoredRelease(a, b, c) {
		t.Fatal("exact previous slot not recognized")
	}
	for name, modify := range map[string]func(*deployment, *deployment, *deployment){
		"same artifact repeated":           func(a, b, c *deployment) { *b = publish("second", "A", "one", 3, a.After); c.Before = b.After },
		"identical bytes repeated":         func(a, b, c *deployment) { *b = publish("second", "B", "one", 3, a.After); c.Before = b.After },
		"another artifact with same bytes": func(a, b, c *deployment) { *c = publish("third", "C", "one", 5, b.After) },
		"wrong previous slot":              func(a, b, c *deployment) { c.Before.Slot = "other" },
		"unconfirmed switch":               func(a, b, c *deployment) { c.Status = "review" },
		"unhealthy":                        func(a, b, c *deployment) { a.Healthy = false },
		"revised target":                   func(a, b, c *deployment) { b.Target.Revision++ },
		"moved service":                    func(a, b, c *deployment) { a.Target.Path = "/srv/other" },
		"rebound machine":                  func(a, b, c *deployment) { a.Target.Machine.Reference = "other" },
		"different project":                func(a, b, c *deployment) { b.Input.ProjectID = "other" },
		"missing time":                     func(a, b, c *deployment) { a.FinishedAt = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			x, y, z := a, b, c
			modify(&x, &y, &z)
			if restoredRelease(x, y, z) {
				t.Fatal("false rollback")
			}
		})
	}
}
