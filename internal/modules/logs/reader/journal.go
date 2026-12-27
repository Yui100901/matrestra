package reader

import (
	"bytes"
	_ "embed"
	"io"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/records"
	"github.com/Yui100901/matrestra/internal/platform/remote"
)

//go:embed journal.sh
var journalSource string

func journal(c remote.Session, unit string, cur contract.Cursor) (contract.Batch, error) {
	p := remote.Script{Source: journalSource, Ready: "matrestra-sh-v1 journal"}
	var raw []byte
	status, err := p.Run(c, unit+"\n"+cur.Bookmark+"\n", io.Discard, func(r io.Reader) error {
		const limit = 1 << 20
		data, err := io.ReadAll(io.LimitReader(r, limit+1))
		if err != nil || len(data) > limit {
			return remote.ErrRemote
		}
		raw = data
		return nil
	})
	if err != nil {
		return contract.Batch{}, err
	}
	return journalResult(raw, status, cur)
}

func journalResult(raw []byte, status int, cur contract.Cursor) (contract.Batch, error) {
	b := contract.Batch{Next: cur}
	rows := bytes.Count(raw, []byte{'\n'})
	const page = records.MaxRows + 2
	if rows > page || len(raw) > 0 && raw[len(raw)-1] != '\n' ||
		records.Journal(bytes.NewReader(raw), &b) != nil ||
		status != 0 && !(status == 141 && rows == page && b.More) {
		return contract.Batch{}, remote.ErrRemote
	}
	return b, nil
}
