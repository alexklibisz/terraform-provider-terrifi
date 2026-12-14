package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// randomMAC generates a random locally-administered MAC address (02:xx:xx:xx:xx:xx).
func randomMAC() string {
	return fmt.Sprintf("02:%02x:%02x:%02x:%02x:%02x",
		rand.Intn(256), rand.Intn(256), rand.Intn(256), rand.Intn(256), rand.Intn(256))
}

// randomVLAN returns a random VLAN ID in the range 100–3999 to avoid conflicts
// with existing networks or other test runs.
func randomVLAN() int {
	return 100 + rand.Intn(3900)
}

// ---------------------------------------------------------------------------
// Unit tests — no TF_ACC, no network, no env vars needed
// ---------------------------------------------------------------------------

func TestClientDeviceModelToAPI(t *testing.T) {
	ctx := context.Background()
	r := &clientDeviceResource{}

	t.Run("mac only", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC: types.StringValue("AA:BB:CC:DD:EE:FF"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "aa:bb:cc:dd:ee:ff", c.MAC, "MAC should be lowercased")
		assert.Empty(t, c.Name)
		assert.Empty(t, c.Note)
		assert.Empty(t, c.FixedIP)
		assert.False(t, c.UseFixedIP)
		assert.Empty(t, c.NetworkID)
		assert.Empty(t, c.LocalDNSRecord)
		assert.False(t, c.LocalDNSRecordEnabled)
		assert.Nil(t, c.VirtualNetworkOverrideEnabled)
		assert.Empty(t, c.VirtualNetworkOverrideID)
		assert.Nil(t, c.NetworkMembersGroupIDs)
		assert.Empty(t, c.FixedApMAC)
		assert.False(t, c.FixedApEnabled)
		assert.Nil(t, c.Blocked)
	})

	t.Run("all fields set", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:               types.StringValue("aa:bb:cc:dd:ee:ff"),
			Name:              types.StringValue("My Device"),
			Note:              types.StringValue("A note"),
			FixedIP:           types.StringValue("192.168.1.100"),
			NetworkID:         types.StringValue("net-123"),
			NetworkOverrideID: types.StringValue("vlan-456"),
			LocalDNSRecord:    types.StringValue("mydevice.local"),
			ClientGroupIDs: types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("group-789"),
			}),
			FixedApMAC: types.StringValue("11:22:33:44:55:66"),
			Blocked:    types.BoolValue(true),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "aa:bb:cc:dd:ee:ff", c.MAC)
		assert.Equal(t, "My Device", c.Name)
		assert.Equal(t, "A note", c.Note)
		assert.Equal(t, "192.168.1.100", c.FixedIP)
		assert.True(t, c.UseFixedIP)
		assert.Equal(t, "net-123", c.NetworkID)
		assert.Equal(t, "vlan-456", c.VirtualNetworkOverrideID)
		assert.NotNil(t, c.VirtualNetworkOverrideEnabled)
		assert.True(t, *c.VirtualNetworkOverrideEnabled)
		assert.Equal(t, "mydevice.local", c.LocalDNSRecord)
		assert.True(t, c.LocalDNSRecordEnabled)
		assert.Equal(t, []string{"group-789"}, c.NetworkMembersGroupIDs)
		assert.Equal(t, "11:22:33:44:55:66", c.FixedApMAC)
		assert.True(t, c.FixedApEnabled)
		assert.NotNil(t, c.Blocked)
		assert.True(t, *c.Blocked)
	})

	t.Run("multiple client group IDs", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC: types.StringValue("aa:bb:cc:dd:ee:ff"),
			ClientGroupIDs: types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("group-aaa"),
				types.StringValue("group-bbb"),
			}),
		}

		c := r.modelToAPI(ctx, model)

		assert.Len(t, c.NetworkMembersGroupIDs, 2)
		assert.Contains(t, c.NetworkMembersGroupIDs, "group-aaa")
		assert.Contains(t, c.NetworkMembersGroupIDs, "group-bbb")
	})

	t.Run("fixed_ip sets use_fixedip and network_id", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:       types.StringValue("aa:bb:cc:dd:ee:ff"),
			FixedIP:   types.StringValue("10.0.0.50"),
			NetworkID: types.StringValue("net-abc"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "10.0.0.50", c.FixedIP)
		assert.True(t, c.UseFixedIP)
		assert.Equal(t, "net-abc", c.NetworkID)
	})

	t.Run("local_dns_record sets local_dns_record_enabled", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:            types.StringValue("aa:bb:cc:dd:ee:ff"),
			LocalDNSRecord: types.StringValue("host.local"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "host.local", c.LocalDNSRecord)
		assert.True(t, c.LocalDNSRecordEnabled)
	})

	t.Run("network_override_id sets virtual_network_override_enabled", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:               types.StringValue("aa:bb:cc:dd:ee:ff"),
			NetworkOverrideID: types.StringValue("override-789"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "override-789", c.VirtualNetworkOverrideID)
		assert.NotNil(t, c.VirtualNetworkOverrideEnabled)
		assert.True(t, *c.VirtualNetworkOverrideEnabled)
	})

	t.Run("fixed_ap_mac sets fixed_ap_enabled", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:        types.StringValue("aa:bb:cc:dd:ee:ff"),
			FixedApMAC: types.StringValue("11:22:33:44:55:66"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "11:22:33:44:55:66", c.FixedApMAC)
		assert.True(t, c.FixedApEnabled)
	})

	t.Run("fixed_ap_mac uppercase normalized", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:        types.StringValue("aa:bb:cc:dd:ee:ff"),
			FixedApMAC: types.StringValue("AA:BB:CC:DD:EE:FF"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "aa:bb:cc:dd:ee:ff", c.FixedApMAC)
		assert.True(t, c.FixedApEnabled)
	})

	t.Run("fixed_ap_mac null does not set fixed_ap_enabled", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:        types.StringValue("aa:bb:cc:dd:ee:ff"),
			FixedApMAC: types.StringNull(),
		}

		c := r.modelToAPI(ctx, model)

		assert.Empty(t, c.FixedApMAC)
		assert.False(t, c.FixedApEnabled)
	})

	t.Run("blocked true", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:     types.StringValue("aa:bb:cc:dd:ee:ff"),
			Blocked: types.BoolValue(true),
		}

		c := r.modelToAPI(ctx, model)

		assert.NotNil(t, c.Blocked)
		assert.True(t, *c.Blocked)
	})

	t.Run("blocked false", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:     types.StringValue("aa:bb:cc:dd:ee:ff"),
			Blocked: types.BoolValue(false),
		}

		c := r.modelToAPI(ctx, model)

		assert.NotNil(t, c.Blocked)
		assert.False(t, *c.Blocked)
	})

	t.Run("uppercase MAC normalized", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC: types.StringValue("AA:BB:CC:DD:EE:FF"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "aa:bb:cc:dd:ee:ff", c.MAC)
	})

	t.Run("fixed_ip without network_id or override does not set use_fixedip", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:       types.StringValue("aa:bb:cc:dd:ee:ff"),
			FixedIP:   types.StringValue("192.168.1.100"),
			NetworkID: types.StringValue(""),
		}

		c := r.modelToAPI(ctx, model)

		// FixedIP is set on the intermediate struct, but UseFixedIP should
		// only be true when NetworkID is also present.
		assert.Equal(t, "192.168.1.100", c.FixedIP)
		assert.True(t, c.UseFixedIP, "modelToAPI sets UseFixedIP from FixedIP presence")
		assert.Empty(t, c.NetworkID)

		// unifi.BuildClientDeviceRequest is the safety net that prevents the invalid
		// API call: it should NOT set use_fixedip=true without a network.
		req := unifi.BuildClientDeviceRequest(c)
		assert.NotNil(t, req.UseFixedIP)
		assert.False(t, *req.UseFixedIP, "unifi.BuildClientDeviceRequest should not enable use_fixedip without any network")
		assert.Empty(t, req.FixedIP, "fixed_ip should not be sent without any network")
		assert.Empty(t, req.NetworkID)
	})

	t.Run("fixed_ip with network_override_id but no network_id", func(t *testing.T) {
		model := &clientDeviceResourceModel{
			MAC:               types.StringValue("aa:bb:cc:dd:ee:ff"),
			FixedIP:           types.StringValue("10.0.0.50"),
			NetworkOverrideID: types.StringValue("override-123"),
		}

		c := r.modelToAPI(ctx, model)

		assert.Equal(t, "10.0.0.50", c.FixedIP)
		assert.True(t, c.UseFixedIP)
		assert.Empty(t, c.NetworkID, "NetworkID should be empty when only network_override_id is set")
		assert.Equal(t, "override-123", c.VirtualNetworkOverrideID)
		assert.NotNil(t, c.VirtualNetworkOverrideEnabled)
		assert.True(t, *c.VirtualNetworkOverrideEnabled)

		// unifi.BuildClientDeviceRequest should fall back to override ID as network_id.
		req := unifi.BuildClientDeviceRequest(c)
		assert.NotNil(t, req.UseFixedIP)
		assert.True(t, *req.UseFixedIP, "use_fixedip should be true when override provides the network")
		assert.Equal(t, "10.0.0.50", req.FixedIP)
		assert.Equal(t, "override-123", req.NetworkID, "should fall back to override ID as network_id")
	})
}

