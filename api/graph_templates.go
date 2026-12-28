package api

// Projects and revisions are checked for both ends of the copy. A concurrent
// publish also invalidates the previous preview even if the draft is unchanged.
type GraphTemplatePoint struct {
	Preset    bool   `json:"preset,omitempty"`
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	Latest    int64  `json:"latest"`
}

type GraphTemplateQuery struct {
	Source GraphTemplatePoint `json:"source"`
	Target GraphTemplatePoint `json:"target"`
}

// Only positional keys, roles and types cross the source boundary. No graph
// node IDs, scripts, port labels, previous bindings or defaults are returned.
type GraphTemplateField struct {
	Key         string                `json:"key"`
	Kind        string                `json:"kind"`
	Step        int                   `json:"step"`
	Parent      string                `json:"parent,omitempty"`
	ProductKind string                `json:"productKind,omitempty"`
	Count       int                   `json:"count,omitempty"`
	Options     []GraphTemplateOption `json:"options,omitempty"`
}

// A compatible target setting layer. Source key names remain server-side.
type GraphTemplateOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type GraphTemplateEntry struct {
	Index  int                  `json:"index"`
	Steps  []string             `json:"steps"`
	Fields []GraphTemplateField `json:"fields"`
	Issues []string             `json:"issues"`
}

type GraphTemplateBinding struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type GraphTemplatePlan struct {
	Query    GraphTemplateQuery     `json:"query"`
	Entry    int                    `json:"entry"`
	Bindings []GraphTemplateBinding `json:"bindings"`
}

type GraphTemplatePreview struct {
	Fragment *GraphDraft `json:"fragment,omitempty"`
	Changes  []string    `json:"changes"`
	Issues   []string    `json:"issues"`
	Digest   string      `json:"digest"`
}

type GraphTemplateApply struct {
	Plan   GraphTemplatePlan `json:"plan"`
	Digest string            `json:"digest"`
}
