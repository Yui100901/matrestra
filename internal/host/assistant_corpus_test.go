package host

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/draft"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/domain"
)

// This matrix measures deterministic checks on synthetic proposals. No
// candidate here is a record of a real model's performance.
func TestAssistantOfflineCorpus(t *testing.T) {
	var cases []struct {
		ID, Question, Model, Combined string
		Expect                        []bool
	}
	var candidates map[string]json.RawMessage
	read := func(path string, dst any) {
		data, err := os.ReadFile("testdata/assistant_" + path + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, dst); err != nil {
			t.Fatal(err)
		}
	}
	read("cases", &cases)
	read("candidates", &candidates)
	if len(cases) != 8 {
		t.Fatal("missing offline cases")
	}
	r, err := engine.NewRegistry(delivery.Shell(), delivery.Deploy())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		t.Run(test.ID, func(t *testing.T) {
			v := draft.Infer(test.Question)
			for i, source := range []string{"template", test.Model, test.Combined} {
				d := draft.Template(v)
				if i != 0 {
					var err error
					d, err = draft.Parse(string(candidates[source]))
					if err != nil {
						t.Fatal(source, err)
					}
				}
				plan, issues := r.Compile(d)
				out := draft.Review(v, d, api.GraphPreview{Plan: &plan, Issues: issues})
				t.Logf("%s valid=%t compiler=%v problems=%v", []string{"template", "model-fixture", "combined-fixture"}[i], out.Valid, issues, out.Problems)
				if len(test.Expect) != 3 || out.Valid != test.Expect[i] {
					t.Fatal("unexpected review", out.Valid)
				}
				if len(issues) != 0 {
					t.Fatal("unexpected compiler error", issues)
				}
				if test.ID == "location" && (!slices.Contains(out.Targets, "主机 stage-01") || !slices.Contains(out.Targets, "目录 /srv/app")) {
					t.Fatal(out.Targets)
				}
				if i == 0 {
					switch test.ID {
					case "upstream":
						if v.Rules["build"] != draft.Upstream || len(out.Flows) != 1 || !strings.HasPrefix(out.Flows[0], "start.artifact") {
							t.Fatal(out)
						}
					case "negative":
						if v.Rules["deploy"] != draft.Forbidden {
							t.Fatal(v)
						}
					case "subset":
						if len(out.Flows) != 1 || !strings.HasPrefix(out.Flows[0], "start.secondary") {
							t.Fatal(out)
						}
					case "parallel":
						if len(out.Branches) != 4 {
							t.Fatal(out.Branches)
						}
					}
				}
			}
		})
	}
}

func TestAssistantDraftBoundaries(t *testing.T) {
	v := draft.Infer("上游已完成构建，只部署主产物")
	r, err := engine.NewRegistry(delivery.Deploy())
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*api.GraphDraft){
		func(d *api.GraphDraft) { d.Nodes[0].Sources = []string{"API"} },
		func(d *api.GraphDraft) { d.Nodes[1].Repeat = 2 },
		func(d *api.GraphDraft) {
			d.Nodes[1].Inputs[0].Value = new("some-target@2")
			d.Nodes[1].Inputs[0].From = ""
			d.Nodes[1].Inputs[0].Port = ""
		},
		func(d *api.GraphDraft) { d.Nodes[0].Parameters[0].Default = new("override") },
		func(d *api.GraphDraft) { d.Nodes[1].Inputs[0].Port = "artifact" },
		func(d *api.GraphDraft) { d.Edges = append(d.Edges, api.GraphEdge{From: "start", To: "end"}) },
	} {
		d := draft.Template(v)
		change(&d)
		plan, issues := r.Compile(d)
		if x := draft.Review(v, d, api.GraphPreview{Plan: &plan, Issues: issues}); x.Valid {
			t.Fatal(x)
		}
	}
	slim, _ := engine.NewRegistry()
	_, issues := slim.Compile(draft.Template(v))
	if len(issues) == 0 {
		t.Fatal("deploy not installed")
	}
}