func TestBuildClientDeviceRequest(t *testing.T) {
	t.Run("fixed_ip and network_id both set", func(t *testing.T) {
		c := &unifi.Client{
			MAC:       "aa:bb:cc:dd:ee:ff",
			FixedIP:   "10.0.0.50",
			NetworkID: "net-123",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Equal(t, "10.0.0.50", req.FixedIP)
		assert.Equal(t, "net-123", req.NetworkID)
		assert.NotNil(t, req.UseFixedIP)
		assert.True(t, *req.UseFixedIP)
	})

	t.Run("fixed_ip without any network", func(t *testing.T) {
		c := &unifi.Client{
			MAC:     "aa:bb:cc:dd:ee:ff",
			FixedIP: "10.0.0.50",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Empty(t, req.FixedIP, "fixed_ip should not be sent without any network")
		assert.Empty(t, req.NetworkID)
		assert.NotNil(t, req.UseFixedIP)
		assert.False(t, *req.UseFixedIP)
	})

	t.Run("fixed_ip falls back to override_id as network_id", func(t *testing.T) {
		c := &unifi.Client{
			MAC:                      "aa:bb:cc:dd:ee:ff",
			FixedIP:                  "10.0.0.50",
			VirtualNetworkOverrideID: "override-123",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Equal(t, "10.0.0.50", req.FixedIP)
		assert.Equal(t, "override-123", req.NetworkID, "should fall back to override ID")
		assert.NotNil(t, req.UseFixedIP)
		assert.True(t, *req.UseFixedIP)
	})

	t.Run("fixed_ip prefers explicit network_id over override_id", func(t *testing.T) {
		c := &unifi.Client{
			MAC:                      "aa:bb:cc:dd:ee:ff",
			FixedIP:                  "10.0.0.50",
			NetworkID:                "net-explicit",
			VirtualNetworkOverrideID: "override-123",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Equal(t, "10.0.0.50", req.FixedIP)
		assert.Equal(t, "net-explicit", req.NetworkID, "should prefer explicit network_id")
		assert.NotNil(t, req.UseFixedIP)
		assert.True(t, *req.UseFixedIP)
	})

	t.Run("network_id without fixed_ip", func(t *testing.T) {
		c := &unifi.Client{
			MAC:       "aa:bb:cc:dd:ee:ff",
			NetworkID: "net-123",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Empty(t, req.FixedIP)
		assert.Empty(t, req.NetworkID)
		assert.NotNil(t, req.UseFixedIP)
		assert.False(t, *req.UseFixedIP)
	})

	t.Run("virtual_network_override", func(t *testing.T) {
		c := &unifi.Client{
			MAC:                      "aa:bb:cc:dd:ee:ff",
			VirtualNetworkOverrideID: "vlan-456",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Equal(t, "vlan-456", req.VirtualNetworkOverrideID)
		assert.NotNil(t, req.VirtualNetworkOverrideEnabled)
		assert.True(t, *req.VirtualNetworkOverrideEnabled)
	})

	t.Run("fixed_ap_mac set", func(t *testing.T) {
		c := &unifi.Client{
			MAC:            "aa:bb:cc:dd:ee:ff",
			FixedApMAC:     "11:22:33:44:55:66",
			FixedApEnabled: true,
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Equal(t, "11:22:33:44:55:66", req.FixedApMAC)
		assert.NotNil(t, req.FixedApEnabled)
		assert.True(t, *req.FixedApEnabled)
	})

	t.Run("fixed_ap_mac empty", func(t *testing.T) {
		c := &unifi.Client{
			MAC: "aa:bb:cc:dd:ee:ff",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Empty(t, req.FixedApMAC)
		assert.NotNil(t, req.FixedApEnabled)
		assert.False(t, *req.FixedApEnabled)
	})

	t.Run("all fields together", func(t *testing.T) {
		blocked := true
		c := &unifi.Client{
			MAC:                      "aa:bb:cc:dd:ee:ff",
			Name:                     "Test Device",
			Note:                     "A note",
			FixedIP:                  "10.0.0.50",
			NetworkID:                "net-123",
			VirtualNetworkOverrideID: "vlan-456",
			LocalDNSRecord:           "test.local",
			NetworkMembersGroupIDs:   []string{"group-789", "group-abc"},
			FixedApMAC:               "11:22:33:44:55:66",
			Blocked:                  &blocked,
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Equal(t, "aa:bb:cc:dd:ee:ff", req.MAC)
		assert.Equal(t, "Test Device", req.Name)
		assert.Equal(t, "A note", req.Note)
		assert.NotNil(t, req.Noted)
		assert.True(t, *req.Noted)
		assert.Equal(t, "10.0.0.50", req.FixedIP)
		assert.Equal(t, "net-123", req.NetworkID)
		assert.NotNil(t, req.UseFixedIP)
		assert.True(t, *req.UseFixedIP)
		assert.Equal(t, "vlan-456", req.VirtualNetworkOverrideID)
		assert.NotNil(t, req.VirtualNetworkOverrideEnabled)
		assert.True(t, *req.VirtualNetworkOverrideEnabled)
		assert.Equal(t, "test.local", req.LocalDNSRecord)
		assert.NotNil(t, req.LocalDNSRecordEnabled)
		assert.True(t, *req.LocalDNSRecordEnabled)
		assert.Equal(t, []string{"group-789", "group-abc"}, req.NetworkMembersGroupIDs)
		assert.Equal(t, "11:22:33:44:55:66", req.FixedApMAC)
		assert.NotNil(t, req.FixedApEnabled)
		assert.True(t, *req.FixedApEnabled)
		assert.NotNil(t, req.Blocked)
		assert.True(t, *req.Blocked)
	})

	t.Run("nil network_members_group_ids sends empty slice", func(t *testing.T) {
		c := &unifi.Client{
			MAC: "aa:bb:cc:dd:ee:ff",
		}

		req := unifi.BuildClientDeviceRequest(c)

		assert.Equal(t, []string{}, req.NetworkMembersGroupIDs)
	})
}

func TestCheckV1Meta(t *testing.T) {
	t.Run("ok response", func(t *testing.T) {
		raw := json.RawMessage(`{"rc":"ok"}`)
		err := unifi.CheckV1Meta(raw)
		assert.NoError(t, err)
	})

	t.Run("error response", func(t *testing.T) {
		raw := json.RawMessage(`{"rc":"error","msg":"api.err.InvalidObject"}`)
		err := unifi.CheckV1Meta(raw)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "api.err.InvalidObject")
	})

	t.Run("empty meta", func(t *testing.T) {
		err := unifi.CheckV1Meta(nil)
		assert.NoError(t, err)
	})

	t.Run("invalid json", func(t *testing.T) {
		raw := json.RawMessage(`not json`)
		err := unifi.CheckV1Meta(raw)
		assert.NoError(t, err)
	})
}

func TestClientDeviceAPIToModel(t *testing.T) {
	r := &clientDeviceResource{}

	t.Run("minimal client", func(t *testing.T) {
		c := &unifi.Client{
			ID:  "client-123",
			MAC: "aa:bb:cc:dd:ee:ff",
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.Equal(t, "client-123", model.ID.ValueString())
		assert.Equal(t, "default", model.Site.ValueString())
		assert.Equal(t, "aa:bb:cc:dd:ee:ff", model.MAC.ValueString())
		assert.True(t, model.Name.IsNull(), "Name should be null")
		assert.True(t, model.Note.IsNull(), "Note should be null")
		assert.True(t, model.FixedIP.IsNull(), "FixedIP should be null")
		assert.True(t, model.NetworkID.IsNull(), "NetworkID should be null")
		assert.True(t, model.NetworkOverrideID.IsNull(), "NetworkOverrideID should be null")
		assert.True(t, model.LocalDNSRecord.IsNull(), "LocalDNSRecord should be null")
		assert.True(t, model.ClientGroupIDs.IsNull(), "ClientGroupIDs should be null")
		assert.True(t, model.FixedApMAC.IsNull(), "FixedApMAC should be null")
		assert.False(t, model.Blocked.ValueBool(), "Blocked should default to false")
	})

	t.Run("full client", func(t *testing.T) {
		blocked := true
		overrideEnabled := true
		c := &unifi.Client{
			ID:                            "client-456",
			MAC:                           "11:22:33:44:55:66",
			Name:                          "My Device",
			Note:                          "Some note",
			FixedIP:                       "192.168.1.50",
			UseFixedIP:                    true,
			NetworkID:                     "net-789",
			VirtualNetworkOverrideEnabled: &overrideEnabled,
			VirtualNetworkOverrideID:      "vlan-abc",
			LocalDNSRecord:                "mydevice.local",
			LocalDNSRecordEnabled:         true,
			NetworkMembersGroupIDs:        []string{"group-xyz"},
			FixedApMAC:                    "aa:bb:cc:dd:ee:ff",
			FixedApEnabled:                true,
			Blocked:                       &blocked,
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "mysite")

		assert.Equal(t, "client-456", model.ID.ValueString())
		assert.Equal(t, "mysite", model.Site.ValueString())
		assert.Equal(t, "11:22:33:44:55:66", model.MAC.ValueString())
		assert.Equal(t, "My Device", model.Name.ValueString())
		assert.Equal(t, "Some note", model.Note.ValueString())
		assert.Equal(t, "192.168.1.50", model.FixedIP.ValueString())
		assert.Equal(t, "net-789", model.NetworkID.ValueString())
		assert.Equal(t, "vlan-abc", model.NetworkOverrideID.ValueString())
		assert.Equal(t, "mydevice.local", model.LocalDNSRecord.ValueString())
		expected := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("group-xyz")})
		assert.True(t, model.ClientGroupIDs.Equal(expected), "ClientGroupIDs should contain group-xyz")
		assert.Equal(t, "aa:bb:cc:dd:ee:ff", model.FixedApMAC.ValueString())
		assert.True(t, model.Blocked.ValueBool())
	})

	t.Run("multiple client group IDs", func(t *testing.T) {
		c := &unifi.Client{
			ID:                     "client-multi",
			MAC:                    "aa:bb:cc:dd:ee:ff",
			NetworkMembersGroupIDs: []string{"group-aaa", "group-bbb"},
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.False(t, model.ClientGroupIDs.IsNull())
		expected := types.SetValueMust(types.StringType, []attr.Value{
			types.StringValue("group-aaa"),
			types.StringValue("group-bbb"),
		})
		assert.True(t, model.ClientGroupIDs.Equal(expected))
	})

	t.Run("use_fixedip false with stale fixed_ip", func(t *testing.T) {
		c := &unifi.Client{
			ID:         "client-789",
			MAC:        "aa:bb:cc:dd:ee:ff",
			FixedIP:    "192.168.1.99",
			UseFixedIP: false,
			NetworkID:  "net-old",
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.True(t, model.FixedIP.IsNull(), "FixedIP should be null when use_fixedip is false")
		assert.True(t, model.NetworkID.IsNull(), "NetworkID should be null when use_fixedip is false")
	})

	t.Run("local_dns_record_enabled false with stale record", func(t *testing.T) {
		c := &unifi.Client{
			ID:                    "client-aaa",
			MAC:                   "aa:bb:cc:dd:ee:ff",
			LocalDNSRecord:        "stale.local",
			LocalDNSRecordEnabled: false,
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.True(t, model.LocalDNSRecord.IsNull(), "LocalDNSRecord should be null when disabled")
	})

	t.Run("fixed_ap_enabled true with MAC", func(t *testing.T) {
		c := &unifi.Client{
			ID:             "client-ap1",
			MAC:            "aa:bb:cc:dd:ee:ff",
			FixedApMAC:     "11:22:33:44:55:66",
			FixedApEnabled: true,
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.Equal(t, "11:22:33:44:55:66", model.FixedApMAC.ValueString())
	})

	t.Run("fixed_ap_enabled false with stale MAC", func(t *testing.T) {
		c := &unifi.Client{
			ID:             "client-ap2",
			MAC:            "aa:bb:cc:dd:ee:ff",
			FixedApMAC:     "11:22:33:44:55:66",
			FixedApEnabled: false,
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.True(t, model.FixedApMAC.IsNull(), "FixedApMAC should be null when disabled")
	})

	t.Run("fixed_ap_enabled true with empty MAC", func(t *testing.T) {
		c := &unifi.Client{
			ID:             "client-ap3",
			MAC:            "aa:bb:cc:dd:ee:ff",
			FixedApEnabled: true,
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.True(t, model.FixedApMAC.IsNull(), "FixedApMAC should be null when MAC is empty")
	})

	t.Run("blocked nil", func(t *testing.T) {
		c := &unifi.Client{
			ID:      "client-bbb",
			MAC:     "aa:bb:cc:dd:ee:ff",
			Blocked: nil,
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.False(t, model.Blocked.ValueBool(), "Blocked should be false when nil")
	})

	t.Run("blocked false", func(t *testing.T) {
		blocked := false
		c := &unifi.Client{
			ID:      "client-ccc",
			MAC:     "aa:bb:cc:dd:ee:ff",
			Blocked: &blocked,
		}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.False(t, model.Blocked.IsNull(), "Blocked should not be null when explicitly false")
		assert.False(t, model.Blocked.ValueBool(), "Blocked should be false")
	})
}

// TestClientDeviceNoteRoundTrip covers the note attribute's optional+computed
// semantics. Before that change a controller-side note that the configuration
// did not set produced "provider produced inconsistent result after apply":
// applyPlanToState forced state.Note to null, then apiToModel overwrote it with
// the controller's value, and unlike client_group_ids / network_id /
// device_type_id the Update path never restored the planned value.
func TestClientDeviceNoteRoundTrip(t *testing.T) {
	r := &clientDeviceResource{}

	t.Run("apiToModel adopts a note the model never set", func(t *testing.T) {
		c := &unifi.Client{ID: "c1", MAC: "aa:bb:cc:dd:ee:ff", Note: "Ethernet"}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.Equal(t, "Ethernet", model.Note.ValueString())
	})

	t.Run("apiToModel maps an absent note to null, not empty string", func(t *testing.T) {
		c := &unifi.Client{ID: "c1", MAC: "aa:bb:cc:dd:ee:ff"}

		var model clientDeviceResourceModel
		r.apiToModel(c, &model, "default")

		assert.True(t, model.Note.IsNull())
	})

	t.Run("modelToAPI omits the note when the model has none", func(t *testing.T) {
		ctx := context.Background()
		m := &clientDeviceResourceModel{
			MAC:  types.StringValue("aa:bb:cc:dd:ee:ff"),
			Note: types.StringNull(),
		}

		c := r.modelToAPI(ctx, m)

		assert.Empty(t, c.Note, "an unset note must not be written back to the controller")
	})

	t.Run("applyPlanToState keeps prior state when the plan is unknown", func(t *testing.T) {
		// No note in config -> the framework plans unknown. The prior value has
		// to survive so apiToModel's hydration is not contradicted.
		plan := &clientDeviceResourceModel{Note: types.StringUnknown()}
		state := &clientDeviceResourceModel{Note: types.StringValue("Ethernet")}

		r.applyPlanToState(plan, state)

		assert.Equal(t, "Ethernet", state.Note.ValueString())
	})

	t.Run("applyPlanToState takes the planned note when it is known", func(t *testing.T) {
		plan := &clientDeviceResourceModel{Note: types.StringValue("new note")}
		state := &clientDeviceResourceModel{Note: types.StringValue("old note")}

		r.applyPlanToState(plan, state)

		assert.Equal(t, "new note", state.Note.ValueString())
	})

	t.Run("applyPlanToState propagates an explicitly null plan", func(t *testing.T) {
		// UseStateForUnknown only fires for unknown values. A genuinely null
		// plan (no prior state to borrow from) must not be turned into a value.
		plan := &clientDeviceResourceModel{Note: types.StringNull()}
		state := &clientDeviceResourceModel{Note: types.StringValue("stale")}

		r.applyPlanToState(plan, state)

		assert.True(t, state.Note.IsNull())
	})
}

// ---------------------------------------------------------------------------
// Acceptance tests — require TF_ACC=1 and a UniFi controller
// ---------------------------------------------------------------------------

// testAccRawClient builds a provider Client straight from the environment so a
// test can mutate the controller outside Terraform's knowledge. Used to set up
// pre-existing state that no Terraform configuration ever created.
func testAccRawClient(t *testing.T) *Client {
	t.Helper()

	cfg := ClientConfigFromEnv()
	c, err := NewClient(context.Background(), cfg)
	require.NoError(t, err, "building a raw UniFi client from the environment")

	return c
}

func TestAccClientDevice_basic(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-basic"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "mac", mac),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-basic"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "site", "default"),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "id"),
				),
			},
		},
	})
}

func TestAccClientDevice_note(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-note"
  note = "This is a test note"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-note"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "note", "This is a test note"),
				),
			},
			{
				// A note set through Terraform must survive an import round-trip.
				ResourceName:      "terrifi_client_device.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccClientDevice_noteRemovedFromConfig removes note from the configuration
// after it was set. Because note is computed, the controller's value is adopted
// rather than cleared, and the plan settles empty. Before the optional+computed
// change this failed the second step with "provider produced inconsistent
// result after apply".
func TestAccClientDevice_noteRemovedFromConfig(t *testing.T) {
	mac := randomMAC()

	withNote := fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-note-removed"
  note = "tfacc-note-v1"
}
`, mac)

	withoutNote := fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-note-removed"
}
`, mac)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: withNote,
				Check: resource.TestCheckResourceAttr(
					"terrifi_client_device.test", "note", "tfacc-note-v1"),
			},
			{
				Config: withoutNote,
				Check: resource.TestCheckResourceAttr(
					"terrifi_client_device.test", "note", "tfacc-note-v1"),
			},
			{
				// And the adopted value must be stable, not a perpetual diff.
				Config:   withoutNote,
				PlanOnly: true,
			},
		},
	})
}

// TestAccClientDevice_noteSetOutsideTerraform is the real-world shape of the
// bug: a note that arrived through the UI on a client whose configuration never
// mentioned one. The note is written with a raw client so Terraform genuinely
// does not know about it until the next refresh.
func TestAccClientDevice_noteSetOutsideTerraform(t *testing.T) {
	mac := randomMAC()
	var clientID string

	config := fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-note-external"
}
`, mac)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "note"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["terrifi_client_device.test"]
						if !ok {
							return fmt.Errorf("terrifi_client_device.test missing from state")
						}
						clientID = rs.Primary.Attributes["id"]
						return nil
					},
				),
			},
			{
				PreConfig: func() {
					ctx := context.Background()
					c := testAccRawClient(t)
					site := c.SiteOrDefault(types.StringNull())

					d, err := c.GetClientDevice(ctx, site, clientID)
					require.NoError(t, err, "reading the client back for the out-of-band write")

					d.Note = "added-in-the-ui"
					_, err = c.UpdateClientDevice(ctx, site, d)
					require.NoError(t, err, "writing the note outside Terraform")
				},
				Config: config,
				Check: resource.TestCheckResourceAttr(
					"terrifi_client_device.test", "note", "added-in-the-ui"),
			},
		},
	})
}

// TestAccClientDevice_noteEmptyRejected guards the length validator. The
// provider omits an empty note from the request body, so it would read back
// as null and contradict a planned "" — the same inconsistency in a new
// disguise. Rejecting it at validate time is cheaper than failing after apply.
func TestAccClientDevice_noteEmptyRejected(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-note-empty"
  note = ""
}
`, mac),
				ExpectError: regexp.MustCompile(`(?s)note.*at least 1`),
			},
		},
	})
}

