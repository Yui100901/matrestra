package api

type ResourceDocumentRef struct {
	Resource string `json:"resource"`
	ID       string `json:"id"`
	Version  int64  `json:"version"`
}

// ResourceDocument is the metadata of one immutable version. Attachments
// use a separate authorized read and never appear in search or export.
type ResourceDocument struct {
	ResourceDocumentRef
	Title    string `json:"title"`
	Note     string `json:"note"`
	Change   string `json:"change"`
	File     string `json:"file"`
	Media    string `json:"media"`
	Size     int    `json:"size"`
	MemberID string `json:"memberId"`
	At       int64  `json:"at"`
	Archived bool   `json:"archived"`
}
type ResourcePin struct {
	Latest   *ResourceDocument `json:"latest,omitempty"`
	ID       string            `json:"id"`
	From     string            `json:"from"`
	Document *ResourceDocument `json:"document,omitempty"`
}
type ResourceDocuments struct {
	Item     Resource           `json:"item"`
	Editable bool               `json:"editable"`
	Versions []ResourceDocument `json:"versions"`
	Pins     []ResourcePin      `json:"pins"`
}
type ResourceDocumentQuery struct {
	Resource string `json:"resource"`
}
type ResourceDocumentSave struct {
	ResourceDocumentRef
	Revision int64  `json:"revision"`
	Title    string `json:"title"`
	Note     string `json:"note"`
	Change   string `json:"change"`
	File     string `json:"file"`
	Content  string `json:"content"`
}
type ResourceFileQuery struct {
	ResourceDocumentRef
	Pin string `json:"pin"`
}
type ResourceFile struct {
	File    string `json:"file"`
	Content string `json:"content"`
}
type ResourcePinChange struct {
	ResourceDocumentRef
	Destination string `json:"destination"`
	Revision    int64  `json:"revision"`
}
type ResourceRepin struct {
	ResourcePinChange
	Pin  string `json:"pin"`
	Next int64  `json:"next"`
}
type ResourceUnpin struct {
	ID          string `json:"id"`
	Destination string `json:"destination"`
	Revision    int64  `json:"revision"`
}
