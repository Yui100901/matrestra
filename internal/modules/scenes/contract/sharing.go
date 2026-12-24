package contract

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Selection is limited to one binding. Each field covers a named role,
// including its declared multiplicity. Device identifiers are resolved here.
type Selection struct {
	Project, Instance string
	Revision          int64
	Operations        []api.OperationRef
	Fields            []Field
}

type Field struct {
	Role, Name string
	Subscribe  bool
}

type Source struct {
	Field
	Index int
	Node  api.Node
}

type Exposure struct {
	Instance   api.SceneInstance
	Operations []api.SceneOperation
	Sources    []Source
	Required   []access.ObjectCheck
	Stamp      string
}