func TestAccClientDevice_fixedIP(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-fixip-%s", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.0.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.0.6"
  dhcp_stop    = "10.%d.0.254"
}

resource "terrifi_client_device" "test" {
  mac        = %q
  name       = "tfacc-fixedip"
  fixed_ip   = "10.%d.0.100"
  network_id = terrifi_network.test.id
}
`, netName, vlan, third, third, third, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.0.100", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_localDNSRecord(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-dns-%s", randomSuffix())
	dnsName := fmt.Sprintf("tfacc-dns-%s.local", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.4.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.4.6"
  dhcp_stop    = "10.%d.4.254"
}

resource "terrifi_client_device" "test" {
  mac              = %q
  name             = "tfacc-dns"
  fixed_ip         = "10.%d.4.100"
  network_id       = terrifi_network.test.id
  local_dns_record = %q
}
`, netName, vlan, third, third, third, mac, third, dnsName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "local_dns_record", dnsName),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.4.100", third)),
				),
			},
		},
	})
}

func TestAccClientDevice_networkOverride(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-override-%s", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_network" "override" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.1.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.1.6"
  dhcp_stop    = "10.%d.1.254"
}

resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-override"
  network_override_id = terrifi_network.override.id
}
`, netName, vlan, third, third, third, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_networkOverrideWithFixedIP(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-ovfip-%s", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	netConfig := fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.6.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.6.6"
  dhcp_stop    = "10.%d.6.254"
}
`, netName, vlan, third, third, third)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with both fixed_ip + network_id and network_override_id
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-ovfip"
  fixed_ip            = "10.%d.6.42"
  network_id          = terrifi_network.test.id
  network_override_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.6.42", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
				),
			},
			// Step 2: Remove network_override_id, keep fixed_ip
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac        = %q
  name       = "tfacc-ovfip"
  fixed_ip   = "10.%d.6.42"
  network_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.6.42", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_override_id"),
				),
			},
			// Step 3: Add network_override_id back
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-ovfip"
  fixed_ip            = "10.%d.6.42"
  network_id          = terrifi_network.test.id
  network_override_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.6.42", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_networkOverrideOnly(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-ovonly-%s", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	netConfig := fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.7.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.7.6"
  dhcp_stop    = "10.%d.7.254"
}
`, netName, vlan, third, third, third)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with only network_override_id (no fixed_ip)
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-ovonly"
  network_override_id = terrifi_network.test.id
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "fixed_ip"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_id"),
				),
			},
			// Step 2: Add fixed_ip + network_id while keeping override
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-ovonly"
  fixed_ip            = "10.%d.7.50"
  network_id          = terrifi_network.test.id
  network_override_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.7.50", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
				),
			},
			// Step 3: Remove fixed_ip + network_id, keep only override
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-ovonly"
  network_override_id = terrifi_network.test.id
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "fixed_ip"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_fixedIPWithNetworkOverride(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-fipovr-%s", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.8.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.8.6"
  dhcp_stop    = "10.%d.8.254"
}

resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-fixedip-override"
  fixed_ip            = "10.%d.8.100"
  network_override_id = terrifi_network.test.id
}
`, netName, vlan, third, third, third, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.8.100", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_updateFixedIPNetworkToOverride(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-fipswitch-%s", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	netConfig := fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.9.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.9.6"
  dhcp_stop    = "10.%d.9.254"
}
`, netName, vlan, third, third, third)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: fixed_ip + network_id
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac        = %q
  name       = "tfacc-fipswitch"
  fixed_ip   = "10.%d.9.100"
  network_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.9.100", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_override_id"),
				),
			},
			// Step 2: switch to fixed_ip + network_override_id (drop network_id)
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac                 = %q
  name                = "tfacc-fipswitch"
  fixed_ip            = "10.%d.9.100"
  network_override_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.9.100", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_override_id"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_id"),
				),
			},
			// Step 3: switch back to fixed_ip + network_id
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac        = %q
  name       = "tfacc-fipswitch"
  fixed_ip   = "10.%d.9.100"
  network_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.9.100", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_override_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_blocked(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac     = %q
  name    = "tfacc-blocked"
  blocked = true
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "true"),
				),
			},
		},
	})
}

func TestAccClientDevice_allFields(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-all-%s", randomSuffix())
	dnsName := fmt.Sprintf("tfacc-all-%s.local", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.2.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.2.6"
  dhcp_stop    = "10.%d.2.254"
}

resource "terrifi_client_device" "test" {
  mac              = %q
  name             = "tfacc-all"
  note             = "Full test"
  fixed_ip         = "10.%d.2.42"
  network_id       = terrifi_network.test.id
  local_dns_record = %q
  blocked          = true
}
`, netName, vlan, third, third, third, mac, third, dnsName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "mac", mac),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-all"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "note", "Full test"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.2.42", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "local_dns_record", dnsName),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "true"),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "id"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "site", "default"),
				),
			},
		},
	})
}

