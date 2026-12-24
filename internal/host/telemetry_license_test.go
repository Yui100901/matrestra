//go:build complete

package host

import (
	"crypto/rand"
	"encoding/json"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	"github.com/Yui100901/matrestra/protocol/device"
)

func TestHTTPSObservationRequiresLiveEntitlement(t *testing.T) {
	h := licenseFixture(t, https.Bundle, telemetry.Bundle)
	advance := h.wireClock()
	ctx := t.Context()
	inv := nodeService(h.roleLab)
	def := sensorDefinition()
	def.Schema.Properties = append(def.Schema.Properties, api.FieldSpec{Key: "mistaken", Type: "integer", Access: "licensed"})
	ty, err := inv.Publish(h.manager, api.PublishNodeType{Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	h.node = addNode(t, inv, h.manager, ty, "受限设备")
	policy := append(sampleFeatures(),
		api.ProductFeature{Key: "property.restricted", Label: "测量", Capability: ty.Version, Access: "licensed", Entitlement: "pro", SeatMode: "seat"},
		api.ProductFeature{Key: "property.mistaken", Label: "同名免费项", Capability: ty.Version, Access: "free"})
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Features: policy})
	send, _, _, _ := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	dev := h.online(t, send, "观测站", key)
	sample := device.Observation{ID: rand.Text(), Key: "restricted", Sequence: 1, SampledAt: h.now.UnixMilli(), Quality: "good", Value: json.RawMessage("2"), Binding: &dev.binding}
	_, err = dev.ReportProperty(ctx, sample)
	expectRejection(t, err, device.BusinessDenied)
	if _, err = dev.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	r, err := dev.ReportProperty(ctx, sample)
	if err != nil || r.Duplicate || r.Disposition != "current" {
		t.Fatal(r, err)
	}
	free := sample
	free.ID, free.Key = rand.Text(), "mistaken"
	_, err = dev.ReportProperty(ctx, free)
	expectRejection(t, err, device.BusinessDenied)
	advance(device.SeatLifetime)
	_, err = dev.ReportProperty(ctx, sample)
	expectRejection(t, err, device.BusinessDenied)
	free.ID, free.Key, free.Binding, free.SampledAt = rand.Text(), "temperature", nil, h.now.UnixMilli()
	if _, err = dev.ReportProperty(ctx, free); err != nil {
		t.Fatal("seat expiry affected free reports", err)
	}
}
