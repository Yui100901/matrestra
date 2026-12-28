//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"

	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func templateResource(ctx context.Context, tx *sql.Tx, a access.Subject, s *delivery.Service, q contract.TemplateRequest) (contract.TemplateResource, error) {
	if q.Kind == "variables" || q.Kind == "settings" {
		return projectService(s.Runtime).TemplateSettings(ctx, tx, a, q)
	}
	return s.TemplateResource(ctx, tx, a, q)
}

func (b buildStep) TemplateResource(ctx context.Context, tx *sql.Tx, a access.Subject, q contract.TemplateRequest) (contract.TemplateResource, error) {
	return templateResource(ctx, tx, a, b.service, q)
}

func (d deployStep) TemplateResource(ctx context.Context, tx *sql.Tx, a access.Subject, q contract.TemplateRequest) (contract.TemplateResource, error) {
	return templateResource(ctx, tx, a, d.service, q)
}
