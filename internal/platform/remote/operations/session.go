package operations

import (
	"bytes"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/remote"
)

// CommandStream permits a single reviewed request followed by at most
// one fixed cancellation byte. It never forwards terminal input.
func CommandStream(client remote.Session, request any, receive func(io.Reader, func(bool)) error) error {
	raw, err := json.Marshal(request)
	if err != nil || len(raw) > 64<<10 {
		return remote.ErrRemote
	}
	control := &stopReader{signal: make(chan byte, 1)}
	input := io.MultiReader(bytes.NewReader([]byte("!")), bytes.NewReader(raw), bytes.NewReader([]byte("\n")), control)
	return bundle.Stream(client, "ops", input, func(r io.Reader) error {
		defer control.finish(0)
		return receive(r, func(stop bool) {
			if stop {
				control.finish('!')
			} else {
				control.finish(0)
			}
		})
	})
}

type stopReader struct {
	signal chan byte
	once   sync.Once
}

func (r *stopReader) finish(value byte) { r.once.Do(func() { r.signal <- value }) }
func (r *stopReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	// Bound the writer even if the SSH transport disappears before
	// producing a frame. Command policy has an eight-second ceiling.
	select {
	case c := <-r.signal:
		if c == 0 {
			return 0, io.EOF
		}
		p[0] = c
		return 1, io.EOF
	case <-time.After(10 * time.Second):
		return 0, remote.ErrRemote
	}
}
