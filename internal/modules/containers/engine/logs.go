package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// LogPosition is private to one immutable container ID on one pinned engine.
// Docker's since is inclusive. Count distinguishes records at the same instant.
type LogPosition struct {
	Epoch string // Resolved instance for a source explicitly tracking a name.
	Stamp string
	Count int64
}

type LogLine struct {
	At   int64
	Text string
}

type LogPage struct {
	Next      LogPosition
	Lines     []LogLine
	More, Gap bool
}

const (
	logRows   = 128
	logBudget = 1 << 20
)

// Only a name: selector may follow replacement instances. Bare names and ID
// prefixes remain invalid so callers cannot silently change an ID binding.
func ValidLogSelector(selector string) bool {
	name, byName := strings.CutPrefix(selector, "name:")
	if byName {
		return domain.Name.MatchString(name)
	}
	return domain.ContainerID.MatchString(selector)
}

func (c *Client) logTarget(ctx context.Context, selector string) (string, bool, error) {
	name, byName := strings.CutPrefix(selector, "name:")
	var x struct {
		ID, Name   string
		Config     struct{ Tty *bool }
		HostConfig struct{ LogConfig struct{ Type string } }
	}
	if err := c.read(ctx, "/containers/"+name+"/json", &x); err != nil {
		return "", false, err
	}
	// Docker resolves prefixes too. Never accept a partial match, a different
	// name, or an alias. Only the full instance ID reaches /logs.
	if !domain.ContainerID.MatchString(x.ID) || byName && x.Name != "/"+name || !byName && x.ID != selector ||
		x.Config.Tty == nil || x.HostConfig.LogConfig.Type == "" || x.HostConfig.LogConfig.Type == "none" {
		return "", false, ErrUnsafe
	}
	return x.ID, *x.Config.Tty, nil
}

// Logs uses the same SSH-forwarded Unix socket as inventory. Do not follow
// streams, request labels or relay an engine error body to a viewer.
func (c *Client) Logs(ctx context.Context, selector string, cur LogPosition) (LogPage, error) {
	if !ValidLogSelector(selector) || cur.Count < 0 || cur.Count > logBudget || (cur.Stamp == "") != (cur.Count == 0) ||
		cur.Epoch != "" && !domain.ContainerID.MatchString(cur.Epoch) {
		return LogPage{}, ErrUnsafe
	}
	if err := c.guard(ctx); err != nil {
		return LogPage{}, err
	}
	id, tty, err := c.logTarget(ctx, selector)
	if err != nil {
		return LogPage{}, err
	}
	rotated := cur.Epoch != "" && cur.Epoch != id
	byName := strings.HasPrefix(selector, "name:")
	if rotated {
		if !byName {
			return LogPage{}, ErrUnsafe
		}
		cur = LogPosition{}
	}
	query := "tail=64"
	if cur.Stamp != "" {
		t, err := time.Parse(time.RFC3339Nano, cur.Stamp)
		if err != nil || t.Unix() < 0 || t.UTC().Format(time.RFC3339Nano) != cur.Stamp {
			return LogPage{}, ErrUnsafe
		}
		query = fmt.Sprintf("since=%d.%09d", t.Unix(), t.Nanosecond())
	}
	if err := c.guard(ctx); err != nil {
		return LogPage{}, err
	}
	route := "/containers/" + id + "/logs?stdout=1&stderr=1&timestamps=1&" + query
	resp, err := c.requestBody(ctx, "GET", route, "", nil)
	if err != nil {
		return LogPage{}, err
	}
	page, err := logPage(resp.Body, tty, cur)
	closeErr := resp.Body.Close()
	if err != nil || closeErr != nil {
		return LogPage{}, ErrReply
	}
	if err = c.guard(ctx); err != nil {
		return LogPage{}, err
	}
	after, again, err := c.logTarget(ctx, selector)
	if err != nil || after != id || again != tty || c.check(ctx) != nil {
		return LogPage{}, ErrUnsafe
	}
	if err = c.guard(ctx); err != nil {
		return LogPage{}, err
	}
	if byName {
		page.Next.Epoch = id
	}
	return page, nil
}