func TestAccClientDevice_updateName(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-name-v1"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-name-v1"),
				),
			},
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-name-v2"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-name-v2"),
				),
			},
		},
	})
}

func TestAccClientDevice_updateAddRemoveFixedIP(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-arfip-%s", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	netConfig := fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.3.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.3.6"
  dhcp_stop    = "10.%d.3.254"
}
`, netName, vlan, third, third, third)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: no fixed IP
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-fixip-toggle"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "fixed_ip"),
				),
			},
			// Step 2: add fixed IP
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac        = %q
  name       = "tfacc-fixip-toggle"
  fixed_ip   = "10.%d.3.50"
  network_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fmt.Sprintf("10.%d.3.50", third)),
					resource.TestCheckResourceAttrSet("terrifi_client_device.test", "network_id"),
				),
			},
			// Step 3: remove fixed IP
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-fixip-toggle"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "fixed_ip"),
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "network_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_updateAddRemoveLocalDNS(t *testing.T) {
	mac := randomMAC()
	netName := fmt.Sprintf("tfacc-ardns-%s", randomSuffix())
	dnsName := fmt.Sprintf("tfacc-toggle-%s.local", randomSuffix())
	vlan := randomVLAN()
	third := vlan % 256
	netConfig := fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.5.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.5.6"
  dhcp_stop    = "10.%d.5.254"
}
`, netName, vlan, third, third, third)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: fixed IP only, no DNS record
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac        = %q
  name       = "tfacc-dns-toggle"
  fixed_ip   = "10.%d.5.50"
  network_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "local_dns_record"),
				),
			},
			// Step 2: add DNS record (fixed IP still present — required by controller)
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac              = %q
  name             = "tfacc-dns-toggle"
  fixed_ip         = "10.%d.5.50"
  network_id       = terrifi_network.test.id
  local_dns_record = %q
}
`, mac, third, dnsName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "local_dns_record", dnsName),
				),
			},
			// Step 3: remove DNS record (keep fixed IP)
			{
				Config: netConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac        = %q
  name       = "tfacc-dns-toggle"
  fixed_ip   = "10.%d.5.50"
  network_id = terrifi_network.test.id
}
`, mac, third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "local_dns_record"),
				),
			},
		},
	})
}

