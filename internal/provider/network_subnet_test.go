package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// The controller rejects an empty ip_subnet (400 api.err.InvalidPayload), so a
// subnet cannot be cleared over the API. These tests cover the resulting
// optional+computed semantics: removing subnet from the configuration keeps the
// controller's value instead of planning a clear the controller cannot apply.

const testSubnet = "192.0.2.1/24"

// fakeSubnetController stores one corporate network and models the
// controller's handling of ip_subnet: an empty value is rejected.
type fakeSubnetController struct {
	mu      sync.Mutex
	network map[string]any
	puts    []map[string]any
	posts   []map[string]any
}

func newFakeSubnetController(t *testing.T, subnet *string) (*fakeSubnetController, *Client) {
	t.Helper()
	f := &fakeSubnetController{network: map[string]any{
		"_id": "net-1", "name": "n", "purpose": "corporate", "enabled": true,
		"networkgroup": "LAN", "dhcpd_enabled": false, "dhcpd_leasetime": 86400,
		"internet_access_enabled": true, "domain_name": "unmanaged.example",
	}}
	if subnet != nil {
		f.network["ip_subnet"] = *subnet
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, newTestClient(t, srv.URL, false)
}

func (f *fakeSubnetController) serve(w http.ResponseWriter, req *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(req.URL.Path, "/rest/networkconf") {
		http.Error(w, "unexpected path", http.StatusNotFound)
		return
	}
	if req.Method == http.MethodPut || req.Method == http.MethodPost {
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Method == http.MethodPut {
			f.puts = append(f.puts, body)
		} else {
			f.posts = append(f.posts, body)
		}
		if v, ok := body["ip_subnet"]; ok && v == "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "error", "msg": "api.err.InvalidPayload"}, "data": []any{}})
			return
		}
		for k, v := range body {
			f.network[k] = v
		}
		f.network["_id"] = "net-1"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": []any{f.network}})
}

func networkSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	(&networkResource{}).Schema(t.Context(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// planSubnet emulates how Terraform and the plugin framework plan the subnet
// attribute during an update: a configured value is taken as is; a null
// configuration plans null for an optional-only attribute, and unknown (then
// the attribute's plan modifiers) for an optional+computed one.
func planSubnet(t *testing.T, s schema.Schema, config, prior types.String) types.String {
	t.Helper()
	if !config.IsNull() {
		return config
	}
	attr := s.Attributes["subnet"].(schema.StringAttribute)
	if !attr.IsComputed() {
		return types.StringNull()
	}
	priorModel := corporateNetworkModel(prior)
	priorState := tfsdk.State{Schema: s}
	require.False(t, priorState.Set(t.Context(), &priorModel).HasError())
	planned := types.StringUnknown()
	for _, m := range attr.PlanModifiers {
		req := planmodifier.StringRequest{
			Path: path.Root("subnet"), State: priorState,
			ConfigValue: config, StateValue: prior, PlanValue: planned,
		}
		resp := &planmodifier.StringResponse{PlanValue: planned}
		m.PlanModifyString(t.Context(), req, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		planned = resp.PlanValue
	}
	return planned
}

func corporateNetworkModel(subnet types.String) networkResourceModel {
	return networkResourceModel{
		ID:                    types.StringValue("net-1"),
		Site:                  types.StringValue("default"),
		Name:                  types.StringValue("n"),
		Purpose:               types.StringValue("corporate"),
		VLANId:                types.Int64Null(),
		Subnet:                subnet,
		NetworkGroup:          types.StringValue("LAN"),
		DHCPEnabled:           types.BoolValue(false),
		DHCPStart:             types.StringNull(),
		DHCPStop:              types.StringNull(),
		DHCPLease:             types.Int64Value(86400),
		DHCPDns:               types.ListNull(types.StringType),
		InternetAccessEnabled: types.BoolValue(true),
	}
}

func runNetworkUpdate(t *testing.T, client *Client, s schema.Schema, prior, plan networkResourceModel) (resource.UpdateResponse, networkResourceModel) {
	t.Helper()
	state := tfsdk.State{Schema: s}
	require.False(t, state.Set(t.Context(), &prior).HasError())
	planned := tfsdk.State{Schema: s}
	require.False(t, planned.Set(t.Context(), &plan).HasError())

	r := &networkResource{client: client}
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: s}}
	r.Update(t.Context(), resource.UpdateRequest{
		State: state,
		Plan:  tfsdk.Plan{Schema: s, Raw: planned.Raw},
	}, &resp)
	var got networkResourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(t.Context(), &got).HasError())
	}
	return resp, got
}

