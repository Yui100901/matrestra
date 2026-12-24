package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type docAccess struct{ read, docs, edit access.Filter }

func (s *Service) documentRights(ctx context.Context, tx *sql.Tx) (docAccess, error) {
	var a docAccess
	var err error
	if a.read, err = s.ScopeFilter(ctx, tx, "catalog.read"); err != nil {
		return a, err
	}
	if a.docs, err = s.ScopeFilter(ctx, tx, "catalog.docs"); err != nil {
		return a, err
	}
	if a.edit, err = s.ScopeFilter(ctx, tx, "catalog.docs_edit"); errors.Is(err, access.ErrDenied) {
		a.edit = func(api.Scope) bool { return false }
		err = nil
	}
	return a, err
}

func (s *Service) documentTarget(ctx context.Context, tx *sql.Tx, space, id string, grants docAccess, write bool) (api.Resource, error) {
	var r api.Resource
	if !valid(id) {
		return r, access.ErrInvalid
	}
	sc := &r.Scope
	err := tx.QueryRowContext(ctx, `SELECT id,name,kind,owner,project,environment,node,object_id,revision
 FROM catalog_entries WHERE space_id=? AND id=? AND retired=0`, space, id).
		Scan(&r.ID, &r.Name, &r.Kind, &r.Owner, &sc.Project, &sc.Environment, &sc.Node, &sc.Object, &r.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Resource{}, access.ErrDenied
	}
	if err != nil {
		return api.Resource{}, err
	}
	if !grants.read(*sc) || !grants.docs(*sc) || write && !grants.edit(*sc) || s.Bus.Gate == nil {
		return api.Resource{}, access.ErrDenied
	}
	if err := s.Bus.Gate(ctx, tx, r.Owner); err != nil {
		if errors.Is(err, work.ErrUnavailable) {
			return api.Resource{}, access.ErrDenied
		}
		return api.Resource{}, err
	}
	return r, nil
}

const versionSQL = `SELECT v.resource_id,v.id,v.version,v.title,v.note,v.changes,v.filename,v.media,length(v.payload),v.member_id,v.at,d.archived
 FROM catalog_versions v JOIN catalog_documents d ON v.space_id=d.space_id AND v.resource_id=d.resource_id AND v.id=d.id
 WHERE v.space_id=? AND v.resource_id=?`

func readVersion(row interface{ Scan(...any) error }) (api.ResourceDocument, error) {
	var v api.ResourceDocument
	err := row.Scan(&v.Resource, &v.ID, &v.Version, &v.Title, &v.Note, &v.Change, &v.File, &v.Media, &v.Size, &v.MemberID, &v.At, &v.Archived)
	if errors.Is(err, sql.ErrNoRows) {
		return api.ResourceDocument{}, access.ErrDenied
	}
	return v, err
}

func (s *Service) Documents(ctx context.Context, in api.ResourceDocumentQuery) (api.ResourceDocuments, error) {
	out := api.ResourceDocuments{Versions: []api.ResourceDocument{}, Pins: []api.ResourcePin{}}
	err := s.Run(ctx, "catalog.documents", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		grants, err := s.documentRights(ctx, tx)
		if err != nil {
			return err
		}
		out.Item, err = s.documentTarget(ctx, tx, a.Space, in.Resource, grants, false)
		if err != nil {
			return err
		}
		out.Editable = grants.edit(out.Item.Scope)
		const history = versionSQL + " ORDER BY d.archived,v.id,v.version DESC"
		rows, err := tx.QueryContext(ctx, history, a.Space, in.Resource)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := readVersion(rows)
			if err != nil {
				return err
			}
			out.Versions = append(out.Versions, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.Pins, err = s.pins(ctx, tx, a.Space, in.Resource, grants, out.Editable)
		return err
	})
	if err != nil {
		return api.ResourceDocuments{}, err
	}
	return out, nil
}

