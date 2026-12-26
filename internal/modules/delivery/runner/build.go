// Package runner transports bounded, typed requests to the isolated Linux
// machine. The host never interpolates user input into an SSH command.
package runner

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

//go:embed build.py
var shell string

//go:embed tree.py
var tree string

var program = tree + "\n" + shell

type Request struct {
	Products        []api.BuildProduct
	Env             map[string]string
	Parameters      map[string]any
	Pins            []api.RepoPin
	Script          string
	Timeout         int
	Archive, Secret []byte
}

// Overflow is an untrusted hint from the sender. The host validates the
// code, ordinal and observed count against its own limits before recording.
type Overflow struct {
	Code    string
	Product int
	Used    int64
}
type Reply struct {
	Capacity    *Overflow
	Platform    string
	Products    []domain.Content
	Status      string
	Exit        int
	Output, Log string
}

var envName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func New(t contract.Task, v api.BuildProfile, snapshot api.RepoLock, archive []byte) Request {
	r := Request{Products: v.Products, Env: map[string]string{
		"MATRESTRA_TASK_ID": t.Job.ID, "MATRESTRA_RUN_ID": t.Run.ID, "MATRESTRA_STEP_ID": t.Step,
		"MATRESTRA_ITERATION": strconv.Itoa(t.Iteration), "MATRESTRA_UPSTREAM_RUN_ID": t.Run.Parent,
		"MATRESTRA_GRAPH_ID": t.Run.GraphID, "MATRESTRA_GRAPH_VERSION": strconv.FormatInt(t.Run.Version, 10),
		"MATRESTRA_SOURCE": t.Run.Source, "MATRESTRA_PROJECT_ID": v.ProjectID, "MATRESTRA_REPOSITORY_ID": snapshot.ID,
	}, Parameters: map[string]any{}, Script: v.Script, Timeout: v.Timeout, Pins: snapshot.Pins, Archive: archive}
	for _, p := range t.Ports {
		for _, item := range t.Parameters {
			if p.Name != item.Name || p.Kind == "credential" {
				continue
			}
			var value any = item.Value
			switch p.Kind {
			case "multi":
				var list []string
				if json.Unmarshal([]byte(item.Value), &list) != nil {
					continue
				}
				value = list
			case "integer", "number":
				value = json.Number(item.Value)
			case "boolean":
				value = item.Value == "true"
			}
			if p.Kind != "multi" && envName.MatchString(p.Name) {
				r.Env["MATRESTRA_PARAM_"+p.Name] = item.Value
			}
			r.Parameters[p.Name] = value
		}
	}
	for _, p := range snapshot.Pins {
		r.Env["MATRESTRA_REPO_"+strings.ToUpper(p.Alias)+"_COMMIT"] = p.Commit
	}
	return r
}
func Build(c *ssh.Client, r Request) (Reply, error) {
	var reply Reply
	err := remote.PythonLimit(c, program, r, &reply, 32<<20)
	return reply, err
}
