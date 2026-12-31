package main

import (
	"context"
	"io"
	"strings"

	"github.com/Yui100901/matrestra/internal/nodeagent"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

const name = "MatrestraNode"

type service struct{ args []string }
type events struct{ log *eventlog.Log }

func (e events) Write(b []byte) (int, error) {
	return len(b), e.log.Info(1, strings.TrimSpace(string(b)))
}

func (s service) Execute(_ []string, requests <-chan svc.ChangeRequest, updates chan<- svc.Status) (bool, uint32) {
	updates <- svc.Status{State: svc.StartPending}
	log, err := eventlog.Open(name)
	if err != nil {
		return true, 1
	}
	defer log.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- nodeagent.Command(ctx, append([]string{"run"}, s.args...), nil, events{log}) }()
	live := svc.Status{State: svc.Running, Accepts: svc.AcceptShutdown | svc.AcceptStop}
	updates <- live
	for {
		select {
		case req, ok := <-requests:
			if !ok || req.Cmd == svc.Stop || req.Cmd == svc.Shutdown {
				updates <- svc.Status{State: svc.StopPending, WaitHint: 15000}
				cancel()
				if err := <-done; err != nil {
					_ = log.Error(2, err.Error())
					return true, 2
				}
				return false, 0
			}
			if req.Cmd == svc.Interrogate {
				updates <- live
			}
		case err := <-done:
			if err != nil {
				_ = log.Error(2, err.Error())
			}
			return true, 3
		}
	}
}

func runService(args []string) error {
	if ok, err := svc.IsWindowsService(); err != nil || !ok {
		return io.ErrUnexpectedEOF
	}
	return svc.Run(name, service{args})
}
