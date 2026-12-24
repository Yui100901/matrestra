// Command machine-client exchanges one private credential via stdin and
// immediately revokes the issued token. It never prints either credential.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Yui100901/matrestra/sdk/control"
)

type settings struct {
	Origin  string `json:"origin"`
	AppID   string `json:"appId"`
	GrantID string `json:"grantId"`
	Secret  string `json:"secret"`
}

func run(ctx context.Context, in io.Reader) error {
	raw, err := io.ReadAll(io.LimitReader(in, 8193))
	if err != nil || len(raw) > 8192 {
		return control.ErrConfig
	}
	var cfg settings
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || !errors.Is(d.Decode(&struct{}{}), io.EOF) {
		return control.ErrConfig
	}
	c := control.Config{Origin: cfg.Origin, AppID: cfg.AppID, GrantID: cfg.GrantID}
	s, err := c.Machine(ctx, cfg.Secret)
	if err != nil {
		return err
	}
	fmt.Println("机器会话到期时间", s.ExpiresAt.UTC().Format(time.RFC3339))
	if err := s.Revoke(ctx, cfg.Secret); err != nil {
		return errors.New("未能确认撤销，请在控制台核查")
	}
	fmt.Println("已撤销机器会话")
	return nil
}

func main() {
	if err := run(context.Background(), os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
