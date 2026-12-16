package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Unit tests
// ---------------------------------------------------------------------------

// firewallPolicyPortEndpoint builds a source or destination object with the
// given port fields and every other optional endpoint attribute null.
func firewallPolicyPortEndpoint(matchingType types.String, port types.Int64, portGroupID types.String) types.Object {
	return types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
		"zone_id":              types.StringValue("zone"),
		"ips":                  types.SetNull(types.StringType),
		"mac_addresses":        types.SetNull(types.StringType),
		"network_ids":          types.SetNull(types.StringType),
		"device_ids":           types.SetNull(types.StringType),
		"port_matching_type":   matchingType,
		"port":                 port,
		"port_group_id":        portGroupID,
		"match_opposite_ports": types.BoolNull(),
		"match_opposite_ips":   types.BoolNull(),
	})
}

// TestFirewallPolicyModifyPlanDerivesPortMatchingType runs ModifyPlan with a
// config and the plan Terraform builds from it after applying the schema
// default, and checks the planned port_matching_type of each endpoint.
// The controller request always derives SPECIFIC from a port and OBJECT from
// a port group, so the plan must agree to avoid an inconsistent result.
func TestFirewallPolicyModifyPlanDerivesPortMatchingType(t *testing.T) {
	r := &firewallPolicyResource{}
	var schemaResp fwresource.SchemaResponse
	r.Schema(t.Context(), fwresource.SchemaRequest{}, &schemaResp)

	omitted := types.StringNull()
	str := types.StringValue
	port := types.Int64Value
	noPort := types.Int64Null()
	noGroup := types.StringNull()

	for _, tc := range []struct {
		name string
		// configType is the configured port_matching_type; null means omitted,
		// in which case the plan starts with the schema default ANY.
		configType  types.String
		port        types.Int64
		portGroupID types.String
		want        types.String
	}{
		{"omitted with port", omitted, port(9), noGroup, str("SPECIFIC")},
		{"omitted with port group", omitted, noPort, str("pg-1"), str("OBJECT")},
		{"omitted with port and port group", omitted, port(9), str("pg-1"), str("OBJECT")},
		{"omitted without port", omitted, noPort, noGroup, str("ANY")},
		{"omitted with unknown port", omitted, types.Int64Unknown(), noGroup, types.StringUnknown()},
		{"omitted with unknown port group", omitted, noPort, types.StringUnknown(), types.StringUnknown()},
		{"omitted with port and unknown port group", omitted, port(9), types.StringUnknown(), types.StringUnknown()},
		{"omitted with unknown port and known port group", omitted, types.Int64Unknown(), str("pg-1"), str("OBJECT")},
		{"explicit SPECIFIC with port", str("SPECIFIC"), port(9), noGroup, str("SPECIFIC")},
		{"explicit OBJECT with port group", str("OBJECT"), noPort, str("pg-1"), str("OBJECT")},
		{"explicit ANY without port", str("ANY"), noPort, noGroup, str("ANY")},
		{"explicit SPECIFIC with unknown port", str("SPECIFIC"), types.Int64Unknown(), noGroup, str("SPECIFIC")},
		{"explicit unknown with port", types.StringUnknown(), port(9), noGroup, types.StringUnknown()},
	} {
		for _, endpoint := range []string{"source", "destination"} {
			t.Run(fmt.Sprintf("%s/%s", endpoint, tc.name), func(t *testing.T) {
				planType := tc.configType
				if planType.IsNull() {
					// The configuration omits the attribute, so Terraform proposes
					// prior state or an unknown value rather than a schema default.
					planType = types.StringUnknown()
				}
				config := firewallPolicyPortTestRaw(t, schemaResp, endpoint, firewallPolicyPortEndpoint(tc.configType, tc.port, tc.portGroupID))
				plan := firewallPolicyPortTestRaw(t, schemaResp, endpoint, firewallPolicyPortEndpoint(planType, tc.port, tc.portGroupID))

				req := fwresource.ModifyPlanRequest{
					Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: config.Raw},
					Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan.Raw},
				}
				resp := fwresource.ModifyPlanResponse{Plan: req.Plan}
				r.ModifyPlan(t.Context(), req, &resp)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

				var got types.String
				require.False(t, resp.Plan.GetAttribute(t.Context(), path.Root(endpoint).AtName("port_matching_type"), &got).HasError())
				assert.Equal(t, tc.want, got)

				// The other endpoint has no ports and keeps the default.
				other := "destination"
				if endpoint == "destination" {
					other = "source"
				}
				var otherType types.String
				require.False(t, resp.Plan.GetAttribute(t.Context(), path.Root(other).AtName("port_matching_type"), &otherType).HasError())
				assert.Equal(t, types.StringValue("ANY"), otherType)
			})
		}
	}

	t.Run("stale plan value is replaced", func(t *testing.T) {
		// Prior state said SPECIFIC and the port is gone, so the plan must say
		// ANY instead of carrying the old value forward.
		config := firewallPolicyPortTestRaw(t, schemaResp, "source", firewallPolicyPortEndpoint(types.StringNull(), types.Int64Null(), types.StringNull()))
		plan := firewallPolicyPortTestRaw(t, schemaResp, "source", firewallPolicyPortEndpoint(types.StringValue("SPECIFIC"), types.Int64Null(), types.StringNull()))
		req := fwresource.ModifyPlanRequest{
			Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: config.Raw},
			Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan.Raw},
		}
		resp := fwresource.ModifyPlanResponse{Plan: req.Plan}
		r.ModifyPlan(t.Context(), req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got types.String
		require.False(t, resp.Plan.GetAttribute(t.Context(), path.Root("source").AtName("port_matching_type"), &got).HasError())
		assert.Equal(t, types.StringValue("ANY"), got)
	})

	t.Run("omitted endpoint block stays null", func(t *testing.T) {
		state := firewallPolicyPortTestRaw(t, schemaResp, "source", types.ObjectNull(endpointAttrTypes))
		require.False(t, state.SetAttribute(t.Context(), path.Root("destination"), types.ObjectNull(endpointAttrTypes)).HasError())
		req := fwresource.ModifyPlanRequest{
			Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw},
			Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: state.Raw},
		}
		resp := fwresource.ModifyPlanResponse{Plan: req.Plan}
		r.ModifyPlan(t.Context(), req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var src types.Object
		require.False(t, resp.Plan.GetAttribute(t.Context(), path.Root("source"), &src).HasError())
		assert.True(t, src.IsNull())
	})
}

