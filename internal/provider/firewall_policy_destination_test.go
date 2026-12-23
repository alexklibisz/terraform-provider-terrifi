package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Unit tests
// ---------------------------------------------------------------------------

// firewallPolicyEndpointValue builds a source or destination block value with
// only zone_id and the given matching field set.
func firewallPolicyEndpointValue(field string, value types.Set) types.Object {
	attrs := map[string]attr.Value{
		"zone_id":              types.StringValue("zone-1"),
		"ips":                  types.SetNull(types.StringType),
		"mac_addresses":        types.SetNull(types.StringType),
		"network_ids":          types.SetNull(types.StringType),
		"device_ids":           types.SetNull(types.StringType),
		"port_matching_type":   types.StringNull(),
		"port":                 types.Int64Null(),
		"ports":                types.SetNull(types.StringType),
		"port_group_id":        types.StringNull(),
		"match_opposite_ports": types.BoolNull(),
		"match_opposite_ips":   types.BoolNull(),
	}
	if field != "" {
		attrs[field] = value
	}
	return types.ObjectValueMust(endpointAttrTypes, attrs)
}

// validateFirewallPolicyConfig runs ValidateResourceConfig through the
// provider's protocol server, the same path Terraform uses during validate and
// plan, and returns the diagnostics.
func validateFirewallPolicyConfig(t *testing.T, source, destination types.Object) []*tfprotov6.Diagnostic {
	t.Helper()
	ctx := t.Context()

	r := NewFirewallPolicyResource()
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	state := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, state.Set(ctx, &firewallPolicyResourceModel{
		ID:                  types.StringNull(),
		Site:                types.StringNull(),
		Name:                types.StringValue("policy"),
		Description:         types.StringNull(),
		Enabled:             types.BoolNull(),
		Action:              types.StringValue("ALLOW"),
		IPVersion:           types.StringNull(),
		Protocol:            types.StringNull(),
		ConnectionStateType: types.StringNull(),
		ConnectionStates:    types.SetNull(types.StringType),
		MatchIPSec:          types.BoolNull(),
		Logging:             types.BoolNull(),
		CreateAllowRespond:  types.BoolNull(),
		Index:               types.Int64Null(),
		Source:              source,
		Destination:         destination,
		Schedule:            types.ObjectNull(scheduleAttrTypes),
	}).HasError())

	config, err := tfprotov6.NewDynamicValue(schemaResp.Schema.Type().TerraformType(ctx), state.Raw)
	require.NoError(t, err)

	server, err := testAccProtoV6ProviderFactories["terrifi"]()
	require.NoError(t, err)
	resp, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
		TypeName: "terrifi_firewall_policy",
		Config:   &config,
	})
	require.NoError(t, err)
	return resp.Diagnostics
}

func TestFirewallPolicyValidateDestinationDeviceIDs(t *testing.T) {
	macs := func(vals ...attr.Value) types.Set { return types.SetValueMust(types.StringType, vals) }
	known := macs(types.StringValue("aa:bb:cc:dd:ee:ff"))
	anyEndpoint := firewallPolicyEndpointValue("", types.Set{})

	for _, tc := range []struct {
		name        string
		source      types.Object
		destination types.Object
		invalid     bool
	}{
		{
			name:        "known destination device_ids",
			source:      anyEndpoint,
			destination: firewallPolicyEndpointValue("device_ids", known),
			invalid:     true,
		},
		{
			name:        "destination device_ids with an unknown element",
			source:      anyEndpoint,
			destination: firewallPolicyEndpointValue("device_ids", macs(types.StringUnknown())),
			invalid:     true,
		},
		{
			name:        "empty destination device_ids",
			source:      anyEndpoint,
			destination: firewallPolicyEndpointValue("device_ids", macs()),
			invalid:     true,
		},
		{
			// A wholly unknown set may still resolve to null, so validation
			// waits until the value is known.
			name:        "wholly unknown destination device_ids",
			source:      anyEndpoint,
			destination: firewallPolicyEndpointValue("device_ids", types.SetUnknown(types.StringType)),
		},
		{
			name:        "source device_ids",
			source:      firewallPolicyEndpointValue("device_ids", known),
			destination: anyEndpoint,
		},
		{
			name:        "source device_ids with an unknown element",
			source:      firewallPolicyEndpointValue("device_ids", macs(types.StringUnknown())),
			destination: anyEndpoint,
		},
		{
			name:        "destination ips",
			source:      firewallPolicyEndpointValue("device_ids", known),
			destination: firewallPolicyEndpointValue("ips", macs(types.StringValue("192.168.1.10"))),
		},
		{
			name:        "destination network_ids",
			source:      anyEndpoint,
			destination: firewallPolicyEndpointValue("network_ids", macs(types.StringValue("net-1"))),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateFirewallPolicyConfig(t, tc.source, tc.destination)
			var errs []*tfprotov6.Diagnostic
			for _, d := range diags {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					errs = append(errs, d)
				}
			}
			if !tc.invalid {
				for _, e := range errs {
					t.Logf("unexpected error: %s: %s (%s)", e.Summary, e.Detail, e.Attribute)
				}
				require.Empty(t, errs)
				return
			}
			require.Len(t, errs, 1)
			d := errs[0]
			require.NotNil(t, d.Attribute)
			require.True(t, d.Attribute.Equal(
				tftypes.NewAttributePath().WithAttributeName("destination").WithAttributeName("device_ids"),
			), "diagnostic path: %s", d.Attribute)
			require.Contains(t, d.Detail, "only supported in source")
			require.Contains(t, d.Detail, "destination.ips")
		})
	}
}

