//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type pilotJob struct {
	name, alias, script string
	lastCommit          string
	params              []api.GraphValue
	parent              api.GraphRef
	upstream            api.GraphRule
	hook                api.RepoTrigger
	migration           api.JobMigration
}

func pilotJobs() []*pilotJob {
	return []*pilotJob{
		{name: "site-check", alias: "site", script: "sh site/build.sh site >product.txt"},
		{name: "catalog-package", alias: "catalog", script: `FLAVOR="$MATRESTRA_PARAM_FLAVOR" VERBOSE="$MATRESTRA_PARAM_VERBOSE" sh catalog/build.sh catalog >product.txt`, params: []api.GraphValue{{Name: "FLAVOR", Value: "canary"}, {Name: "VERBOSE", Value: "true"}}},
	}
}

type jenkinsReceipt struct {
	Job, Commit, Digest, Result string
	Number                      int64
	Params                      map[string]string
}

func jenkinsResults(t *testing.T, file string) map[string]jenkinsReceipt {
	t.Helper()
	var m map[string]jenkinsReceipt
	if err := json.Unmarshal([]byte(p4File(t, file)), &m); err != nil || len(m) != 2 {
		t.Fatal("Jenkins receipts", err)
	}
	for _, job := range pilotJobs() {
		r := m[job.name]
		if r.Job != job.name || r.Number < 1 || r.Result != "SUCCESS" || len(r.Params) != len(job.params) {
			t.Fatal("wrong job result", job.name)
		}
		for _, v := range job.params {
			if r.Params[v.Name] != v.Value {
				t.Fatal("parameter drift", v.Name)
			}
		}
		t.Log("jenkins", job.name, r.Number, r.Commit, r.Digest)
	}
	return m
}

func pilotDriver(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", append([]string{"pilot/pilot.py"}, args...)...)
	cmd.Dir = os.Getenv("MATRESTRA_P4_FIXTURE")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(args[0], err, string(output))
	}
	t.Log(string(output))
}

func (p *pilotTeam) rules(actor context.Context) *ruleLab {
	return &ruleLab{roleLab: p.roleLab, svc: p.graph, operatorCtx: actor}
}

func (p *pilotTeam) prepareJob(t *testing.T, j *pilotJob) {
	t.Helper()
	profile := p.profile(t, api.BuildProfile{Name: j.alias, Products: []api.BuildProduct{{Name: "app", Kind: "file", Path: "product.txt"}}, Script: j.script})
	parent := graphSequence(buildNode(profile, "make", api.GraphInput{Name: "repository", From: "entry", Port: "repository"}))
	parent.Nodes[0].Sources = []string{"MANUAL", "WEBHOOK"}
	parent.Nodes[0].Parameters = []api.GraphPort{{Name: "repository", Kind: "repository", Required: true}}
	inventory := sampleJob(j.name, "BUILD_ONLY")
	facts := map[string]string{
		"source": "drill/" + j.name + " main", "tools": "Git 2.39.5 and POSIX sh",
		"workspace": "disposable " + j.alias, "products": "file product.txt",
		"identity": "Jenkins worker to ci on isolated build host",
		"locks":    "no concurrent runs and isolated service path",
		"triggers": "manual then signed Gitea push", "checks": "script assertions and content digest",
	}
	if j.alias == "catalog" {
		inventory.Recipe = "BUILD_DISTRIBUTE"
		facts["effects"] = "SSH to isolated test " + p.service
		inventory.Parameters = []api.JobParameter{{Name: "FLAVOR", Kind: "text"}, {Name: "VERBOSE", Kind: "boolean"}}
		for _, v := range inventory.Parameters {
			parent.Nodes[0].Parameters = append(parent.Nodes[0].Parameters, api.GraphPort{Name: v.Name, Kind: v.Kind, Required: true})
		}
	}
	for i, f := range inventory.Facts {
		if note, ok := facts[f.Area]; ok {
			inventory.Facts[i].Note = note
		}
	}
	j.migration = p.migrate(t, p.qa, api.MigrationChange{MigrationRef: api.MigrationRef{ProjectID: p.set.ProjectID}, Action: "save", Inventory: &inventory})
	parent.Nodes[2].Outputs = []api.GraphPort{{Name: "artifact", Kind: "artifact", Required: true}}
	parent.Nodes[2].Inputs = []api.GraphInput{{Name: "artifact", From: "make", Port: "artifact"}}
	j.parent = publishGraph(t, p.graph, p.dev, parent)
	if j.alias != "catalog" {
		return
	}
	v := p.test.ID + "@1"
	child := graphSequence(api.GraphNode{ID: "install", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{{Name: "target", Value: &v}, {Name: "artifact", From: "entry", Port: "chosen"}}})
	child.Nodes[0].Sources = []string{"UPSTREAM"}
	child.Nodes[0].Parameters = []api.GraphPort{{Name: "chosen", Kind: "artifact", Required: true}}
	next := publishGraph(t, p.graph, p.dev, child)
	j.upstream = p.rules(p.qa).enable(t, api.RuleSpec{Source: "UPSTREAM", Upstream: j.parent, GraphID: next.ID, Version: next.Version, Entry: "entry", Artifact: &api.ArtifactBinding{End: "end", Output: "artifact", Parameter: "chosen"}})
}