// firewallPolicyPortTestRaw encodes a policy whose given endpoint is ep and
// whose other endpoint matches any port.
func firewallPolicyPortTestRaw(t *testing.T, schemaResp fwresource.SchemaResponse, endpoint string, ep types.Object) tfsdk.State {
	t.Helper()
	anyPort := firewallPolicyPortEndpoint(types.StringValue("ANY"), types.Int64Null(), types.StringNull())
	m := firewallPolicyResourceModel{
		ID:                  types.StringUnknown(),
		Site:                types.StringUnknown(),
		Name:                types.StringValue("policy"),
		Action:              types.StringValue("BLOCK"),
		Enabled:             types.BoolValue(true),
		IPVersion:           types.StringValue("BOTH"),
		Protocol:            types.StringValue("tcp"),
		ConnectionStateType: types.StringValue("ALL"),
		ConnectionStates:    types.SetNull(types.StringType),
		Index:               types.Int64Unknown(),
		Source:              anyPort,
		Destination:         anyPort,
		Schedule:            types.ObjectNull(scheduleAttrTypes),
	}
	if endpoint == "source" {
		m.Source = ep
	} else {
		m.Destination = ep
	}
	state := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, state.Set(t.Context(), &m).HasError())
	return state
}

// ---------------------------------------------------------------------------
// Acceptance tests
// ---------------------------------------------------------------------------

// testAccFirewallPolicyPortConfig renders a policy between the two test zones.
// sourcePorts and destinationPorts are HCL attribute lines added to the
// respective endpoint blocks, e.g. "port = 9".
func testAccFirewallPolicyPortConfig(zonesConfig, extra, policyName, protocol, sourcePorts, destinationPorts string) string {
	return zonesConfig + extra + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = %q

  source {
    zone_id = terrifi_firewall_zone.zone1.id
    %s
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
    %s
  }
}
`, policyName, protocol, sourcePorts, destinationPorts)
}

func testAccFirewallPolicyPortGroupConfig(groupName string) string {
	return fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}
`, groupName)
}

func expectPlannedPortMatchingType(endpoint, value string) plancheck.PlanCheck {
	return plancheck.ExpectKnownValue("terrifi_firewall_policy.test",
		tfjsonpath.New(endpoint).AtMapKey("port_matching_type"), knownvalue.StringExact(value))
}

