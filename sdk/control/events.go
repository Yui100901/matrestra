package control

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	wire "github.com/Yui100901/matrestra/protocol/control"
)

// Stream represents a single HTTP subscription. Use one reader. Close or
// cancel its context to interrupt a blocked Next. No implicit reconnect can
// silently discard an expired cursor.
type Stream struct {
	ctx     context.Context
	cancel  context.CancelFunc
	body    io.ReadCloser
	scanner *bufio.Scanner
	last    string
	once    sync.Once
}

func (s *Stream) Close() error {
	var err error
	s.once.Do(func() { s.cancel(); err = s.body.Close() })
	return err
}

// Cursor is initially the ready position and then the last delivered event.
// Persist it only after processing the associated event.
func (s *Stream) Cursor() string { return s.last }

// Subscribe with an empty after starts at the current tail. For a new
// snapshot first establish this subscription, then fetch Properties.
func (s *Session) Subscribe(ctx context.Context, after string) (*Stream, error) {
	if after != "" && !identifier.MatchString(after) {
		return nil, ErrConfig
	}
	live, cancel := context.WithCancel(ctx)
	req, err := s.request(live, http.MethodGet, "/events", nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if after != "" {
		req.Header.Set("Last-Event-ID", after)
	}
	client := s.config.client()
	client.Timeout = 0
	handshake := time.AfterFunc(15*time.Second, cancel)
	defer handshake.Stop()
	res, err := client.Do(req)
	if err != nil {
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrNetwork
	}
	stream := &Stream{ctx: live, cancel: cancel, body: res.Body, scanner: bufio.NewScanner(res.Body)}
	stream.scanner.Buffer(make([]byte, 1024), 16384)
	if res.StatusCode != 200 {
		defer stream.Close()
		return nil, responseError(res)
	}
	media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || media != "text/event-stream" {
		stream.Close()
		return nil, ErrResponse
	}
	f, err := stream.frame()
	if err != nil {
		stream.Close()
		return nil, err
	}
	if f.kind != "ready" || !identifier.MatchString(f.id) || after != "" && after != f.id {
		stream.Close()
		return nil, ErrResponse
	}
	stream.last = f.id
	return stream, nil
}

type frame struct{ kind, id, data string }

func (s *Stream) frame() (frame, error) {
	watchdog := time.AfterFunc(25*time.Second, s.cancel)
	defer watchdog.Stop()
	var f frame
	for i := 0; i < 8; i++ {
		if !s.scanner.Scan() {
			if s.ctx.Err() != nil {
				return frame{}, s.ctx.Err()
			}
			return frame{}, ErrNetwork
		}
		line := s.scanner.Text()
		if line == "" {
			if f.kind == "" || !json.Valid([]byte(f.data)) {
				return frame{}, ErrResponse
			}
			return f, nil
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return frame{}, ErrResponse
		}
		v = strings.TrimPrefix(v, " ")
		switch {
		case k == "id" && f.id == "":
			f.id = v
		case k == "event" && f.kind == "":
			f.kind = v
		case k == "data" && f.data == "":
			f.data = v
		default:
			return frame{}, ErrResponse
		}
	}
	return frame{}, ErrResponse
}

// Next skips heartbeats. On EOF or transport failure reconnect explicitly
// with the last processed cursor. On ErrResync discard the old projection.
func (s *Stream) Next() (wire.Event, error) {
	for {
		f, err := s.frame()
		if err != nil {
			s.Close()
			return wire.Event{}, err
		}
		switch f.kind {
		case "keepalive":
			if f.id == "" {
				continue
			}
		case "resync_required":
			s.Close()
			return wire.Event{}, ErrResync
		case "change":
			var event wire.Event
			if identifier.MatchString(f.id) && f.id != s.last && json.Unmarshal([]byte(f.data), &event) == nil && event.Role != "" && event.Field != "" && event.Index > 0 && event.Kind != "" {
				s.last = f.id
				return event, nil
			}
		}
		s.Close()
		return wire.Event{}, ErrResponse
	}
}
