package provider

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Unit tests
// ---------------------------------------------------------------------------

// A policy created in the UniFi UI with an ICMP type and port lists, shaped
// like the v2 firewall-policies response.
const icmpPortsPolicyJSON = `{
	"_id": "pol-1",
	"name": "UI policy",
	"enabled": true,
	"action": "ALLOW",
	"ip_version": "BOTH",
	"protocol": "icmp",
	"icmp_typename": "ECHO_REQUEST",
	"icmp_v6_typename": "ANY",
	"connection_state_type": "ALL",
	"index": 10000,
	"source": {"zone_id": "zone-src", "matching_target": "ANY", "port_matching_type": "SPECIFIC", "port": "8000-8100"},
	"destination": {"zone_id": "zone-dst", "matching_target": "ANY", "port_matching_type": "SPECIFIC", "port": "80,443,32400"},
	"schedule": {"mode": "ALWAYS"}
}`

func icmpPortsPolicy(t *testing.T) *unifi.FirewallPolicyFull {
	t.Helper()
	var raw unifi.FirewallPolicyResponse
	require.NoError(t, json.Unmarshal([]byte(icmpPortsPolicyJSON), &raw))
	return &unifi.FirewallPolicyFull{FirewallPolicy: raw.ToPolicy(), RawSchedule: raw.Schedule}
}

func endpointPorts(t *testing.T, obj types.Object) []string {
	t.Helper()
	var ep firewallPolicyEndpointModel
	require.False(t, obj.As(t.Context(), &ep, basetypes.ObjectAsOptions{}).HasError())
	if ep.Ports.IsNull() {
		return nil
	}
	var ports []string
	require.False(t, ep.Ports.ElementsAs(t.Context(), &ports, false).HasError())
	return ports
}

func TestFirewallPolicyAPIToModelICMPAndPorts(t *testing.T) {
	r := &firewallPolicyResource{}
	var m firewallPolicyResourceModel
	r.apiToModel(icmpPortsPolicy(t), &m, "default")

	assert.Equal(t, types.StringValue("ECHO_REQUEST"), m.ICMPTypename)
	assert.Equal(t, types.StringValue("ANY"), m.ICMPV6Typename)
	assert.ElementsMatch(t, []string{"80", "443", "32400"}, endpointPorts(t, m.Destination))
	assert.ElementsMatch(t, []string{"8000-8100"}, endpointPorts(t, m.Source))

	var dst firewallPolicyEndpointModel
	require.False(t, m.Destination.As(t.Context(), &dst, basetypes.ObjectAsOptions{}).HasError())
	assert.True(t, dst.Port.IsNull())
	assert.Equal(t, "SPECIFIC", dst.PortMatchingType.ValueString())

	t.Run("missing ICMP types and single port", func(t *testing.T) {
		port := int64(443)
		var m firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: &unifi.FirewallPolicy{
			ID: "pol-2", Name: "p", Action: "ALLOW", Protocol: "tcp",
			Destination: &unifi.FirewallPolicyDestination{ZoneID: "z", PortMatchingType: "SPECIFIC", Port: &port},
		}}, &m, "default")
		assert.True(t, m.ICMPTypename.IsNull())
		assert.True(t, m.ICMPV6Typename.IsNull())
		assert.Nil(t, endpointPorts(t, m.Destination))
		var dst firewallPolicyEndpointModel
		require.False(t, m.Destination.As(t.Context(), &dst, basetypes.ObjectAsOptions{}).HasError())
		assert.Equal(t, int64(443), dst.Port.ValueInt64())
	})
}

func TestFirewallPolicyModelToAPIICMPAndPorts(t *testing.T) {
	r := &firewallPolicyResource{}
	var m firewallPolicyResourceModel
	r.apiToModel(icmpPortsPolicy(t), &m, "default")

	policy := r.modelToAPI(t.Context(), &m)
	assert.Equal(t, "ECHO_REQUEST", policy.ICMPTypename)
	assert.Equal(t, "ANY", policy.ICMPV6Typename)
	require.NotNil(t, policy.Destination)
	assert.ElementsMatch(t, []string{"80", "443", "32400"}, policy.Destination.Ports)
	assert.Nil(t, policy.Destination.Port)
	require.NotNil(t, policy.Source)
	assert.Equal(t, []string{"8000-8100"}, policy.Source.Ports)

	t.Run("unknown ICMP type is omitted", func(t *testing.T) {
		m := m
		m.ICMPTypename = types.StringUnknown()
		m.ICMPV6Typename = types.StringNull()
		policy := r.modelToAPI(t.Context(), &m)
		assert.Empty(t, policy.ICMPTypename)
		assert.Empty(t, policy.ICMPV6Typename)
	})
}

