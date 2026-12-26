package host

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
)

func TestCatalogProjectDestinations(t *testing.T) {
	h := newProjectLab(t)
	a := h.attachResource(t, "同名")
	b := h.attachResource(t, "同名")
	s := index.Service{Runtime: h.runtime(), Related: map[string]catalogSource{"projects": h.service.RelatedProjects}}
	member, reader, _ := h.operator(t, "projectreader", "catalog.read")
	q := api.CatalogQuery{ID: a.Target}
	page, err := s.Search(reader, q)
	if err != nil || page.Total != 1 || len(page.Related) != 0 || page.OpenOwner {
		t.Fatal("directory-only account", page, err)
	}
	h.bind(t, member, h.create(t, "只读第二个项目", "projects.read"), projects.Scope(b.ProjectID))
	page, err = s.Search(reader, q)
	if err != nil || len(page.Related) != 1 || page.Related[0].ID != b.ProjectID || page.Related[0].EnvironmentID != b.Environment || page.Related[0].Environment != "测试" {
		t.Fatal("unexpected relation", page, err)
	}
	page, err = s.Search(reader, api.CatalogQuery{})
	if err != nil || len(page.Related) != 0 {
		t.Fatal("list must not expand dependencies", page, err)
	}
	h.activate(t, "projects", false)
	page, err = s.Search(reader, q)
	if err != nil || len(page.Related) != 0 {
		t.Fatal("disabled owner", page, err)
	}
}

func TestCatalogDeviceAndProductDestinations(t *testing.T) {
	h := softwareFixture(t)
	device := h.issue(t, false).invite.Device.ID
	var first string
	for _, name := range []string{"可见产品", "隐藏产品"} {
		p, v := h.release(t, h.product(t, name), "1.0")
		h.install(t, p, v, device)
		if first == "" {
			first = p.ID
		}
	}
	s := index.Service{Runtime: h.runtime(), Related: map[string]catalogSource{
		"products": h.products.RelatedProducts, "identity": h.device.RelatedDevices,
	}}
	member, viewer, _ := h.operator(t, "catalogvisitor", "catalog.read")
	page, err := s.Search(viewer, api.CatalogQuery{ID: h.node.ID})
	if err != nil || page.Total != 1 || page.Items[0].UpdatedAt <= 0 || page.OpenOwner || len(page.Related) != 0 {
		t.Fatal("directory cannot imply device access", page, err)
	}
	h.bind(t, member, h.create(t, "可读一个产品", "products.read"), products.Scope(first))
	page, err = s.Search(viewer, api.CatalogQuery{ID: h.node.ID})
	if err != nil || len(page.Related) != 0 {
		t.Fatal("product-only reader cannot infer device", page, err)
	}
	h.bind(t, member, h.create(t, "本节点身份", "identity.read"), nodes.Scope(h.node))
	page, err = s.Search(viewer, api.CatalogQuery{ID: h.node.ID})
	if err != nil || page.OpenOwner || len(page.Related) != 2 ||
		page.Related[0].Kind != "device" || page.Related[0].ID != device ||
		page.Related[1].Kind != "product" || page.Related[1].ID != first {
		t.Fatal("visible installation", page, err)
	}
	h.bind(t, member, h.create(t, "原业务可见", "nodes.read"), nodes.Scope(h.node))
	page, err = s.Search(viewer, api.CatalogQuery{ID: h.node.ID})
	if err != nil || !page.OpenOwner {
		t.Fatal("authorized origin missing", page, err)
	}
}
