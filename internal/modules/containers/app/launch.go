package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type launcher interface {
	PreviewLaunch(context.Context, engine.Target, engine.Launch) (string, error)
	Launch(context.Context, engine.Target, engine.Launch, string, bool) (string, error)
}

func (s *Service) withControl(ctx context.Context, tx *sql.Tx, b *binding) error {
	g := api.GraphRef{}
	if b.Compose {
		g = b.Graph
	}
	live, _, err := s.bindGraph(ctx, tx, b.Actor, b.Host.ContainerTarget, "containers.control", g, false, b.Compose)
	if err != nil || live.Host != b.Host || live.Machine != b.Machine || live.Grant == "" {
		return access.ErrDenied
	}
	b.ControlStamp = live.Grant
	return nil
}

func (s *Service) prepareLaunch(o *operation, config api.ContainerCreate) error {
	if !engine.Launch(config).Valid() {
		return access.ErrInvalid
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return err
	}
	defer clear(raw)
	o.Options = s.box.Seal(nil, nil, raw, contextData(*o))
	env := []string{}
	for _, line := range config.Environment {
		key, _, _ := strings.Cut(line, "=")
		env = append(env, key)
	}
	config.Environment = env
	o.Create = &config
	return nil
}

func (s *Service) launch(ctx context.Context, c Engine, o *operation, preview, lookup bool) error {
	l, ok := c.(launcher)
	if !ok || o.Kind != "create" || o.Create == nil || o.Host.Stage != "test" || o.Image != o.Digest || o.Binding.Permission != "containers.image" {
		return access.ErrDenied
	}
	raw, err := s.box.Open(nil, nil, o.Options, contextData(*o))
	if err != nil {
		return access.ErrDenied
	}
	defer clear(raw)
	var options api.ContainerCreate
	if json.Unmarshal(raw, &options) != nil || options.Start != (o.Binding.ControlStamp != "") {
		return access.ErrConflict
	}
	if preview {
		o.Configuration, err = l.PreviewLaunch(ctx, o.target(), engine.Launch(options))
		return err
	}
	id, err := l.Launch(ctx, o.target(), engine.Launch(options), o.Configuration, lookup)
	if err != nil {
		return err
	}
	o.ContainerID, o.AfterState = id, "created"
	if options.Start {
		o.AfterState = "running"
	}
	return nil
}