func TestAccClientDevice_updateBlockUnblock(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: blocked
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac     = %q
  name    = "tfacc-block-toggle"
  blocked = true
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "true"),
				),
			},
			// Step 2: explicitly unblock with blocked = false
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac     = %q
  name    = "tfacc-block-toggle"
  blocked = false
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "false"),
				),
			},
		},
	})
}

func TestAccClientDevice_blockedAddRemove(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with blocked = true
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac     = %q
  name    = "tfacc-blocked-ar"
  blocked = true
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "true"),
				),
			},
			// Step 2: Update to blocked = false
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac     = %q
  name    = "tfacc-blocked-ar"
  blocked = false
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "false"),
				),
			},
			// Step 3: Remove blocked from config entirely — should default to false, no diff
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-blocked-ar"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "false"),
				),
			},
			// Step 4: Add blocked = true back
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac     = %q
  name    = "tfacc-blocked-ar"
  blocked = true
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "true"),
				),
			},
		},
	})
}

func TestAccClientDevice_blockedDefaultFalse(t *testing.T) {
	mac := randomMAC()
	config := fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-blocked-default"
}
`, mac)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create without blocked — should default to false
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "blocked", "false"),
				),
			},
			// Step 2: Same config again — should produce no diff
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccClientDevice_import(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-import"
}
`, mac),
			},
			{
				ResourceName:      "terrifi_client_device.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccClientDevice_importSiteID(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-import-site"
}
`, mac),
			},
			{
				ResourceName:      "terrifi_client_device.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources["terrifi_client_device.test"]
					if rs == nil {
						return "", fmt.Errorf("resource not found in state")
					}
					return fmt.Sprintf("%s:%s", rs.Primary.Attributes["site"], rs.Primary.Attributes["id"]), nil
				},
			},
		},
	})
}

func TestAccClientDevice_idempotent(t *testing.T) {
	mac := randomMAC()
	config := fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-idempotent"
}
`, mac)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-idempotent"),
				),
			},
			{
				// Apply the same config again — should produce no diff.
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccClientDevice_clientGroupIDs(t *testing.T) {
	mac := randomMAC()
	groupName1 := fmt.Sprintf("tfacc-grp1-%s", randomSuffix())
	groupName2 := fmt.Sprintf("tfacc-grp2-%s", randomSuffix())
	groupConfig := fmt.Sprintf(`
resource "terrifi_client_group" "grp1" {
  name = %q
}

resource "terrifi_client_group" "grp2" {
  name = %q
}
`, groupName1, groupName2)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with one client group
			{
				Config: groupConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac              = %q
  name             = "tfacc-clientgroups"
  client_group_ids = [terrifi_client_group.grp1.id]
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "client_group_ids.#", "1"),
				),
			},
			// Step 2: Add a second client group
			{
				Config: groupConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac              = %q
  name             = "tfacc-clientgroups"
  client_group_ids = [terrifi_client_group.grp1.id, terrifi_client_group.grp2.id]
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "client_group_ids.#", "2"),
				),
			},
			// Step 3: Remove the first group, keeping only the second
			{
				Config: groupConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac              = %q
  name             = "tfacc-clientgroups"
  client_group_ids = [terrifi_client_group.grp2.id]
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "client_group_ids.#", "1"),
				),
			},
			// Step 4: Remove all groups
			{
				Config: groupConfig + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-clientgroups"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "client_group_ids"),
				),
			},
		},
	})
}

