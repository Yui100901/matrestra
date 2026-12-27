// Package runner streams typed requests to the isolated Linux
// machine. The host never interpolates user input into an SSH command.
package runner

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

//go:embed build.py
var shell string

//go:embed tree.py
var tree string

var program = tree + "\n" + shell

type Request struct {
	Products      []api.BuildProduct
	Env           map[string]string
	Parameters    map[string]any
	Pins          []api.RepoPin
	Script        string
	Timeout       int
	Archive       io.Reader `json:"-"`
	ArchiveSize   int64
	ArchiveDigest string
	Secret        []byte
}

// ProductReceiver consumes exactly one frame stream and the 32-byte
// sender digest following its end marker. Product order is the frozen
// profile order. No product body is part of a control message.
type ProductReceiver func(index int, platform string, body io.Reader) error

type Reply struct {
	Platform                    string
	ProductCount, FailedProduct int
	Status, Failure             string
	Exit                        int
	Output, Log                 string
}

var errProduct = errors.New("invalid build product stream")

func readReply(src io.Reader, request Request, reply *Reply, receive ProductReceiver) error {
	// Only the status/log header is bounded. Product bodies follow it.
	r := bufio.NewReaderSize(src, 256<<10)
	header, err := r.ReadSlice('\n')
	if err != nil || json.Unmarshal(header, reply) != nil {
		return remote.ErrRemote
	}
	want := 0
	if reply.Status == "success" && reply.Exit == 0 && len(request.Secret) == 0 {
		want = len(request.Products)
	}
	if reply.ProductCount != want || want > 0 && (receive == nil || !domain.Platform(reply.Platform)) ||
		reply.Status == "success" && (reply.Failure != "" || len(request.Secret) != 0 && len(request.Products) != 0) {
		return errProduct
	}
	for i := range want {
		if err := receive(i, reply.Platform, r); err != nil {
			reply.FailedProduct = i + 1
			return errors.Join(errProduct, err)
		}
	}
	if domain.EndOfStream(r) != nil {
		return errProduct
	}
	return nil
}

var envName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func New(t contract.Task, v api.BuildProfile, snapshot api.RepoLock, archive io.Reader) Request {
	r := Request{Products: v.Products, Env: map[string]string{
		"MATRESTRA_TASK_ID": t.Job.ID, "MATRESTRA_RUN_ID": t.Run.ID, "MATRESTRA_STEP_ID": t.Step,
		"MATRESTRA_ITERATION": strconv.Itoa(t.Iteration), "MATRESTRA_UPSTREAM_RUN_ID": t.Run.Parent,
		"MATRESTRA_GRAPH_ID": t.Run.GraphID, "MATRESTRA_GRAPH_VERSION": strconv.FormatInt(t.Run.Version, 10),
		"MATRESTRA_SOURCE": t.Run.Source, "MATRESTRA_PROJECT_ID": v.ProjectID, "MATRESTRA_REPOSITORY_ID": snapshot.ID,
	}, Parameters: map[string]any{}, Script: v.Script, Timeout: v.Timeout, Pins: snapshot.Pins, Archive: archive, ArchiveSize: snapshot.Bytes, ArchiveDigest: snapshot.Digest}
	for _, p := range t.Ports {
		for _, item := range t.Parameters {
			if p.Name != item.Name || p.Kind == "credential" {
				continue
			}
			var value any = item.Value
			switch p.Kind {
			case "multi":
				var list []string
				if json.Unmarshal([]byte(item.Value), &list) != nil {
					continue
				}
				value = list
			case "integer", "number":
				value = json.Number(item.Value)
			case "boolean":
				value = item.Value == "true"
			}
			if p.Kind != "multi" && envName.MatchString(p.Name) {
				r.Env["MATRESTRA_PARAM_"+p.Name] = item.Value
			}
			r.Parameters[p.Name] = value
		}
	}
	for _, p := range snapshot.Pins {
		// A submodule path may contain "=". The manifest still carries the full pin.
		if !strings.Contains(p.Alias, "=") {
			r.Env["MATRESTRA_REPO_"+strings.ToUpper(p.Alias)+"_COMMIT"] = p.Commit
		}
	}
	return r
}
func (r Request) input() (io.Reader, error) {
	header, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	control := bytes.NewReader(append(header, '\n'))
	if r.Archive == nil {
		return control, nil
	}
	return io.MultiReader(control, r.Archive), nil
}

// An interrupted local source cannot have reached the script: checkout
// requires every byte and checks the digest before executing anything.
type sourceReader struct {
	read   int64
	r      io.Reader
	failed bool
}

func (s *sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	s.read += int64(n)
	if err != nil && err != io.EOF {
		s.failed = true
	}
	return n, err
}

func Build(c *ssh.Client, r Request, receive ProductReceiver) (Reply, error) {
	var src sourceReader
	if r.Archive != nil {
		src.r = r.Archive
		r.Archive = &src
	}
	var reply Reply
	input, err := r.input()
	if err != nil {
		return reply, err
	}
	err = remote.PythonStream(c, program, input, func(out io.Reader) error {
		return readReply(out, r, &reply, receive)
	})
	if errors.Is(err, errProduct) {
		reply.Status, reply.Failure, reply.Output = "failed", "product_stream", ""
		return reply, nil
	}
	if src.failed && src.read < r.ArchiveSize {
		return Reply{Status: "failed", Exit: -1, Failure: "source_invalid"}, nil
	}
	return reply, err
}
