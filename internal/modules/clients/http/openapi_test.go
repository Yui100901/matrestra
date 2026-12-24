package clientshttp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients/app"
	"github.com/Yui100901/matrestra/protocol/control"
	"github.com/go-chi/chi/v5"
)

type specSchema struct {
	Properties map[string]json.RawMessage `json:"properties"`
	Required   []string                   `json:"required"`
	Additional bool                       `json:"additionalProperties"`
}

// Guard both sides of the public boundary. A newly reachable management
// route or a newly serialized internal field must break this test.
func TestPublicControlContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Servers) != 1 || spec.Servers[0].URL != "/open/v1" {
		t.Fatal("public version")
	}
	documented := map[string]bool{}
	for path, methods := range spec.Paths {
		for method := range methods {
			documented[strings.ToUpper(method)+" /open/v1"+path] = true
		}
	}
	router := chi.NewRouter()
	Open(t.Context(), router, &app.Service{})
	live := map[string]bool{}
	err = chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		live[method+" "+path] = true
		return nil
	})
	if err != nil || len(live) != 8 || !reflect.DeepEqual(live, documented) {
		t.Fatalf("public routes %v differ from spec %v (%v)", live, documented, err)
	}
	for _, v := range []any{control.Field{}, control.Operation{}, control.Catalog{}, control.Accepted{}, control.Target{}, control.Invocation{}, control.Property{}, control.Properties{}, control.Event{}, api.Problem{}, app.Token{}} {
		typ := reflect.TypeOf(v)
		var schema specSchema
		if err := json.Unmarshal(spec.Components.Schemas[typ.Name()], &schema); err != nil {
			t.Fatal(typ, err)
		}
		if schema.Additional || len(schema.Properties) != typ.NumField() {
			t.Fatal("field count", typ)
		}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
			if schema.Properties[name] == nil || slices.Contains(schema.Required, name) == strings.Contains(options, "omitempty") {
				t.Fatalf("%s.%s presence or optionality mismatch", typ, name)
			}
		}
	}
}