func TestAccClientDevice_clientGroupIDs_idempotent(t *testing.T) {
	mac := randomMAC()
	groupName := fmt.Sprintf("tfacc-grpidem-%s", randomSuffix())
	config := fmt.Sprintf(`
resource "terrifi_client_group" "test" {
  name = %q
}

resource "terrifi_client_device" "test" {
  mac              = %q
  name             = "tfacc-grp-idempotent"
  client_group_ids = [terrifi_client_group.test.id]
}
`, groupName, mac)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "client_group_ids.#", "1"),
				),
			},
			{
				// Apply the same config again — should produce no diff.
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccClientDevice_deviceTypeID(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype"
  device_type_id = 1084
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-devtype"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1084"),
				),
			},
		},
	})
}

func TestAccClientDevice_deviceTypeIDChange(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Set device_type_id
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype-v1"
  device_type_id = 1084
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1084"),
				),
			},
			// Step 2: Change device_type_id and name
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype-v2"
  device_type_id = 1
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1"),
				),
			},
			// Step 3: Remove device_type_id
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-devtype-v3"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "device_type_id"),
				),
			},
		},
	})
}

// TestAccClientDevice_deviceTypeIDOnlyChange tests changing only device_type_id
// without changing any other field. This triggers a no-op PUT to rest/user
// (device_type_id is managed via a separate v2 API), which the controller may
// respond to with an empty data array.
func TestAccClientDevice_deviceTypeIDOnlyChange(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with device_type_id
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype-only"
  device_type_id = 1084
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1084"),
				),
			},
			// Step 2: Change only device_type_id — no other field changes
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype-only"
  device_type_id = 1
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1"),
				),
			},
			// Step 3: Change device_type_id again — still no other field changes
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype-only"
  device_type_id = 1902
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1902"),
				),
			},
		},
	})
}

