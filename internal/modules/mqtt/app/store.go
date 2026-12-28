package app

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
)

const KeyPurpose = "mqtt/broker/v1"

// Password material is only opened for a connection. Even a pending change
// keeps an encrypted copy. Host credentials never enter persistent state.
type value struct {
	Source      string
	URL         string
	Username    string
	PasswordRef string
	Password    []byte
	CA          string
}

func newBox(key []byte) (cipher.AEAD, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(c)
}

func aad(revision int64, slot string) []byte {
	return []byte(fmt.Sprintf("%s/%d/%s", KeyPurpose, revision, slot))
}

func (s *Service) seal(v value, revision int64, slot string) ([]byte, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return s.box.Seal(nil, nil, plain, aad(revision, slot)), nil
}

func (s *Service) unseal(body []byte, revision int64, slot string) (value, error) {
	var v value
	plain, err := s.box.Open(nil, nil, body, aad(revision, slot))
	if err != nil {
		return v, err
	}
	defer clear(plain)
	err = json.Unmarshal(plain, &v)
	return v, err
}

func (s *Service) endpoint(v value) api.MQTTEndpoint {
	if v.Source == "host" {
		return api.MQTTEndpoint{Source: v.Source, URL: s.host.URL, Username: s.host.Username, CustomCA: s.host.Roots != nil}
	}
	return api.MQTTEndpoint{Source: v.Source, URL: v.URL, Username: v.Username, PasswordRef: v.PasswordRef, CustomCA: v.CA != ""}
}

func (s *Service) resolve(v value) (mqtt5.Config, error) {
	var cfg mqtt5.Config
	switch v.Source {
	case "disabled":
		return cfg, nil
	case "host":
		if !s.host.Valid() {
			return cfg, access.ErrConflict
		}
		cfg = s.host
		cfg.Password = bytes.Clone(s.host.Password)
		return cfg, nil
	case "console":
		cfg.URL, cfg.Username = v.URL, v.Username
		if v.CA != "" {
			cfg.Roots = x509.NewCertPool()
			certs := bytes.TrimSpace([]byte(v.CA))
			for len(certs) > 0 {
				if !bytes.HasPrefix(certs, []byte("-----BEGIN CERTIFICATE-----")) {
					return mqtt5.Config{}, access.ErrInvalid
				}
				block, rest := pem.Decode(certs)
				if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
					return mqtt5.Config{}, access.ErrInvalid
				}
				cert, err := x509.ParseCertificate(block.Bytes)
				if err != nil {
					return mqtt5.Config{}, access.ErrInvalid
				}
				cfg.Roots.AddCert(cert)
				certs = bytes.TrimSpace(rest)
			}
		}
		cfg.Password = bytes.Clone(v.Password)
		if !cfg.Valid() {
			clear(cfg.Password)
			return mqtt5.Config{}, access.ErrInvalid
		}
		return cfg, nil
	default:
		return cfg, access.ErrInvalid
	}
}

func (s *Service) load(ctx context.Context) error {
	var current, prior []byte
	err := s.Bus.DB.Read().QueryRowContext(ctx, "SELECT revision,current_value,previous_value FROM mqtt_broker_settings WHERE singleton=1").Scan(&s.revision, &current, &prior)
	if errors.Is(err, sql.ErrNoRows) {
		v := value{Source: "disabled"}
		if s.host.URL != "" {
			v.Source = "host"
		}
		current, err = s.seal(v, 0, "current")
	}
	if err != nil {
		return err
	}
	s.current, s.previous = current, prior
	return nil
}

func (s *Service) persist(ctx context.Context, tx *sql.Tx, candidate value) ([]byte, []byte, error) {
	old, err := s.unseal(s.current, s.revision, "current")
	if err != nil {
		return nil, nil, err
	}
	defer clear(old.Password)
	revision := s.revision + 1
	current, err := s.seal(candidate, revision, "current")
	if err != nil {
		return nil, nil, err
	}
	previous, err := s.seal(old, revision, "previous")
	if err != nil {
		return nil, nil, err
	}
	var result sql.Result
	if s.revision == 0 {
		result, err = tx.ExecContext(ctx, "INSERT INTO mqtt_broker_settings(singleton,revision,current_value,previous_value) VALUES(1,?,?,?) ON CONFLICT(singleton) DO NOTHING", revision, current, previous)
	} else {
		result, err = tx.ExecContext(ctx, "UPDATE mqtt_broker_settings SET revision=?,current_value=?,previous_value=? WHERE singleton=1 AND revision=?", revision, current, previous, s.revision)
	}
	if err != nil {
		return nil, nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, nil, err
	}
	if n != 1 {
		return nil, nil, access.ErrConflict
	}
	return current, previous, nil
}

func (s *Service) candidate(in api.MQTTChange) (value, error) {
	if in.Token != "" || in.Action != "replace" && (in.URL != "" || in.Username != "" || in.Password != "" || in.CA != "") {
		return value{}, access.ErrInvalid
	}
	switch in.Action {
	case "replace":
		if len(in.URL) > 2048 || len(in.CA) > 128<<10 || len(in.Password) > 4096 || strings.ContainsAny(in.Username, "\t\n\r\x00") || strings.TrimSpace(in.Username) == "" {
			return value{}, access.ErrInvalid
		}
		return value{Source: "console", URL: in.URL, Username: in.Username, Password: []byte(in.Password), PasswordRef: rand.Text(), CA: strings.TrimSpace(in.CA)}, nil
	case "rollback":
		if len(s.previous) == 0 {
			return value{}, access.ErrConflict
		}
		return s.unseal(s.previous, s.revision, "previous")
	case "preset":
		return value{Source: "host"}, nil
	case "disable":
		return value{Source: "disabled"}, nil
	default:
		return value{}, access.ErrInvalid
	}
}
