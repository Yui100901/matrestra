package engine

import (
	"context"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// History records include arbitrary commands and comments from image
// authors. Decode only the stable identifier, time and size fields.
type ImageLayer struct {
	ID      string
	Created int64
	Size    *int64
}

func (c *Client) ImageHistory(ctx context.Context, id string) ([]ImageLayer, error) {
	if !domain.Digest(id) {
		return nil, ErrUnsafe
	}
	var rows []ImageLayer
	if err := c.read(ctx, "/images/"+id+"/history", &rows); err != nil || rows == nil {
		return nil, ErrUnsafe
	}
	for i, v := range rows {
		if !domain.Digest(v.ID) {
			rows[i].ID = ""
		}
		if v.Size != nil && *v.Size < 0 {
			rows[i].Size = nil
		}
		if v.Created < 0 || v.Created > 253402300799 {
			rows[i].Created = 0
		}
	}
	// A tag or image may disappear while Docker is resolving the request.
	// Check the same immutable image again before displaying any history.
	var info struct{ ID string }
	if err := c.read(ctx, "/images/"+id+"/json", &info); err != nil || info.ID != id {
		return nil, ErrImageChanged
	}
	return rows, nil
}