// TestAccFirewallPolicy_portDerivesSpecific creates a destination port without
// port_matching_type, then changes, removes, re-adds and explicitly types it.
func TestAccFirewallPolicy_portDerivesSpecific(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pds-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pds-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-pds-%s", randomSuffix())
	zones := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)
	cfg := func(dst string) string {
		return testAccFirewallPolicyPortConfig(zones, "", policyName, "udp", "", dst)
	}
	addr := "terrifi_firewall_policy.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with only a port; the plan shows SPECIFIC.
			{
				Config: cfg("port = 9"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("destination", "SPECIFIC"),
					expectPlannedPortMatchingType("source", "ANY"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr(addr, "destination.port", "9"),
					resource.TestCheckResourceAttr(addr, "source.port_matching_type", "ANY"),
					resource.TestCheckNoResourceAttr(addr, "source.port"),
				),
			},
			// Step 2: No drift.
			{Config: cfg("port = 9"), PlanOnly: true},
			// Step 3: Change the port number.
			{
				Config: cfg("port = 10"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					expectPlannedPortMatchingType("destination", "SPECIFIC"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr(addr, "destination.port", "10"),
				),
			},
			// Step 4: Remove the port; matching returns to ANY.
			{
				Config: cfg(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("destination", "ANY"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "ANY"),
					resource.TestCheckNoResourceAttr(addr, "destination.port"),
				),
			},
			{Config: cfg(""), PlanOnly: true},
			// Step 6: Add a port to an existing policy.
			{
				Config: cfg("port = 9"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("destination", "SPECIFIC"),
				}},
				Check: resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "SPECIFIC"),
			},
			// Step 7: Spelling out the derived type is not a change.
			{
				Config: cfg("port_matching_type = \"SPECIFIC\"\n    port = 9"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
			// Step 8: Dropping the explicit type again is not a change either.
			{Config: cfg("port = 9"), PlanOnly: true},
		},
	})
}

// TestAccFirewallPolicy_portDerivesSpecificOnSource covers a source port and a
// policy with ports on both endpoints, without port_matching_type.
func TestAccFirewallPolicy_portDerivesSpecificOnSource(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pdss-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pdss-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-pdss-%s", randomSuffix())
	zones := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)
	addr := "terrifi_firewall_policy.test"
	sourceOnly := testAccFirewallPolicyPortConfig(zones, "", policyName, "tcp", "port = 9", "")
	both := testAccFirewallPolicyPortConfig(zones, "", policyName, "tcp", "port = 9", "port = 443")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: sourceOnly,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("source", "SPECIFIC"),
					expectPlannedPortMatchingType("destination", "ANY"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "source.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr(addr, "source.port", "9"),
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "ANY"),
				),
			},
			{Config: sourceOnly, PlanOnly: true},
			{
				Config: both,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("source", "SPECIFIC"),
					expectPlannedPortMatchingType("destination", "SPECIFIC"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "source.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr(addr, "destination.port", "443"),
				),
			},
			{Config: both, PlanOnly: true},
		},
	})
}

// TestAccFirewallPolicy_portGroupDerivesObject sets port_group_id without
// port_matching_type. On create the group ID is unknown until the group
// exists, so the planned type is unknown and resolves to OBJECT on apply.
// The policy then switches between a port group, a port, and no port.
func TestAccFirewallPolicy_portGroupDerivesObject(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pgdo-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pgdo-z2-%s", randomSuffix())
	groupName := fmt.Sprintf("tfacc-pol-pgdo-grp-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-pgdo-%s", randomSuffix())
	zones := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)
	group := testAccFirewallPolicyPortGroupConfig(groupName)
	cfg := func(src, dst string) string {
		return testAccFirewallPolicyPortConfig(zones, group, policyName, "udp", src, dst)
	}
	groupRef := "port_group_id = terrifi_firewall_group.test_ports.id"
	addr := "terrifi_firewall_policy.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with an unknown port group ID.
			{
				Config: cfg("", groupRef),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectUnknownValue(addr, tfjsonpath.New("destination").AtMapKey("port_matching_type")),
					expectPlannedPortMatchingType("source", "ANY"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "OBJECT"),
					resource.TestCheckResourceAttrPair(addr, "destination.port_group_id", "terrifi_firewall_group.test_ports", "id"),
				),
			},
			{Config: cfg("", groupRef), PlanOnly: true},
			// Step 3: Replace the port group with a port.
			{
				Config: cfg("", "port = 9"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("destination", "SPECIFIC"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr(addr, "destination.port", "9"),
					resource.TestCheckNoResourceAttr(addr, "destination.port_group_id"),
				),
			},
			// Step 4: Switch back to the now-known port group ID.
			{
				Config: cfg("", groupRef),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("destination", "OBJECT"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "OBJECT"),
					resource.TestCheckNoResourceAttr(addr, "destination.port"),
				),
			},
			// Step 5: Move the port group to the source.
			{
				Config: cfg(groupRef, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("source", "OBJECT"),
					expectPlannedPortMatchingType("destination", "ANY"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "source.port_matching_type", "OBJECT"),
					resource.TestCheckResourceAttr(addr, "destination.port_matching_type", "ANY"),
					resource.TestCheckNoResourceAttr(addr, "destination.port_group_id"),
				),
			},
			{Config: cfg(groupRef, ""), PlanOnly: true},
			// Step 7: Remove all port matching.
			{
				Config: cfg("", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					expectPlannedPortMatchingType("source", "ANY"),
					expectPlannedPortMatchingType("destination", "ANY"),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "source.port_matching_type", "ANY"),
					resource.TestCheckNoResourceAttr(addr, "source.port_group_id"),
				),
			},
		},
	})
}
