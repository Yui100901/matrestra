package reader

import (
	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/remote/operations"
)

func Host(client *ssh.Client, v api.LogSource, cur contract.Cursor) (contract.Batch, error) {
	var out contract.Batch
	if (v.Kind != "file" && v.Kind != "journal") || !domain.Valid(v) {
		return out, access.ErrInvalid
	}
	err := operations.Invoke(client, "logs", contract.HostRequest{Kind: v.Kind, Selector: v.Selector, Cursor: cur}, &out)
	if err != nil {
		return contract.Batch{}, err
	}
	if len(out.Lines) > 128 || out.Next.Offset < 0 || len(out.Next.Bookmark) > 1024 || len(out.Next.Epoch) > 256 {
		return contract.Batch{}, remote.ErrRemote
	}
	return out, nil
}
