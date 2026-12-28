package app

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestIndexEnvironmentArchive(t *testing.T) {
	path := "source/" + strings.Repeat("sub/", 50) + ".env"
	archive := func(names ...string) []byte {
		t.Helper()
		var b bytes.Buffer
		tw := tar.NewWriter(&b)
		for _, name := range names {
			script := "APP=value\n"
			header := tar.Header{Name: name, Size: int64(len(script)), Mode: 0600, Typeflag: tar.TypeReg}
			if name == "link" {
				header.Typeflag = tar.TypeSymlink
				header.Linkname = path
				header.Size = 0
				script = ""
			}
			if name == "large" {
				header.Size = domain.MaxEnvironmentFile + 1
				script = strings.Repeat("x", int(header.Size))
			}
			if err := tw.WriteHeader(&header); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write([]byte(script)); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	valid := archive("source/ignore", path)
	wanted := map[string][]int{path: {0}}
	found, err := indexArchive(bytes.NewReader(valid), wanted)
	if err != nil {
		t.Fatal(err)
	}
	at := found[path]
	if string(valid[at.Offset:at.Offset+at.Size]) != "APP=value\n" {
		t.Fatal("PAX offset")
	}
	for i, raw := range [][]byte{archive(path, path), archive("link", path), archive("../bad", path), archive("miss"), append(bytes.Clone(valid), 42), valid[:len(valid)/2]} {
		if _, err = indexArchive(bytes.NewReader(raw), wanted); err == nil {
			t.Fatal("unsafe archive", i)
		}
	}
	if _, err = indexArchive(bytes.NewReader(archive("large")), map[string][]int{"large": {0}}); err == nil {
		t.Fatal("large dotenv file")
	}
}

func TestEnvironmentOrderAndPrivacy(t *testing.T) {
	service := Service{
		Variables: func(_ context.Context, _ *sql.Tx, _ access.Subject, scope api.SettingScope) ([]api.Setting, error) {
			return []api.Setting{{Name: "APPLICATION", Value: scope.Environment}, {Name: "DEPLOY", Value: "base"}}, nil
		},
		ResolveSet: func(_ context.Context, _ *sql.Tx, _ access.Subject, p, id string, r int64) ([]api.Setting, error) {
			if p != "p" || r != 4 {
				return nil, access.ErrConflict
			}
			return []api.Setting{{SettingScope: api.SettingScope{ProjectID: p, SetID: id}, Name: "DEPLOY", Value: id + "-value"}}, nil
		},
		ResolveSetting: func(_ context.Context, _ *sql.Tx, _ access.Subject, ref api.SettingRef) (api.Setting, error) {
			return api.Setting{SettingScope: api.SettingScope{ProjectID: "p", SetID: "third"}, SettingRef: ref, Name: "DEPLOY", Value: "fixed-value"}, nil
		},
	}
	machine := api.ProjectUse{ProjectID: "p", Environment: "dev"}
	a := api.GraphEnvironmentSource{Kind: "set", SetID: "first", Revision: 4}
	b := api.GraphEnvironmentSource{Kind: "set", SetID: "second", Revision: 4}
	apply := func(ports []api.GraphPort, layers ...api.GraphEnvironmentSource) (environment, error) {
		return service.environment(t.Context(), nil, access.Subject{}, machine, graphVariables(ports, layers)...)
	}
	env, err := apply(nil, a, b)
	if err != nil || !maps.Equal(env.values, map[string]string{"APPLICATION": "dev", "DEPLOY": "second-value"}) {
		t.Fatal("later layer", err)
	}
	first, err := apply(nil, b, a)
	if err != nil || first.values["DEPLOY"] != "first-value" || first.stamp == env.stamp {
		t.Fatal("reordered layer", err)
	}
	machine.Environment = "prod"
	port := api.GraphPort{Name: "DEPLOY", Setting: &api.SettingRef{ID: "fixed", Version: 1}}
	manual, err := apply([]api.GraphPort{port}, a, b)
	if err != nil || manual.values["DEPLOY"] != "fixed-value" || manual.values["APPLICATION"] != "prod" {
		t.Fatal("manual precedence", err)
	}
	raw, _ := json.Marshal(deployment{Pins: graphVariables([]api.GraphPort{port}, []api.GraphEnvironmentSource{a, b}), Variables: manual.stamp})
	if bytes.Contains(raw, []byte("-value")) {
		t.Fatal("plaintext in deployment")
	}
	a.Revision++
	if _, err = apply(nil, a, b); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed source", err)
	}
	var result api.BuildResult
	in := intake{b: build{Environment: environment{private: true}}, result: &result}
	in.finish(runner.Reply{Status: "success", Log: "plaintext", Output: "plaintext"})
	if result.Status != "success" || result.Log != "" || result.Output != "" {
		t.Fatal("controller exposed private response")
	}
}