// TestAccClientDevice_deviceTypeIDOnlyRemove tests removing device_type_id
// without changing any other field.
func TestAccClientDevice_deviceTypeIDOnlyRemove(t *testing.T) {
	mac := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with device_type_id
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype-remove"
  device_type_id = 1084
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1084"),
				),
			},
			// Step 2: Remove device_type_id — no other field changes
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-devtype-remove"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "device_type_id"),
				),
			},
		},
	})
}

func TestAccClientDevice_deviceTypeIDIdempotent(t *testing.T) {
	mac := randomMAC()
	config := fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac            = %q
  name           = "tfacc-devtype-idempotent"
  device_type_id = 1084
}
`, mac)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "device_type_id", "1084"),
				),
			},
			{
				// Apply the same config again — should produce no diff.
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccClientDevice_fixedApMAC(t *testing.T) {
	mac := randomMAC()
	apMAC := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac          = %q
  name         = "tfacc-fixedap"
  fixed_ap_mac = %q
}
`, mac, apMAC),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-fixedap"),
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ap_mac", apMAC),
				),
			},
		},
	})
}

func TestAccClientDevice_fixedApMACAddRemove(t *testing.T) {
	mac := randomMAC()
	apMAC := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create without fixed_ap_mac
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-fixedap-toggle"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "fixed_ap_mac"),
				),
			},
			// Step 2: Add fixed_ap_mac
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac          = %q
  name         = "tfacc-fixedap-toggle"
  fixed_ap_mac = %q
}
`, mac, apMAC),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ap_mac", apMAC),
				),
			},
			// Step 3: Remove fixed_ap_mac
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-fixedap-toggle"
}
`, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_client_device.test", "fixed_ap_mac"),
				),
			},
		},
	})
}

