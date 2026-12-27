package reader

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/remote/operations"
)

func Host(client remote.Session, v api.LogSource, cur contract.Cursor) (contract.Batch, error) {
	var out contract.Batch
	if (v.Kind != "file" && v.Kind != "journal") || !domain.Valid(v) || !cur.ValidHost() {
		return out, access.ErrInvalid
	}
	if v.Kind == "journal" {
		b, err := journal(client, v.Selector, cur)
		if err != remote.ErrUnavailable {
			return b, err
		}
	}
	err := operations.Invoke(client, "logs", contract.HostRequest{Kind: v.Kind, Selector: v.Selector, Cursor: cur}, &out)
	if err != nil {
		return contract.Batch{}, err
	}
	if len(out.Lines) > 128 || !out.Next.ValidHost() {
		return contract.Batch{}, remote.ErrRemote
	}
	return out, nil
}
