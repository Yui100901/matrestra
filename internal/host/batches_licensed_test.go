//go:build complete

package host

import (
	"github.com/Yui100901/matrestra/internal/modules/batches"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/https"

	"github.com/Yui100901/matrestra/protocol/device"
)

func TestBatchRequiresLicenseAtPreviewAndDelivery(t *testing.T) {
	h := licenseFixture(t, https.Bundle, actions.Bundle, batches.Bundle)
	advance := h.wireClock()
	inv := nodeService(h.roleLab)
	def := sensorDefinition()
	def.Schema.Actions[1].Access = "licensed"
	ty, err := inv.Publish(h.manager, api.PublishNodeType{Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	h.node = addNode(t, inv, h.manager, ty, "商业灯具")
	policy := append(sampleFeatures(), api.ProductFeature{Key: "action.dim", Label: "调光", Capability: ty.Version, Access: "licensed", Entitlement: "pro", SeatMode: "seat"})
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Features: policy})
	send, _, _, _ := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	dev := h.online(t, send, "照明节点", key)

	b := &batchLab{roleLab: h.roleLab, svc: batchService(h.runtime(), controls(t, h.roleLab))}
	_, b.actor, _ = h.operator(t, "batcher", "nodes.read", "nodes.manage", "nodes.groups", "batches.read", "batches.run", "actions.read", "actions.run")
	_, b.reviewer, _ = h.operator(t, "independent", "nodes.read", "nodes.approve")
	b.reader = b.actor
	n := dev.device.h.node
	b.group = saveGroup(t, inv, b.actor, api.NodeGroup{Name: "会议灯组", Members: []api.NodePlacement{{ID: n.ID, Revision: n.Revision, SceneRole: "照明"}}})
	b.freeze(t)
	b.request.TimeoutSeconds = 300
	if v := b.preview(t); v.Items[0].Reason != "license" || v.Summary.Waves != 0 {
		t.Fatal("no seat", v.Items[0])
	}
	if _, err := dev.pulse(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	r := b.apply(t, b.preview(t))
	if !r.Items[0].Licensed || r.Items[0].State != "queued" {
		t.Fatal("seat not checked", r.Items[0])
	}
	advance(device.SeatLifetime)
	if cmd, err := dev.PullAction(t.Context()); cmd != nil || err != nil {
		t.Fatal(cmd, err)
	}
	if e := b.get(t, r.Summary.ID).Items[0]; e.State != "skipped" || e.Reason != "license" || e.Attempts != 0 {
		t.Fatal(e)
	}
}