func TestNetworkSubnetSchemaIsOptionalComputed(t *testing.T) {
	attr := networkSchema(t).Attributes["subnet"].(schema.StringAttribute)
	assert.True(t, attr.IsOptional())
	assert.True(t, attr.IsComputed(), "subnet cannot be cleared over the API, so omission must adopt the controller value")
	assert.Contains(t, attr.MarkdownDescription, "does not clear")
}

func TestNetworkSubnetOmissionPlansNoChange(t *testing.T) {
	s := networkSchema(t)
	planned := planSubnet(t, s, types.StringNull(), types.StringValue(testSubnet))
	assert.Equal(t, types.StringValue(testSubnet), planned, "removing subnet from the configuration must not plan a clear")
}

// Removing subnet and changing another attribute in the same apply must
// succeed, keep the controller's subnet, never send an empty ip_subnet, and
// produce state equal to the plan (no "inconsistent result after apply").
func TestNetworkSubnetRemovalUpdateIsConsistent(t *testing.T) {
	s := networkSchema(t)
	subnet := testSubnet
	fake, client := newFakeSubnetController(t, &subnet)

	prior := corporateNetworkModel(types.StringValue(testSubnet))
	plan := corporateNetworkModel(planSubnet(t, s, types.StringNull(), prior.Subnet))
	plan.Name = types.StringValue("renamed")

	resp, got := runNetworkUpdate(t, client, s, prior, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, plan.Subnet, got.Subnet, "applied subnet must match the planned subnet")
	assert.Equal(t, "renamed", got.Name.ValueString())
	require.Len(t, fake.puts, 1)
	assert.NotEqual(t, "", fake.puts[0]["ip_subnet"], "an empty ip_subnet is rejected by the controller")
	assert.Equal(t, testSubnet, fake.network["ip_subnet"], "the controller keeps its subnet")
	assert.Equal(t, "unmanaged.example", fake.network["domain_name"], "unmanaged settings are preserved")
}

// Changing the subnet to a new value is still written to the controller.
func TestNetworkSubnetChangeIsApplied(t *testing.T) {
	s := networkSchema(t)
	subnet := testSubnet
	fake, client := newFakeSubnetController(t, &subnet)

	prior := corporateNetworkModel(types.StringValue(testSubnet))
	plan := corporateNetworkModel(planSubnet(t, s, types.StringValue("198.51.100.1/24"), prior.Subnet))

	resp, got := runNetworkUpdate(t, client, s, prior, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "198.51.100.1/24", got.Subnet.ValueString())
	require.Len(t, fake.puts, 1)
	assert.Equal(t, "198.51.100.1/24", fake.puts[0]["ip_subnet"])
}

// A network whose controller record has no subnet keeps a null subnet when the
// configuration omits it.
func TestNetworkSubnetOmittedWithoutControllerValue(t *testing.T) {
	s := networkSchema(t)
	fake, client := newFakeSubnetController(t, nil)

	prior := corporateNetworkModel(types.StringNull())
	plan := corporateNetworkModel(planSubnet(t, s, types.StringNull(), prior.Subnet))
	plan.Name = types.StringValue("renamed")

	resp, got := runNetworkUpdate(t, client, s, prior, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.Subnet.IsNull())
	require.Len(t, fake.puts, 1)
	assert.NotContains(t, fake.puts[0], "ip_subnet")
}

// On create an omitted optional+computed subnet plans as unknown. It must not
// be sent as an empty ip_subnet, and state must be known after apply.
func TestNetworkSubnetUnknownOnCreate(t *testing.T) {
	s := networkSchema(t)
	fake, client := newFakeSubnetController(t, nil)

	plan := corporateNetworkModel(types.StringUnknown())
	plan.ID = types.StringUnknown()
	raw := tfsdk.State{Schema: s}
	require.False(t, raw.Set(t.Context(), &plan).HasError())

	r := &networkResource{client: client}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(t.Context(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raw.Raw}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.posts, 1)
	assert.NotContains(t, fake.posts[0], "ip_subnet", "an unknown subnet must not be sent")
	var got networkResourceModel
	require.False(t, resp.State.Get(t.Context(), &got).HasError())
	assert.False(t, got.Subnet.IsUnknown(), "subnet must be known after create")
}
