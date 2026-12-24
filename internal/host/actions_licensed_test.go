//go:build complete

package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

func TestHTTPSActionsRequiresLiveLicenseBeforeSend(t *testing.T) {
	h := licenseFixture(t, https.Bundle, actions.Bundle)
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
	s := controls(t, h.roleLab)
	_, ctx, _ := h.operator(t, "lighting", "actions.read", "actions.run")
	in := dim(dev.device.h.node)
	in.TimeoutSeconds = 300
	if _, err := s.Preview(ctx, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("no seat", err)
	}
	if _, err := dev.pulse(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"timeout", "disable"} {
		if step == "disable" {
			if _, err := dev.pulse(t.Context(), false); err != nil {
				t.Fatal(err)
			}
		}
		o := submitAction(t, s, ctx, in)
		if step == "timeout" {
			advance(device.SeatLifetime)
		} else {
			h.activate(t, "licenses", false)
		}
		if cmd, err := dev.PullAction(t.Context()); err != nil || cmd != nil {
			t.Fatal("licensed pull", cmd, err)
		}
		v, err := s.Get(ctx, api.ActionRef{ID: o.ID})
		if err != nil || v.State != "blocked" || v.Reason != "license" || v.Attempts != 0 {
			t.Fatal(v, err)
		}
	}
}