func (s *Service) SaveDocument(ctx context.Context, in api.ResourceDocumentSave) (api.ResourceDocument, error) {
	var out api.ResourceDocument
	if !label(in.Title, 80) || !plain(in.Title) || !plain(in.Note) || utf8.RuneCountInString(in.Note) > 1200 ||
		!label(in.Change, 160) || !plain(in.Change) || in.Version < 0 || (in.ID == "") != (in.Version == 0) {
		return out, access.ErrInvalid
	}
	check := func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		grants, err := s.documentRights(ctx, tx)
		if err != nil {
			return err
		}
		r, err := s.documentTarget(ctx, tx, a.Space, in.Resource, grants, true)
		if err != nil {
			return err
		}
		if r.Revision != in.Revision {
			return access.ErrConflict
		}
		return nil
	}
	// Validate the bounded binary outside the writer. Check access again at commit.
	if err := s.Run(ctx, "catalog.document_check", "", check); err != nil {
		return out, err
	}
	media, data, err := attachment(in.File, in.Content)
	if err != nil {
		return out, err
	}
	err = s.Run(ctx, "catalog.document_save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := check(ctx, tx, a); err != nil {
			return err
		}
		ref := in.ResourceDocumentRef
		if ref.ID == "" {
			ref.ID = rand.Text()
			if _, err := tx.ExecContext(ctx, "INSERT INTO catalog_documents(space_id,resource_id,id,version,archived) VALUES(?,?,?,1,0)", a.Space, ref.Resource, ref.ID); err != nil {
				return err
			}
		} else {
			result, err := tx.ExecContext(ctx, `UPDATE catalog_documents SET version=version+1
 WHERE space_id=? AND resource_id=? AND id=? AND version=? AND archived=0`, a.Space, ref.Resource, ref.ID, ref.Version)
			if err != nil {
				return err
			}
			if n, e := result.RowsAffected(); e != nil || n != 1 {
				return access.ErrConflict
			}
			if in.File == "" {
				if err := tx.QueryRowContext(ctx, `SELECT filename,media,payload FROM catalog_versions
 WHERE space_id=? AND resource_id=? AND id=? AND version=?`, a.Space, ref.Resource, ref.ID, ref.Version).Scan(&in.File, &media, &data); err != nil {
					return err
				}
			}
		}
		if len(data) == 0 {
			if in.Note == "" {
				return access.ErrInvalid
			}
			data = []byte{}
		}
		var total int64
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM catalog_versions WHERE space_id=? AND resource_id=?", a.Space, in.Resource).Scan(&total); err != nil {
			return err
		}
		if total >= 256 {
			return access.ErrLimit
		}
		ref.Version++
		out = api.ResourceDocument{ResourceDocumentRef: ref, Title: in.Title, Note: in.Note, Change: in.Change, File: in.File, Media: media, Size: len(data), MemberID: a.Member, At: s.Bus.Now().UnixMilli()}
		if _, err := tx.ExecContext(ctx, `INSERT INTO catalog_versions(space_id,resource_id,id,version,title,note,changes,filename,media,payload,member_id,at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, a.Space, ref.Resource, ref.ID, ref.Version, out.Title, out.Note, out.Change, in.File, media, data, a.Member, out.At); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "catalog.document_save", ref.ID)
	})
	if err != nil {
		return api.ResourceDocument{}, err
	}
	return out, nil
}

func (s *Service) Download(ctx context.Context, in api.ResourceFileQuery) (api.ResourceFile, error) {
	var out api.ResourceFile
	err := s.Run(ctx, "catalog.download", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		grants, err := s.documentRights(ctx, tx)
		if err != nil {
			return err
		}
		if _, err = s.documentTarget(ctx, tx, a.Space, in.Resource, grants, false); err != nil {
			return err
		}
		if in.Pin != "" {
			var destination string
			err = tx.QueryRowContext(ctx, `SELECT destination FROM catalog_pins
 WHERE space_id=? AND id=? AND source=? AND document=? AND version=?`, a.Space, in.Pin, in.Resource, in.ID, in.Version).Scan(&destination)
			if errors.Is(err, sql.ErrNoRows) {
				return access.ErrDenied
			}
			if err != nil {
				return err
			}
			if _, err = s.documentTarget(ctx, tx, a.Space, destination, grants, false); err != nil {
				return err
			}
		}
		var data []byte
		err = tx.QueryRowContext(ctx, `SELECT filename,payload FROM catalog_versions
 WHERE space_id=? AND resource_id=? AND id=? AND version=? AND filename<>''`, a.Space, in.Resource, in.ID, in.Version).Scan(&out.File, &data)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrDenied
		}
		if err != nil {
			return err
		}
		out.Content = base64.StdEncoding.EncodeToString(data)
		return s.Audit(ctx, tx, a, "catalog.download", in.ID)
	})
	if err != nil {
		return api.ResourceFile{}, err
	}
	return out, nil
}
