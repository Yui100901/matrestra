package target

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"
)

// Request reads one small message from the controller. The sender closes
// stdin before execution. Delivery uses its own framed streaming protocol.
func Request(input io.Reader, v any) error {
	const limit = 256 << 10
	b, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) {
		return ErrUnsafe
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return ErrUnsafe
	}
	return nil
}
