package executor

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"

	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
)

func digest(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

const backupHeader = "matrestra/ops-before/v1"

// Hidden names cannot be addressed by the regular relative-path API. Keep
// the prior bytes on the managed machine; never return them in a receipt.
func backupName(name string) string { return ".matrestra-before-" + digest([]byte(name)) }

func encodePrior(run, before, after string, content []byte) []byte {
	return append([]byte(backupHeader+"\n"+run+"\n"+before+"\n"+after+"\n"), content...)
}

func previous(body []byte, run, before, after string) ([]byte, bool) {
	p := bytes.SplitN(body, []byte("\n"), 5)
	if len(p) != 5 || string(p[0]) != backupHeader || !constraints.ID.Match(p[1]) || string(p[1]) != run || string(p[2]) != before || string(p[3]) != after || before == after {
		return nil, false
	}
	if before == "missing" {
		return nil, len(p[4]) == 0
	}
	if digest(p[4]) != before {
		return nil, false
	}
	return p[4], true
}