func logPage(input io.Reader, tty bool, cur LogPosition) (LogPage, error) {
	page := LogPage{Next: cur}
	checkpoint, _ := time.Parse(time.RFC3339Nano, cur.Stamp)
	latest := checkpoint
	skip := cur.Count
	limited := &io.LimitedReader{R: input, N: logBudget + 1}
	err := scanLogs(limited, tty, func(raw []byte) (bool, error) {
		stamp, body, ok := bytes.Cut(raw, []byte{' '})
		if !ok || len(stamp) > 64 {
			return false, ErrReply
		}
		at, err := time.Parse(time.RFC3339Nano, string(stamp))
		if err != nil || at.Unix() < 0 {
			return false, ErrReply
		}
		key := at.UTC().Format(time.RFC3339Nano)
		// Some drivers round the since boundary. Never rewind a checkpoint
		// and replay earlier records on every poll.
		if at.Before(checkpoint) {
			return false, nil
		}
		if skip > 0 {
			if key == cur.Stamp {
				skip--
				return false, nil
			}
			// The inclusive checkpoint disappeared during rotation.
			page.Gap, skip = true, 0
		}
		if len(page.Lines) == logRows {
			page.More = true
			return true, nil
		}
		if at.After(latest) {
			latest = at
			page.Next = LogPosition{Stamp: key}
		}
		if at.Equal(latest) {
			page.Next.Count++
		} else {
			page.Gap = true
		}
		body = bytes.TrimSuffix(body, []byte{'\r'})
		text := "[已脱敏]"
		if len(body) <= 2048 && utf8.Valid(body) {
			text = string(body)
		}
		page.Lines = append(page.Lines, LogLine{At: at.UnixMilli(), Text: text})
		return false, nil
	})
	if err != nil || limited.N <= 0 {
		return LogPage{}, ErrReply
	}
	if skip > 0 {
		page.Gap = true
		page.Next = LogPosition{}
	}
	return page, nil
}

// Non-TTY responses multiplex stdout and stderr in 8-byte frames. A UTF-8
// sequence or a sensitive assignment may straddle frames. Reassemble each
// stream before redaction, preserving the order in which records started.
func scanLogs(input io.Reader, tty bool, emit func([]byte) (bool, error)) error {
	type line struct {
		bytes.Buffer
		done bool
	}
	var open [3]*line
	var queue []*line
	r := bufio.NewReader(input)
	var header [8]byte
	for {
		var data []byte
		var err error
		stream := byte(0)
		if tty {
			data, err = r.ReadSlice('\n')
			if errors.Is(err, bufio.ErrBufferFull) {
				err = nil
			}
		} else {
			if _, err = io.ReadFull(r, header[:]); err == nil {
				stream = header[0]
				n := binary.BigEndian.Uint32(header[4:])
				if stream != 1 && stream != 2 || header[1] != 0 || header[2] != 0 || header[3] != 0 || n > logBudget {
					return ErrReply
				}
				data = make([]byte, n)
				if _, err = io.ReadFull(r, data); err != nil {
					return ErrReply
				}
			}
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return ErrReply
		}
		for len(data) != 0 {
			x := open[stream]
			if x == nil {
				if len(queue) >= 256 {
					return ErrReply
				}
				x = &line{}
				open[stream] = x
				queue = append(queue, x)
			}
			var part []byte
			part, data, x.done = bytes.Cut(data, []byte{'\n'})
			x.Write(part)
			if x.done {
				open[stream] = nil
			}
			for len(queue) > 0 && queue[0].done {
				stop, e := emit(queue[0].Bytes())
				if stop || e != nil {
					return e
				}
				queue = queue[1:]
			}
		}
		if errors.Is(err, io.EOF) {
			for _, x := range queue {
				if stop, e := emit(x.Bytes()); stop || e != nil {
					return e
				}
			}
			return nil
		}
	}
}
