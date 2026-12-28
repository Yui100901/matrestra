package api

// Uploaded names are for display only. A verified PackageID is required
// before the usual, separate container import confirmation can be requested.
type ImageArchiveMember struct {
	Image     string   `json:"image"`
	Manifest  string   `json:"manifest"`
	Platform  string   `json:"platform"`
	Tags      []string `json:"tags"`
	PackageID string   `json:"packageId,omitempty"`
}
type ImageArchivePreview struct {
	Items  []ImageArchiveMember `json:"items"`
	Bytes  int64                `json:"bytes"`
	Digest string               `json:"digest"`
	Gzip   bool                 `json:"gzip"`
}
type ImageArchiveSelection struct {
	Items []ContainerRef `json:"items"`
	Gzip  bool           `json:"gzip"`
}
