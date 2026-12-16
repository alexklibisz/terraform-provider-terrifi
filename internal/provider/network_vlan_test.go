package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// vlan_id is optional-only on main, but applyPlanToState skips null plan values,
// so removing vlan_id from configuration leaves the controller value in place
// and fails the apply with an inconsistent result. Omitting vlan_id must adopt
// the stored value, the same way subnet does.

const testVLAN = int64(42)

func planVLAN(t *testing.T, s schema.Schema, config, prior types.Int64) types.Int64 {
	t.Helper()
	if !config.IsNull() {
		return config
	}
	attr := s.Attributes["vlan_id"].(schema.Int64Attribute)
	if !attr.IsComputed() {
		return types.Int64Null()
	}
	priorModel := corporateNetworkModel(types.StringNull())
	priorModel.VLANId = prior
	priorState := tfsdk.State{Schema: s}
	require.False(t, priorState.Set(t.Context(), &priorModel).HasError())
	planned := types.Int64Unknown()
	for _, m := range attr.PlanModifiers {
		req := planmodifier.Int64Request{
			Path:        path.Root("vlan_id"),
			State:       priorState,
			ConfigValue: config,
			StateValue:  prior,
			PlanValue:   planned,
		}
		resp := &planmodifier.Int64Response{PlanValue: planned}
		m.PlanModifyInt64(t.Context(), req, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		planned = resp.PlanValue
	}
	return planned
}

func TestNetworkVLANIDSchemaIsOptionalComputed(t *testing.T) {
	attr := networkSchema(t).Attributes["vlan_id"].(schema.Int64Attribute)
	assert.True(t, attr.IsOptional())
	assert.True(t, attr.IsComputed(), "omission retains the controller value, so vlan_id must be computed")
	assert.Contains(t, attr.MarkdownDescription, "does not clear")
}

func TestNetworkVLANIDOmissionPlansNoChange(t *testing.T) {
	s := networkSchema(t)
	planned := planVLAN(t, s, types.Int64Null(), types.Int64Value(testVLAN))
	assert.Equal(t, types.Int64Value(testVLAN), planned, "removing vlan_id must not plan a clear")
}

func TestNetworkVLANIDRemovalUpdateIsConsistent(t *testing.T) {
	s := networkSchema(t)
	subnet := testSubnet
	fake, client := newFakeSubnetController(t, &subnet)
	fake.network["vlan"] = testVLAN
	fake.network["vlan_enabled"] = true

	prior := corporateNetworkModel(types.StringValue(testSubnet))
	prior.VLANId = types.Int64Value(testVLAN)
	plan := prior
	plan.VLANId = planVLAN(t, s, types.Int64Null(), prior.VLANId)
	plan.Name = types.StringValue("renamed")

	resp, got := runNetworkUpdate(t, client, s, prior, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, plan.VLANId, got.VLANId, "applied vlan_id must match the planned value")
	assert.Equal(t, "renamed", got.Name.ValueString())
	require.Len(t, fake.puts, 1)
	assert.Equal(t, float64(testVLAN), fake.puts[0]["vlan"], "the controller keeps its VLAN ID")
	assert.Equal(t, "unmanaged.example", fake.network["domain_name"], "unmanaged settings are preserved")
}

func TestNetworkVLANIDChangeIsApplied(t *testing.T) {
	s := networkSchema(t)
	subnet := testSubnet
	fake, client := newFakeSubnetController(t, &subnet)
	fake.network["vlan"] = testVLAN

	prior := corporateNetworkModel(types.StringValue(testSubnet))
	prior.VLANId = types.Int64Value(testVLAN)
	plan := prior
	plan.VLANId = planVLAN(t, s, types.Int64Value(43), prior.VLANId)

	resp, got := runNetworkUpdate(t, client, s, prior, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(43), got.VLANId.ValueInt64())
	require.Len(t, fake.puts, 1)
	assert.Equal(t, float64(43), fake.puts[0]["vlan"])
}

func TestNetworkVLANIDOmittedWithoutControllerValue(t *testing.T) {
	s := networkSchema(t)
	subnet := testSubnet
	fake, client := newFakeSubnetController(t, &subnet)

	prior := corporateNetworkModel(types.StringValue(testSubnet))
	prior.VLANId = types.Int64Null()
	plan := prior
	plan.VLANId = planVLAN(t, s, types.Int64Null(), prior.VLANId)
	plan.Name = types.StringValue("renamed")

	resp, got := runNetworkUpdate(t, client, s, prior, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.VLANId.IsNull())
	require.Len(t, fake.puts, 1)
	assert.NotContains(t, fake.puts[0], "vlan")
}

func TestNetworkVLANIDUnknownOnCreate(t *testing.T) {
	s := networkSchema(t)
	subnet := testSubnet
	fake, client := newFakeSubnetController(t, &subnet)

	plan := corporateNetworkModel(types.StringValue(testSubnet))
	plan.ID = types.StringUnknown()
	plan.VLANId = types.Int64Unknown()
	raw := tfsdk.State{Schema: s}
	require.False(t, raw.Set(t.Context(), &plan).HasError())

	r := &networkResource{client: client}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(t.Context(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raw.Raw}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.posts, 1)
	assert.NotContains(t, fake.posts[0], "vlan", "an unknown vlan_id must not be sent")
	var got networkResourceModel
	require.False(t, resp.State.Get(t.Context(), &got).HasError())
	assert.False(t, got.VLANId.IsUnknown(), "vlan_id must be known after create")
}
