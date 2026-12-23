package device

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	jose "github.com/go-jose/go-jose/v4"
)

const requestType = "matrestra-device-v1+jws"

// Decode accepts exactly one JSON object. Reject duplicate names (including
// case aliases used by encoding/json), excessive nesting and unknown fields.
func Decode(data []byte, out any) error {
	if len(data) == 0 || len(data) > DataLimit || !utf8.Valid(data) || !json.Valid(data) || bytes.TrimSpace(data)[0] != '{' {
		return ErrInvalid
	}
	tokens := json.NewDecoder(bytes.NewReader(data))
	tokens.UseNumber()
	if !unique(tokens, 0) {
		return ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(out) != nil {
		return ErrInvalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return ErrInvalid
	}
	return nil
}
func unique(d *json.Decoder, depth int) bool {
	if depth > 24 {
		return false
	}
	v, err := d.Token()
	if err != nil {
		return false
	}
	switch v {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			k, ok := key.(string)
			// Protocol field names are ASCII. Unicode case folds must not
			// introduce an alias for a trusted member during struct decoding.
			for _, r := range k {
				if r > 127 {
					return false
				}
			}
			k = strings.ToLower(k)
			if err != nil || !ok || seen[k] || !unique(d, depth+1) {
				return false
			}
			seen[k] = true
		}
	case json.Delim('['):
		for d.More() {
			if !unique(d, depth+1) {
				return false
			}
		}
	default:
		return true
	}
	_, err = d.Token()
	return err == nil
}

type Signed struct {
	keyID   string
	message *jose.JSONWebSignature
}

func KeyID(code string) (string, error) {
	id, secret, ok := strings.Cut(code, ".")
	if !ok || !identifier.MatchString(id) || !identifier.MatchString(secret) {
		return "", ErrInvalid
	}
	return "enroll." + id, nil
}
func validKeyID(s string) bool {
	kind, id, ok := strings.Cut(s, ".")
	return ok && (kind == "enroll" || kind == "device") && identifier.MatchString(id)
}

// Sign produces compact JWS with a fixed protected type and algorithm.
// Confidentiality and server authentication require the TLS transport.
func Sign(key ed25519.PrivateKey, kid string, req Request) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize || !validKeyID(kid) {
		return nil, ErrInvalid
	}
	raw, err := json.Marshal(req)
	if err != nil || len(raw) > Limit(req.Operation) {
		return nil, ErrInvalid
	}
	opts := new(jose.SignerOptions).WithType(requestType).WithHeader(jose.HeaderKey("kid"), kid)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, opts)
	if err != nil {
		return nil, ErrInvalid
	}
	msg, err := signer.Sign(raw)
	if err != nil {
		return nil, ErrInvalid
	}
	encoded, err := msg.CompactSerialize()
	if err != nil || len(encoded) > Limit(req.Operation) {
		return nil, ErrInvalid
	}
	return []byte(encoded), nil
}

// Parse returns only an untrusted lookup hint. No payload is exposed before
// verification with a platform-pinned public key. No in-band key is accepted.
func Parse(packet []byte) (Signed, error) {
	if len(packet) == 0 || len(packet) > DataLimit {
		return Signed{}, ErrInvalid
	}
	parts := bytes.SplitN(packet, []byte("."), 4)
	if len(parts) != 3 || len(parts[0]) > 512 || len(parts[1]) == 0 || len(parts[2]) != 86 || bytes.ContainsAny(packet, " \r\n\t=") {
		return Signed{}, ErrInvalid
	}
	header, err := base64.RawURLEncoding.Strict().DecodeString(string(parts[0]))
	var h struct {
		Algorithm string `json:"alg"`
		Type      string `json:"typ"`
		ID        string `json:"kid"`
	}
	if err != nil || Decode(header, &h) != nil || h.Algorithm != "EdDSA" || h.Type != requestType || !validKeyID(h.ID) {
		return Signed{}, ErrInvalid
	}
	msg, err := jose.ParseSignedCompact(string(packet), []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(msg.Signatures) != 1 {
		return Signed{}, ErrInvalid
	}
	protected := msg.Signatures[0].Protected
	if protected.KeyID != h.ID || protected.ExtraHeaders[jose.HeaderType] != requestType {
		return Signed{}, ErrInvalid
	}
	return Signed{keyID: h.ID, message: msg}, nil
}
func (s Signed) Lookup() (kind, id string) {
	kind, id, _ = strings.Cut(s.keyID, ".")
	return
}
func (s Signed) Verify(pk ed25519.PublicKey) (Request, error) {
	if s.message == nil || len(pk) != ed25519.PublicKeySize {
		return Request{}, ErrInvalid
	}
	raw, err := s.message.Verify(pk)
	var req Request
	if err != nil || Decode(raw, &req) != nil {
		return Request{}, ErrInvalid
	}
	return req, nil
}