func TestAccClientDevice_fixedApMACChange(t *testing.T) {
	mac := randomMAC()
	apMAC1 := randomMAC()
	apMAC2 := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with first AP MAC
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac          = %q
  name         = "tfacc-fixedap-change"
  fixed_ap_mac = %q
}
`, mac, apMAC1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ap_mac", apMAC1),
				),
			},
			// Step 2: Change to a different AP MAC
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac          = %q
  name         = "tfacc-fixedap-change"
  fixed_ap_mac = %q
}
`, mac, apMAC2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ap_mac", apMAC2),
				),
			},
		},
	})
}

func TestAccClientDevice_fixedApMACIdempotent(t *testing.T) {
	mac := randomMAC()
	apMAC := randomMAC()
	config := fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac          = %q
  name         = "tfacc-fixedap-idempotent"
  fixed_ap_mac = %q
}
`, mac, apMAC)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ap_mac", apMAC),
				),
			},
			{
				// Apply the same config again — should produce no diff.
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccClientDevice_fixedApMACImport(t *testing.T) {
	mac := randomMAC()
	apMAC := randomMAC()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac          = %q
  name         = "tfacc-fixedap-import"
  fixed_ap_mac = %q
}
`, mac, apMAC),
			},
			{
				ResourceName:      "terrifi_client_device.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// Persist the second import to exercise refresh and update using imported state.
func TestAccClientDevice_importByMAC(t *testing.T) {
	for _, withSite := range []bool{false, true} {
		t.Run(fmt.Sprintf("site=%t", withSite), func(t *testing.T) {
			mac, otherMAC := randomMAC(), randomMAC()
			vlan := randomVLAN()
			fixedIP := fmt.Sprintf("10.%d.%d.100", vlan/256, vlan%256)
			network := fmt.Sprintf(`
resource "terrifi_network" "test" {
 name = %q
 purpose = "corporate"
 vlan_id = %d
 subnet = "10.%d.%d.1/24"
 dhcp_enabled = true
 dhcp_start = "10.%d.%d.6"
 dhcp_stop = "10.%d.%d.254"
}
`, "tfacc-import-mac-"+randomSuffix(), vlan, vlan/256, vlan%256, vlan/256, vlan%256, vlan/256, vlan%256)
			other := network + fmt.Sprintf(`
resource "terrifi_client_device" "other" {
 mac = %q
 name = "tfacc-import-other"
}
`, otherMAC)
			config := func(name string) string {
				return other + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
 mac = %q
 name = %q
 fixed_ip = %q
 network_id = terrifi_network.test.id
}
`, mac, name, fixedIP)
			}
			var originalID, importID string
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { preCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("tfacc-import-mac"), Check: func(s *terraform.State) error {
						rs := s.RootModule().Resources["terrifi_client_device.test"]
						originalID = rs.Primary.ID
						importID = strings.ToUpper(mac)
						if withSite {
							importID = rs.Primary.Attributes["site"] + ":" + importID
						}
						return nil
					}},
					{
						ResourceName:      "terrifi_client_device.test",
						ImportState:       true,
						ImportStateVerify: true,
						ImportStateIdFunc: func(_ *terraform.State) (string, error) { return importID, nil },
					},
					{Config: other + `
removed {
 from = terrifi_client_device.test
 lifecycle { destroy = false }
}
`},
					{
						Config:             config("tfacc-import-mac"),
						ResourceName:       "terrifi_client_device.test",
						ImportState:        true,
						ImportStatePersist: true,
						ImportStateIdFunc:  func(_ *terraform.State) (string, error) { return importID, nil },
						ImportStateCheck: func(states []*terraform.InstanceState) error {
							for _, state := range states {
								if state.Attributes["mac"] == mac {
									if state.ID != originalID {
										return fmt.Errorf("imported ID = %q; want %q", state.ID, originalID)
									}
									return nil
								}
							}
							return fmt.Errorf("imported client %s not found", mac)
						},
					},
					{RefreshState: true, Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr("terrifi_client_device.test", "mac", mac),
						resource.TestCheckResourceAttr("terrifi_client_device.test", "fixed_ip", fixedIP),
						resource.TestCheckResourceAttrPair("terrifi_client_device.test", "network_id", "terrifi_network.test", "id"),
					)},
					{Config: config("tfacc-import-mac"), PlanOnly: true},
					{Config: config("tfacc-import-renamed"), Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr("terrifi_client_device.test", "name", "tfacc-import-renamed"),
						resource.TestCheckResourceAttr("terrifi_client_device.other", "name", "tfacc-import-other"),
						func(s *terraform.State) error {
							if got := s.RootModule().Resources["terrifi_client_device.test"].Primary.ID; got != originalID {
								return fmt.Errorf("client was replaced: %q; want %q", got, originalID)
							}
							return nil
						},
					)},
					{Config: config("tfacc-import-renamed"), PlanOnly: true},
				},
			})
		})
	}
}
