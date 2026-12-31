package nodeagent

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
	"golang.org/x/term"
)

var usage = errors.New("用法 matrestra-node init --state DIR --origin https://HOST:PORT [--ca FILE] | public --state DIR | enroll --state DIR --space SPACE --type TYPE --capability N --key-version N | run --state DIR")

func readCode(in io.Reader) (string, error) {
	var b []byte
	var err error
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err = term.ReadPassword(int(f.Fd()))
	} else {
		b, err = io.ReadAll(io.LimitReader(in, 256))
	}
	defer clear(b)
	if err != nil || len(b) >= 256 {
		return "", errors.New("读取注册码失败")
	}
	return strings.TrimSpace(string(b)), nil
}

// Command returns only fixed, public diagnostics. Never echo flag parsing
// failures, which might contain pasted credentials.
func Command(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return usage
	}
	op := args[0]
	flags := flag.NewFlagSet("matrestra-node", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("state", "", "")
	var origin, ca string
	var input device.Enrollment
	var id terminal.Identity
	switch op {
	case "init":
		flags.StringVar(&origin, "origin", "", "")
		flags.StringVar(&ca, "ca", "", "")
	case "enroll":
		flags.StringVar(&input.Space, "space", "", "")
		flags.StringVar(&input.TypeID, "type", "", "")
		flags.Int64Var(&id.KeyVersion, "key-version", 0, "")
		flags.Int64Var(&id.Capability, "capability", 0, "")
	case "public", "run":
	default:
		return usage
	}
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *dir == "" {
		return usage
	}
	unlock, err := lock(*dir, op == "init")
	if err != nil {
		return err
	}
	defer unlock()
	if op == "init" {
		s, err := initialize(*dir, origin, ca)
		if err == nil {
			s.public(out)
		}
		return err
	}
	s, err := load(*dir)
	if err != nil {
		return err
	}
	defer clear(s.Key)
	if op == "public" {
		s.public(out)
		return nil
	}
	if s.Phase == "uncertain" {
		return errUnknown
	}
	if op == "enroll" {
		if input.Space == "" || input.TypeID == "" || id.Capability < 1 || id.KeyVersion < 1 {
			return usage
		}
		input.Server = true
		fmt.Fprintln(out, "请从标准输入提供一次性注册码")
		if input.Code, err = readCode(in); err != nil {
			return err
		}
		return enroll(ctx, *dir, s, id, input, out)
	}
	if s.Phase == "new" {
		return errors.New("请先完成登记")
	}
	send, err := s.transport()
	if err != nil {
		return err
	}
	c, err := terminal.New(s.Identity, s.Key, send, nil)
	if err != nil {
		return errState
	}
	return (runner{client: c, out: out, wait: pause}).run(ctx)
}