// An imported UI policy is updated for an unrelated attribute. The write must
// keep its ICMP type and port lists rather than widening the match.
func TestFirewallPolicyUnrelatedUpdatePreservesICMPAndPorts(t *testing.T) {
	r := &firewallPolicyResource{}
	var state firewallPolicyResourceModel
	r.apiToModel(icmpPortsPolicy(t), &state, "default")

	// The configuration carries the generated import attributes and changes the
	// description. Omitted ICMP types are planned from state by their plan
	// modifier, and an unchanged index is planned as unknown.
	plan := state
	plan.Description = types.StringValue("changed")
	plan.Index = types.Int64Unknown()

	r.applyPlanToState(&plan, &state)
	body := marshalFirewallPolicyRequest(t, r.modelToAPI(t.Context(), &state))

	assert.Equal(t, "changed", body["description"])
	assert.Equal(t, "ECHO_REQUEST", body["icmp_typename"])
	assert.Equal(t, "ANY", body["icmp_v6_typename"])
	dst := body["destination"].(map[string]any)
	assert.Equal(t, "SPECIFIC", dst["port_matching_type"])
	assert.ElementsMatch(t, []string{"80", "443", "32400"}, splitPorts(dst["port"]))
	src := body["source"].(map[string]any)
	assert.Equal(t, "SPECIFIC", src["port_matching_type"])
	assert.Equal(t, "8000-8100", src["port"])
}

func TestFirewallPolicyApplyPlanToStateICMP(t *testing.T) {
	r := &firewallPolicyResource{}

	t.Run("unknown plan value clears the state value", func(t *testing.T) {
		// The ICMP plan modifier leaves the value unknown when the protocol
		// changes, so the controller chooses the type for the new protocol.
		state := firewallPolicyResourceModel{ICMPTypename: types.StringValue("ECHO_REQUEST"), ICMPV6Typename: types.StringValue("ANY")}
		plan := firewallPolicyResourceModel{ICMPTypename: types.StringUnknown(), ICMPV6Typename: types.StringUnknown()}
		r.applyPlanToState(&plan, &state)
		assert.True(t, state.ICMPTypename.IsNull())
		assert.True(t, state.ICMPV6Typename.IsNull())
	})

	t.Run("known plan value replaces the state value", func(t *testing.T) {
		state := firewallPolicyResourceModel{ICMPTypename: types.StringValue("ECHO_REQUEST"), ICMPV6Typename: types.StringValue("ANY")}
		plan := firewallPolicyResourceModel{ICMPTypename: types.StringValue("ANY"), ICMPV6Typename: types.StringValue("ECHO_REQUEST")}
		r.applyPlanToState(&plan, &state)
		assert.Equal(t, "ANY", state.ICMPTypename.ValueString())
		assert.Equal(t, "ECHO_REQUEST", state.ICMPV6Typename.ValueString())
	})
}

