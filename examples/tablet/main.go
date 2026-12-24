// Command tablet demonstrates a single-user public control client. The OS
// browser visits the platform directly. Only this process holds the proof and
// access token. The local UI is never served on a LAN address.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/Yui100901/matrestra/sdk/control"
)

func run() error {
	var cfg control.Config
	flag.StringVar(&cfg.Origin, "origin", "", "trusted Matrestra origin")
	flag.StringVar(&cfg.AppID, "app", "", "public client ID")
	flag.StringVar(&cfg.GrantID, "grant", "", "one grant ID")
	instance := flag.String("instance", "", "provisioned room instance ID (optional)")
	label := flag.String("room", "会议室", "local display name for this room")
	port := flag.Int("port", 7357, "registered loopback port")
	flag.Parse()
	host := fmt.Sprintf("127.0.0.1:%d", *port)
	t := &tablet{instance: *instance, label: *label, host: host, root: "http://" + host + "/tablet/", config: cfg, launch: rand.Text(), cookie: "tablet-" + rand.Text()}
	if _, err := cfg.Begin(t.root + "callback"); err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", host)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	server := &http.Server{Handler: http.NewCrossOriginProtection().Handler(t), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Println(t.root + "start/" + t.launch)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(drain); err != nil {
			return errors.New("退出时未能确认撤销，请在控制台核查")
		}
		if t.session != nil {
			return t.session.Revoke(drain, "")
		}
		return nil
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
