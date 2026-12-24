package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/protocol"
)

func bounded(value string, limit int) bool {
	return len(value) <= limit && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

type wire struct {
	id  protocol.AgentEnvelope
	out io.Writer
	in  *bufio.Reader
}

func (w wire) send(kind string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	data["version"] = w.id.Version
	data["sessionId"] = w.id.SessionID
	data["requestId"] = w.id.RequestID
	data["kind"] = kind
	b, err := json.Marshal(data)
	if err != nil || len(b) > protocol.MaxAgentFrameBytes {
		return ErrProtocol
	}
	if _, err = w.out.Write(append(b, '\n')); err != nil {
		return ErrFailed
	}
	return nil
}

// Only flat string fields are accepted in responses. Token decoding rejects
// duplicate names, case aliases, nulls, nested objects and trailing values.
func fields(b []byte, versioned bool) (map[string]string, error) {
	if !utf8.Valid(b) {
		return nil, ErrProtocol
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, ErrProtocol
	}
	values := make(map[string]string)
	for d.More() {
		name, err := d.Token()
		k, ok := name.(string)
		if err != nil || !ok || len(k) > 24 || len(values) >= 6 {
			return nil, ErrProtocol
		}
		if _, dup := values[k]; dup {
			return nil, ErrProtocol
		}
		v, err := d.Token()
		if err != nil {
			return nil, ErrProtocol
		}
		if k == "version" && versioned {
			n, ok := v.(json.Number)
			if !ok || n.String() != strconv.Itoa(protocol.AgentVersion) {
				return nil, ErrVersion
			}
			values[k] = n.String()
			continue
		}
		s, ok := v.(string)
		if !ok || strings.ContainsRune(s, 0) {
			return nil, ErrProtocol
		}
		values[k] = s
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return nil, ErrProtocol
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, ErrProtocol
	}
	return values, nil
}

func (w wire) receive(kind string, keys ...string) (map[string]string, error) {
	line, err := w.in.ReadSlice('\n')
	if err == io.EOF && len(line) == 0 {
		return nil, ErrFailed
	}
	if err != nil || len(line) > protocol.MaxAgentFrameBytes+1 {
		return nil, ErrProtocol
	}
	frame, err := fields(line, true)
	if err != nil {
		return nil, err
	}
	if frame["version"] == "" {
		return nil, ErrVersion
	}
	if frame["kind"] != kind || frame["sessionId"] != w.id.SessionID || frame["requestId"] != w.id.RequestID || len(frame) != len(keys)+4 {
		return nil, ErrProtocol
	}
	for _, k := range keys {
		if strings.TrimSpace(frame[k]) == "" {
			return nil, ErrProtocol
		}
	}
	return frame, nil
}