func TestICMPTypenamePlanModifier(t *testing.T) {
	r := &firewallPolicyResource{}
	var schemaResp fwresource.SchemaResponse
	r.Schema(t.Context(), fwresource.SchemaRequest{}, &schemaResp)

	raw := func(t *testing.T, protocol types.String) tfsdk.State {
		t.Helper()
		s := tfsdk.State{Schema: schemaResp.Schema}
		m := firewallPolicyResourceModel{
			ID: types.StringValue("pol-1"), Site: types.StringValue("default"), Name: types.StringValue("p"),
			Enabled: types.BoolValue(true), Action: types.StringValue("ALLOW"), IPVersion: types.StringValue("BOTH"),
			Protocol: protocol, ConnectionStateType: types.StringValue("ALL"), ConnectionStates: types.SetNull(types.StringType),
			ICMPTypename: types.StringValue("ECHO_REQUEST"), ICMPV6Typename: types.StringValue("ANY"),
			Index: types.Int64Value(1), Source: types.ObjectNull(endpointAttrTypes), Destination: types.ObjectNull(endpointAttrTypes),
			Schedule: types.ObjectNull(scheduleAttrTypes),
		}
		require.False(t, s.Set(t.Context(), &m).HasError())
		return s
	}

	for _, attrName := range []string{"icmp_typename", "icmp_v6_typename"} {
		mod := schemaResp.Schema.Attributes[attrName].(interface {
			StringPlanModifiers() []planmodifier.String
		}).StringPlanModifiers()
		require.Len(t, mod, 1, attrName)

		for _, tc := range []struct {
			name          string
			stateProtocol types.String
			planProtocol  types.String
			planValue     types.String
			stateValue    types.String
			configValue   types.String
			want          types.String
		}{
			{name: "unchanged protocol keeps state", stateProtocol: types.StringValue("icmp"), planProtocol: types.StringValue("icmp"), planValue: types.StringUnknown(), stateValue: types.StringValue("ECHO_REQUEST"), configValue: types.StringNull(), want: types.StringValue("ECHO_REQUEST")},
			{name: "changed protocol stays unknown", stateProtocol: types.StringValue("icmp"), planProtocol: types.StringValue("tcp"), planValue: types.StringUnknown(), stateValue: types.StringValue("ECHO_REQUEST"), configValue: types.StringNull(), want: types.StringUnknown()},
			{name: "unknown protocol stays unknown", stateProtocol: types.StringValue("icmp"), planProtocol: types.StringUnknown(), planValue: types.StringUnknown(), stateValue: types.StringValue("ECHO_REQUEST"), configValue: types.StringNull(), want: types.StringUnknown()},
			{name: "configured value is kept", stateProtocol: types.StringValue("icmp"), planProtocol: types.StringValue("icmp"), planValue: types.StringValue("ANY"), stateValue: types.StringValue("ECHO_REQUEST"), configValue: types.StringValue("ANY"), want: types.StringValue("ANY")},
			{name: "create stays unknown", stateProtocol: types.StringValue("icmp"), planProtocol: types.StringValue("icmp"), planValue: types.StringUnknown(), stateValue: types.StringNull(), configValue: types.StringNull(), want: types.StringUnknown()},
			// An expression that resolves during apply stays unknown, so the
			// plan is not replaced by the prior type and then contradicted.
			{name: "configured unknown stays unknown", stateProtocol: types.StringValue("icmp"), planProtocol: types.StringValue("icmp"), planValue: types.StringUnknown(), stateValue: types.StringValue("ECHO_REQUEST"), configValue: types.StringUnknown(), want: types.StringUnknown()},
		} {
			t.Run(fmt.Sprintf("%s/%s", attrName, tc.name), func(t *testing.T) {
				state := raw(t, tc.stateProtocol)
				plan := raw(t, tc.planProtocol)
				req := planmodifier.StringRequest{
					Path:        path.Root(attrName),
					PlanValue:   tc.planValue,
					StateValue:  tc.stateValue,
					ConfigValue: tc.configValue,
					Plan:        tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw},
					State:       state,
				}
				if tc.stateValue.IsNull() {
					req.State = tfsdk.State{Schema: schemaResp.Schema, Raw: state.Raw.Copy()}
				}
				resp := planmodifier.StringResponse{PlanValue: req.PlanValue}
				mod[0].PlanModifyString(t.Context(), req, &resp)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.Equal(t, tc.want, resp.PlanValue)
			})
		}
	}
}

