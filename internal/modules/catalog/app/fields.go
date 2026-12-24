package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const maxFields = 32

func label(v string, max int) bool {
	return v != "" && strings.TrimSpace(v) == v && utf8.ValidString(v) && utf8.RuneCountInString(v) <= max && strings.IndexFunc(v, unicode.IsControl) < 0
}

func schema(ctx context.Context, tx *sql.Tx, space string) (api.CatalogSchema, error) {
	out := api.CatalogSchema{Fields: []api.CatalogField{}}
	var data string
	err := tx.QueryRowContext(ctx, "SELECT revision,fields FROM catalog_schemas WHERE space_id=?", space).Scan(&out.Revision, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal([]byte(data), &out.Fields)
	return out, err
}

func validateField(f api.CatalogField) bool {
	if !label(f.Name, 40) {
		return false
	}
	switch f.Type {
	case "tag", "text", "number":
		return len(f.Options) == 0
	case "choice":
		if len(f.Options) < 1 || len(f.Options) > 32 {
			return false
		}
		seen := map[string]bool{}
		for _, o := range f.Options {
			if !label(o, 48) || seen[strings.ToLower(o)] {
				return false
			}
			seen[strings.ToLower(o)] = true
		}
		return true
	}
	return false
}

// Field IDs and types are stable. A rename does not rewrite any profile.
// Choices may be extended, never silently repurposed or removed.
func (s *Service) Define(ctx context.Context, in api.CatalogDefine) (api.CatalogSchema, error) {
	var out api.CatalogSchema
	f := in.Field
	if !validateField(f) {
		return out, access.ErrInvalid
	}
	if f.Options == nil {
		f.Options = []string{}
	}
	err := s.Run(ctx, "catalog.define", "catalog.define", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		current, err := schema(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		if current.Revision != in.Revision {
			return access.ErrConflict
		}
		pos := -1
		for i, v := range current.Fields {
			if v.ID == f.ID {
				if v.Type != f.Type || len(f.Options) < len(v.Options) || !slices.Equal(f.Options[:len(v.Options)], v.Options) {
					return access.ErrInvalid
				}
				pos = i
			} else if strings.EqualFold(f.Name, v.Name) {
				return access.ErrConflict
			}
		}
		if f.ID == "" {
			if len(current.Fields) >= maxFields {
				return access.ErrInvalid
			}
			f.ID = rand.Text()
			current.Fields = append(current.Fields, f)
		} else if pos < 0 {
			return access.ErrInvalid
		} else {
			current.Fields[pos] = f
		}
		data, err := json.Marshal(current.Fields)
		if err != nil {
			return err
		}
		current.Revision++
		if _, err = tx.ExecContext(ctx, `INSERT INTO catalog_schemas(space_id,revision,fields) VALUES(?,?,?)
 ON CONFLICT(space_id) DO UPDATE SET revision=excluded.revision,fields=excluded.fields`, a.Space, current.Revision, string(data)); err != nil {
			return err
		}
		out = current
		return s.Audit(ctx, tx, a, "catalog.define", f.ID)
	})
	if err != nil {
		return api.CatalogSchema{}, err
	}
	return out, nil
}

// Empty text in an edit explicitly removes a value. Equality filters use
// the same canonical representation, including numeric zero.
func values(fields []api.CatalogField, patch []api.CatalogValue, remove bool) (map[string]string, error) {
	if len(patch) == 0 || len(patch) > maxFields {
		return nil, access.ErrInvalid
	}
	lookup := map[string]api.CatalogField{}
	for _, f := range fields {
		lookup[f.ID] = f
	}
	out := map[string]string{}
	for _, p := range patch {
		f, ok := lookup[p.Field]
		if _, duplicate := out[p.Field]; !ok || duplicate {
			return nil, access.ErrInvalid
		}
		v := p.Value
		if v == "" && remove {
			out[p.Field] = ""
			continue
		}
		if !label(v, 120) {
			return nil, access.ErrInvalid
		}
		switch f.Type {
		case "tag":
			if v != "true" {
				return nil, access.ErrInvalid
			}
		case "choice":
			if !slices.Contains(f.Options, v) {
				return nil, access.ErrInvalid
			}
		case "number":
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || math.IsInf(n, 0) || math.IsNaN(n) || math.Abs(n) > 1e15 || strings.ContainsAny(v, "xX_") {
				return nil, access.ErrInvalid
			}
			if n == 0 {
				v = "0"
			} else {
				v = strconv.FormatFloat(n, 'g', -1, 64)
			}
		case "text":
		default:
			return nil, access.ErrInvalid
		}
		out[p.Field] = v
	}
	return out, nil
}

func mergeFields(schema api.CatalogSchema, prior []api.CatalogValue, patch map[string]string) []api.CatalogValue {
	current := map[string]string{}
	for _, v := range prior {
		current[v.Field] = v.Value
	}
	for k, v := range patch {
		current[k] = v
	}
	out := []api.CatalogValue{}
	for _, f := range schema.Fields {
		if v := current[f.ID]; v != "" {
			out = append(out, api.CatalogValue{Field: f.ID, Value: v})
		}
	}
	return out
}