// The plan-time check also runs in ModifyPlan, so a destination device_ids
// value that was wholly unknown during validation is rejected once known,
// before Create or Update sends a payload with a CLIENT destination.
func TestFirewallPolicyModifyPlanRejectsDestinationDeviceIDs(t *testing.T) {
	ctx := t.Context()
	r := &firewallPolicyResource{client: &Client{}}
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)

	for _, tc := range []struct {
		name        string
		source      types.Object
		destination types.Object
		invalid     bool
	}{
		{
			name:        "known destination device_ids",
			source:      firewallPolicyEndpointValue("", types.Set{}),
			destination: firewallPolicyEndpointValue("device_ids", types.SetValueMust(types.StringType, []attr.Value{types.StringValue("aa:bb:cc:dd:ee:ff")})),
			invalid:     true,
		},
		{
			name:        "source device_ids",
			source:      firewallPolicyEndpointValue("device_ids", types.SetValueMust(types.StringType, []attr.Value{types.StringValue("aa:bb:cc:dd:ee:ff")})),
			destination: firewallPolicyEndpointValue("", types.Set{}),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &firewallPolicyResourceModel{
				ID:                  types.StringUnknown(),
				Site:                types.StringUnknown(),
				Name:                types.StringValue("policy"),
				Description:         types.StringNull(),
				Enabled:             types.BoolValue(true),
				Action:              types.StringValue("ALLOW"),
				IPVersion:           types.StringValue("BOTH"),
				Protocol:            types.StringValue("all"),
				ConnectionStateType: types.StringValue("ALL"),
				ConnectionStates:    types.SetNull(types.StringType),
				MatchIPSec:          types.BoolNull(),
				Logging:             types.BoolNull(),
				CreateAllowRespond:  types.BoolNull(),
				Index:               types.Int64Unknown(),
				Source:              tc.source,
				Destination:         tc.destination,
				Schedule:            types.ObjectNull(scheduleAttrTypes),
			}
			plan := tfsdk.Plan{Schema: schemaResp.Schema}
			require.False(t, plan.Set(ctx, model).HasError())
			config := tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw}

			resp := fwresource.ModifyPlanResponse{Plan: plan}
			r.ModifyPlan(ctx, fwresource.ModifyPlanRequest{Config: config, Plan: plan}, &resp)
			require.Equal(t, tc.invalid, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

// ---------------------------------------------------------------------------
// Acceptance tests
// ---------------------------------------------------------------------------

// The controller only accepts client matching on the source side. Terraform
// must reject destination.device_ids during plan so no resource in the same
// configuration is created before the error surfaces.
func TestAccFirewallPolicy_destinationDeviceIDsRejected(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-dstdev-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-dstdev-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-dstdev-%s", randomSuffix())
	mac := randomMAC()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-pol-dstdev"
}

resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "ALLOW"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id    = terrifi_firewall_zone.zone2.id
    device_ids = [terrifi_client_device.test.mac]
  }
}
`, mac, policyName),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)device_ids.*only\s+supported\s+in\s+source.*destination\.ips`),
			},
		},
	})
}