func TestFirewallPolicyPortsValidator(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ports   []string
		wantErr bool
	}{
		{"list", []string{"80", "443"}, false},
		{"range", []string{"8000-8100"}, false},
		{"list with range", []string{"53", "8000-8100"}, false},
		{"single port range", []string{"80-80"}, false},
		{"bounds", []string{"1", "65535"}, false},
		{"single port", []string{"443"}, true},
		{"zero", []string{"0", "80"}, true},
		{"too large", []string{"80", "65536"}, true},
		{"reversed range", []string{"8100-8000"}, true},
		{"name", []string{"http", "80"}, true},
		{"spaces", []string{" 80", "443"}, true},
		{"comma inside an entry", []string{"80,443"}, true},
		{"leading zero", []string{"080", "443"}, true},
		{"empty", []string{"", "80"}, true},
		{"open range", []string{"8000-"}, true},
		{"empty set", []string{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vals := make([]attr.Value, len(tc.ports))
			for i, p := range tc.ports {
				vals[i] = types.StringValue(p)
			}
			req := validator.SetRequest{Path: path.Root("destination").AtName("ports"), ConfigValue: types.SetValueMust(types.StringType, vals)}
			var resp validator.SetResponse
			firewallPolicyPortsValidator{}.ValidateSet(t.Context(), req, &resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}

	t.Run("null and unknown are skipped", func(t *testing.T) {
		for _, v := range []types.Set{types.SetNull(types.StringType), types.SetUnknown(types.StringType)} {
			var resp validator.SetResponse
			firewallPolicyPortsValidator{}.ValidateSet(t.Context(), validator.SetRequest{ConfigValue: v}, &resp)
			assert.False(t, resp.Diagnostics.HasError())
		}
	})

	// A null entry would be dropped from the request, so it fails the plan
	// instead of arriving without the ports that were configured beside it.
	t.Run("null entry is rejected", func(t *testing.T) {
		set := types.SetValueMust(types.StringType, []attr.Value{
			types.StringNull(), types.StringValue("80"), types.StringValue("443"),
		})
		var resp validator.SetResponse
		firewallPolicyPortsValidator{}.ValidateSet(t.Context(), validator.SetRequest{Path: path.Root("destination").AtName("ports"), ConfigValue: set}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Detail(), "cannot be null")
	})
}

func TestFirewallPolicyValidateConfigPorts(t *testing.T) {
	r := &firewallPolicyResource{}
	var schemaResp fwresource.SchemaResponse
	r.Schema(t.Context(), fwresource.SchemaRequest{}, &schemaResp)

	config := func(t *testing.T, destination *unifi.FirewallPolicySource) tfsdk.Config {
		t.Helper()
		var m firewallPolicyResourceModel
		r.apiToModel(icmpPortsPolicy(t), &m, "default")
		m.Destination = endpointAPIToModel(destination)
		// A plan carries the same raw document as a configuration, and unlike
		// tfsdk.Config it can be built from a model.
		plan := tfsdk.Plan{Schema: schemaResp.Schema}
		require.False(t, plan.Set(t.Context(), &m).HasError())
		return tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw}
	}

	for _, tc := range []struct {
		name            string
		destination     *unifi.FirewallPolicySource
		wantErr         bool
		wantErrContains string
	}{
		{
			name:        "ports with SPECIFIC",
			destination: &unifi.FirewallPolicySource{ZoneID: "z", PortMatchingType: "SPECIFIC", Ports: []string{"80", "443"}},
		},
		{
			name:            "ports without a matching type",
			destination:     &unifi.FirewallPolicySource{ZoneID: "z", Ports: []string{"80", "443"}},
			wantErr:         true,
			wantErrContains: "Set port_matching_type to SPECIFIC in the destination block",
		},
		{
			name:            "ports with ANY",
			destination:     &unifi.FirewallPolicySource{ZoneID: "z", PortMatchingType: "ANY", Ports: []string{"80", "443"}},
			wantErr:         true,
			wantErrContains: "Set port_matching_type to SPECIFIC in the destination block",
		},
		{
			name:        "single port without a matching type",
			destination: &unifi.FirewallPolicySource{ZoneID: "z", Port: new(int64)},
		},
		{
			name:        "no ports",
			destination: &unifi.FirewallPolicySource{ZoneID: "z"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp fwresource.ValidateConfigResponse
			r.ValidateConfig(t.Context(), fwresource.ValidateConfigRequest{Config: config(t, tc.destination)}, &resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.wantErrContains != "" {
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantErrContains)
			}
		})
	}

	t.Run("destroy plan has no configuration", func(t *testing.T) {
		var resp fwresource.ValidateConfigResponse
		r.ValidateConfig(t.Context(), fwresource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schemaResp.Schema}}, &resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
}

func marshalFirewallPolicyRequest(t *testing.T, p *unifi.FirewallPolicy) map[string]any {
	t.Helper()
	b, err := json.Marshal(unifi.BuildFirewallPolicyCreateRequest(p, nil))
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(b, &body))
	return body
}

func splitPorts(v any) []string {
	s, _ := v.(string)
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Acceptance tests
// ---------------------------------------------------------------------------

func TestAccFirewallPolicy_icmpTypename(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-icmpt-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-icmpt-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-icmpt-%s", randomSuffix())
	zones := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	config := func(description, extra string) string {
		return zones + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name        = %q
  description = %q
  action      = "ALLOW"
  ip_version  = "IPV4"
  protocol    = "icmp"
%s
  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName, description, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with a specific ICMP type.
			{
				Config: config("one", `  icmp_typename = "ECHO_REQUEST"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "icmp_typename", "ECHO_REQUEST"),
				),
			},
			// Omitting the attribute on an unrelated update keeps the type.
			{
				Config: config("two", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("terrifi_firewall_policy.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "description", "two"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "icmp_typename", "ECHO_REQUEST"),
				),
			},
			// Change the type.
			{
				Config: config("two", `  icmp_typename = "ECHO_REPLY"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "icmp_typename", "ECHO_REPLY"),
				),
			},
			// Match every ICMP type again.
			{
				Config: config("two", `  icmp_typename = "ANY"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "icmp_typename", "ANY"),
				),
			},
			{
				ResourceName:      "terrifi_firewall_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccFirewallPolicy_icmpV6Typename(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-icmp6t-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-icmp6t-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-icmp6t-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name             = %q
  action           = "ALLOW"
  ip_version       = "IPV6"
  protocol         = "icmpv6"
  icmp_v6_typename = "ECHO_REQUEST"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "icmp_v6_typename", "ECHO_REQUEST"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_ports(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-ports-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-ports-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-ports-%s", randomSuffix())
	zones := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	config := func(description, sourcePorts, destinationPorts string) string {
		return zones + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name        = %q
  description = %q
  action      = "ALLOW"
  protocol    = "tcp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
%s
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
%s
  }
}
`, policyName, description, sourcePorts, destinationPorts)
	}
	const list = `    port_matching_type = "SPECIFIC"
    ports              = ["80", "443", "32400"]`
	const listWithRange = `    port_matching_type = "SPECIFIC"
    ports              = ["443", "8000-8100"]`
	const sourceRange = `    port_matching_type = "SPECIFIC"
    ports              = ["1024-65535"]`
	const single = `    port_matching_type = "SPECIFIC"
    port               = 443`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with a destination port list.
			{
				Config: config("one", "", list),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.ports.#", "3"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "destination.ports.*", "32400"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.port"),
				),
			},
			// An unrelated update keeps the list.
			{
				Config: config("two", "", list),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "description", "two"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.ports.#", "3"),
				),
			},
			// Mix a range into the list and add a source range.
			{
				Config: config("two", sourceRange, listWithRange),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.ports.#", "2"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "destination.ports.*", "8000-8100"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.ports.#", "1"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "source.ports.*", "1024-65535"),
				),
			},
			{
				ResourceName:      "terrifi_firewall_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Replace the list with a single numeric port.
			{
				Config: config("two", "", single),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port", "443"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.ports.#"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.ports.#"),
				),
			},
			// And back to a list.
			{
				Config: config("two", "", list),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.ports.#", "3"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.port"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_portsInvalid(t *testing.T) {
	config := func(destination string) string {
		return fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = "invalid"
  action = "ALLOW"

  source {
    zone_id = "zone"
  }

  destination {
    zone_id = "zone"
%s
  }
}
`, destination)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(`    ports = ["443"]`), ExpectError: regexp.MustCompile(`Use port for a single port`)},
			{Config: config(`    ports = ["80", "70000"]`), ExpectError: regexp.MustCompile(`Invalid Port`)},
			{Config: config(`    ports = ["80", "443"]
    port  = 22`), ExpectError: regexp.MustCompile(`Invalid Attribute Combination`)},
			{Config: config(`    ports         = ["80", "443"]
    port_group_id = "pg"`), ExpectError: regexp.MustCompile(`Invalid Attribute Combination`)},
			{Config: config(`    ports = ["80", "443"]`), ExpectError: regexp.MustCompile(`Set port_matching_type to SPECIFIC`)},
			{Config: config(`    port_matching_type = "ANY"
    ports              = ["80", "443"]`), ExpectError: regexp.MustCompile(`Set port_matching_type to SPECIFIC`)},
			{Config: config(`    port_matching_type = "SPECIFIC"
    ports              = []`), ExpectError: regexp.MustCompile(`must hold at least one port`)},
		},
	})
}

func TestAccFirewallPolicy_icmpTypenameInvalid(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "terrifi_firewall_policy" "test" {
  name          = "invalid"
  action        = "ALLOW"
  protocol      = "icmp"
  icmp_typename = "echo request"

  source {
    zone_id = "zone"
  }

  destination {
    zone_id = "zone"
  }
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Value Match`),
			},
		},
	})
}
