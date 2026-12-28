package app

import (
	"github.com/Yui100901/matrestra/api"
	"testing"
)

func TestRetentionAcrossSharedServices(t *testing.T) {
	r := retentionRules{settings: map[api.ArtifactRetentionScope]retentionSetting{
		{ProjectID: "project", Service: "api"}:                        {Values: api.RetentionValues{MaxBuilds: 1, MaxDays: 2}},
		{ProjectID: "project", Service: "worker"}:                     {Values: api.RetentionValues{MaxBuilds: 10, MaxDays: 20}},
		{ProjectID: "project", Service: "worker", Environment: "dev"}: {Values: api.RetentionValues{MaxBuilds: 1, MaxDays: 5}},
	}, services: []api.ProjectService{{Service: "api", Products: []string{"app"}}, {Service: "worker", Products: []string{"app"}}}}
	original := api.Artifact{Product: api.BuildProduct{Name: "app"}, ProjectID: "project", CreatedAt: 1}
	if v := r.exceeded(original, 3, 8*86400000); v != "" {
		t.Fatal("worker still protects it", v)
	}
	original.Environment = "dev"
	if v := r.exceeded(original, 3, 8*86400000); v != "both" {
		t.Fatal("both would expire", v)
	}
	original.Product.Name = "unrelated"
	if v := r.exceeded(original, 3, 8*86400000); v != "" {
		t.Fatal("project defaults apply", v)
	}
}