func (p *pilotTeam) collect(t *testing.T, j *pilotJob, runID, version string) (api.Artifact, string) {
	t.Helper()
	detail, err := p.graph.Progress(p.dev, api.RunRef{ID: runID})
	if err != nil || detail.Run.Status != "success" || detail.Run.GraphID != j.parent.ID {
		t.Fatal("build", err, detail.Run.Status, detail.Steps)
	}
	page, err := p.svc.Artifacts(p.qa, api.ArtifactQuery{ProjectID: p.set.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	var a api.Artifact
	for _, v := range page.Items {
		if v.RunID == runID {
			if a.ID != "" {
				t.Fatal("extra artifact")
			}
			a = v
		}
	}
	if a.ID == "" {
		t.Fatal("missing artifact", runID)
	}
	t.Log(j.name, "graph", a.GraphID, a.Version, "run", a.RunID, "build", a.BuildID, "artifact", a.ID, "sha256", a.Digest)
	if j.alias == "site" {
		return a, ""
	}
	deployments, err := p.svc.Deployments(p.qa, api.DeploymentQuery{ProjectID: p.set.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, d := range deployments.Items {
		if d.Artifact.ID != a.ID || d.Target.ID != p.test.ID {
			continue
		}
		if id != "" || d.Status != "success" || d.After.Digest != a.Digest || !d.Healthy {
			t.Fatal("unexpected deployment", d.Status, d.Reason)
		}
		child, err := p.graph.Progress(p.qa, api.RunRef{ID: d.RunID})
		if err != nil || child.Run.Parent != runID || child.Run.Status != "success" || child.Run.Source != "UPSTREAM" {
			t.Fatal("wrong child", err)
		}
		id = d.ID
		t.Log("upstream", child.Run.Parent, "child", d.RunID, "test", id)
	}
	if id == "" {
		t.Fatal("missing test delivery")
	}
	pilotDriver(t, "check", version)
	return a, id
}

func (p *pilotTeam) sampleRun(t *testing.T, j *pilotJob) api.StartGraph {
	t.Helper()
	lock, err := p.svc.Lock(p.dev, api.RepoRef{ProjectID: p.set.ProjectID, Revision: p.set.Revision})
	if err != nil {
		t.Fatal(err)
	}
	return api.StartGraph{GraphRef: j.parent, Entry: "entry", Key: rand.Text(), Inputs: append([]api.GraphValue{{Name: "repository", Value: lock.ID}}, j.params...)}
}

func (p *pilotTeam) compare(t *testing.T, j *pilotJob, r jenkinsReceipt) {
	t.Helper()
	start := p.sampleRun(t, j)
	run, err := p.graph.Start(p.dev, start)
	if err != nil {
		t.Fatal("manual", err)
	}
	for range 6 {
		p.worker.Cycle(t.Context())
	}
	a, id := p.collect(t, j, run.ID, "A")
	c := api.JobComparison{JenkinsBuild: r.Number, Commit: r.Commit, Digest: r.Digest, Alias: j.alias, TestsPassed: true, BusinessPassed: true, Report: "script assertions and expected file bytes match", Parameters: j.params, ArtifactID: a.ID, DeploymentID: id}
	j.migration = p.migrate(t, p.qa, api.MigrationChange{MigrationRef: j.migration.MigrationRef, Action: "compare", Comparison: &c})
	if j.migration.State != "ready" || j.migration.Witness == nil || j.migration.Witness.RunID != a.RunID || a.Digest != r.Digest {
		t.Fatal("mismatch", j.migration.Blockers)
	}
	if j.alias == "catalog" {
		j.upstream = p.rules(p.qa).change(t, api.RuleChange{Action: "disable", RuleRef: j.upstream.RuleRef})
		if _, err := p.svc.PreviewDeploy(p.dev, deployInput(p.test, a)); !errors.Is(err, access.ErrDenied) {
			t.Fatal("developer deploy", err)
		}
		for _, actor := range []context.Context{p.qa, p.dev, p.reviewer, p.admin} {
			if _, err := p.svc.PreviewRelease(actor, releaseInput(a.ID, "", p.one)); !errors.Is(err, access.ErrDenied) {
				t.Fatal("publication boundary", err)
			}
		}
	}
}

func (p *pilotTeam) checkpoint(t *testing.T, jobs []*pilotJob, action, evidence string) {
	t.Helper()
	for _, j := range jobs {
		version := j.migration.Comparison.Commit
		if action == "restore_old" {
			version = j.lastCommit
		}
		j.migration = p.migrate(t, p.qa, jobCheck(j.migration, action, version, evidence))
		t.Log(j.name, "migration", j.migration.ID, "revision", j.migration.Revision, action, j.migration.State)
	}
}

func TestOptInP4Pilot(t *testing.T) {
	if os.Getenv("MATRESTRA_P4_REHEARSAL") != "1" || os.Getenv("MATRESTRA_P4_FIXTURE") == "" {
		t.Skip("requires dedicated disposable Jenkins, Gitea and SSH fixtures")
	}
	pilotDriver(t, "begin")
	t.Cleanup(func() { pilotDriver(t, "freeze") })
	initial := jenkinsResults(t, "jenkins.json")
	p := pilotSetup(t)
	jobs := pilotJobs()
	pilotDriver(t, "open")
	for _, j := range jobs {
		p.prepareJob(t, j)
		p.compare(t, j, initial[j.name])
	}
	pilotDriver(t, "freeze")
	pilotDriver(t, "read", "legacy", "A")
	p.checkpoint(t, jobs, "freeze_old", "Jenkins stopped and queue empty. Neither writer has access")
	p.checkpoint(t, jobs, "enable_new", "Jenkins stopped. Same commit and artifacts verified")
	pilotDriver(t, "select")
	pilotDriver(t, "open")
	p.exercise(t, jobs)
	p.checkpoint(t, jobs, "freeze_new", "")
	p.stopHooks(t, jobs)
	pilotDriver(t, "freeze")
	pilotDriver(t, "read", "current", "B")
	p.checkpoint(t, jobs, "restore_old", "No active rules or writers. Checked version B on test")
	pilotDriver(t, "restore")
	restored := jenkinsResults(t, "restored.json")
	for job, r := range initial {
		got := restored[job]
		if got.Number <= r.Number || got.Commit != r.Commit || got.Digest != r.Digest {
			t.Fatal("wrong restored job", job)
		}
	}
	p.checkpoint(t, jobs, "finish", "Pinned Jenkins samples passed and both writers are disabled")
	for _, j := range jobs {
		latest, err := p.svc.MigrationDetail(p.qa, api.MigrationRef{ProjectID: p.set.ProjectID, ID: j.migration.ID})
		actions := []string{"save", "compare", "freeze_old", "enable_new", "freeze_new", "restore_old", "finish"}
		if err != nil || len(latest.History) != len(actions) || latest.State != "finished" {
			t.Fatal("missing handover evidence", err)
		}
		for i, e := range latest.History {
			expected := len(actions) - i
			if e.Revision != int64(expected) || e.Action != actions[expected-1] || e.Actor != p.testerID {
				t.Fatal("wrong handover sequence", i)
			}
			if e.Action == "restore_old" && (j.lastCommit == "" || e.Version != j.lastCommit) {
				t.Fatal("wrong version at withdrawal")
			}
			t.Log("audit", j.migration.ID, e.Revision, e.At, e.Actor, e.Action, e.State, e.Version)
		}
	}
}
