package app

import (
	"archive/tar"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"path"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const EnvironmentKeyPurpose = "delivery/git-environment-index/v1"

func (s *Service) EnableEnvironmentFiles(key []byte) error {
	if len(key) != 32 {
		return access.ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	s.environmentFiles, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

type fileIndex struct {
	Offset, Size int64
	Digest       string
}

func environmentMember(b bundle, source api.GraphEnvironmentSource) (string, error) {
	if source.Kind != "file" || source.SetID != "" || source.Revision != 0 || source.LockID == "" || source.LockID != b.Meta.ID || !domain.Alias(source.Alias) || !domain.SHA(source.Commit) || len(source.Path) > 4096 || !domain.Relative(source.Path) {
		return "", access.ErrInvalid
	}
	var name string
	for _, r := range b.Context.Set.Items {
		if r.Alias != source.Alias {
			continue
		}
		for _, m := range r.Submodules {
			if domain.Overlap(m.Path, source.Path) {
				return "", access.ErrInvalid
			}
		}
		for _, p := range b.Meta.Pins {
			if p.Alias != source.Alias {
				continue
			}
			if p.Origin != r.Origin || p.Commit != source.Commit || p.Directory != r.Directory || name != "" {
				return "", access.ErrConflict
			}
			name = path.Join(p.Directory, source.Path)
		}
	}
	if name == "" {
		return "", access.ErrConflict
	}
	return name, nil
}

func indexBinding(b bundle, source api.GraphEnvironmentSource) []byte {
	source.Reference = ""
	data, _ := json.Marshal(struct {
		Purpose, Project, Digest string
		Actor                    access.Subject
		Source                   api.GraphEnvironmentSource
	}{EnvironmentKeyPurpose, b.Meta.ProjectID, b.Meta.Digest, b.Context.Actor, source})
	return data
}

type countedArchive struct {
	io.Reader
	count int64
}

func (r *countedArchive) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.count += int64(n)
	return n, err
}

// Index only the selected regular files. Consume and check the entire locked
// stream once outside SQL. Never interpret file contents as a path or command.
func indexArchive(stream io.Reader, wanted map[string][]int) (map[string]fileIndex, error) {
	r := &countedArchive{Reader: stream}
	tr := tar.NewReader(r)
	found := map[string]fileIndex{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || h.Typeflag != tar.TypeReg || !domain.Relative(h.Name) {
			return nil, access.ErrConflict
		}
		if len(wanted[h.Name]) == 0 {
			continue
		}
		if _, duplicate := found[h.Name]; duplicate || h.Size <= 0 || h.Size > domain.MaxEnvironmentFile {
			return nil, access.ErrInvalid
		}
		for key := range h.PAXRecords {
			if strings.HasPrefix(key, "GNU.sparse.") {
				return nil, access.ErrInvalid
			}
		}
		record := fileIndex{Offset: r.count, Size: h.Size}
		raw := make([]byte, h.Size)
		_, err = io.ReadFull(tr, raw)
		record.Digest = gitstore.Digest(raw)
		clear(raw)
		if err != nil {
			return nil, access.ErrConflict
		}
		found[h.Name] = record
	}
	if extra, err := io.Copy(io.Discard, r); err != nil || extra != 0 {
		return nil, access.ErrConflict
	}
	if len(found) != len(wanted) {
		return nil, access.ErrInvalid
	}
	return found, nil
}

func (s *Service) indexFiles(ctx context.Context, b bundle, sources []api.GraphEnvironmentSource) error {
	wanted := map[string][]int{}
	for i, v := range sources {
		if v.Kind != "file" || v.LockID != b.Meta.ID || v.Reference != "" {
			continue
		}
		name, err := environmentMember(b, v)
		if err != nil {
			return err
		}
		wanted[name] = append(wanted[name], i)
	}
	stream, err := b.key().Open(ctx, s.Bus.DB, b.Content)
	if err != nil {
		return access.ErrConflict
	}
	defer stream.Close()
	found, err := indexArchive(stream, wanted)
	if err != nil {
		return err
	}
	for name, positions := range wanted {
		raw, err := json.Marshal(found[name])
		if err != nil {
			return err
		}
		for _, i := range positions {
			token := s.environmentFiles.Seal(nil, nil, raw, indexBinding(b, sources[i]))
			sources[i].Reference = base64.RawURLEncoding.EncodeToString(token)
		}
	}
	return nil
}

func (s *Service) fileValues(ctx context.Context, tx *sql.Tx, a access.Subject, project string, v api.GraphEnvironmentSource) (map[string]string, error) {
	if s.environmentFiles == nil || len(v.Reference) == 0 || len(v.Reference) > 512 {
		return nil, access.ErrInvalid
	}
	b, err := s.workspace(ctx, tx, a, project, v.LockID)
	if err != nil {
		return nil, err
	}
	if _, err = environmentMember(b, v); err != nil {
		return nil, err
	}
	token, err := base64.RawURLEncoding.Strict().DecodeString(v.Reference)
	if err != nil || base64.RawURLEncoding.EncodeToString(token) != v.Reference {
		return nil, access.ErrInvalid
	}
	record, err := s.environmentFiles.Open(nil, nil, token, indexBinding(b, v))
	var index fileIndex
	if err != nil || json.Unmarshal(record, &index) != nil || index.Size <= 0 || index.Size > domain.MaxEnvironmentFile {
		return nil, access.ErrConflict
	}
	raw, err := b.key().ReadSection(ctx, s.Bus.DB, b.Content, index.Offset, index.Size)
	defer clear(raw)
	if err != nil || gitstore.Digest(raw) != index.Digest {
		return nil, access.ErrConflict
	}
	values, ok := domain.ParseEnvironment(raw)
	if !ok || len(values) == 0 {
		return nil, access.ErrInvalid
	}
	return values, nil
}
