package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/types"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Unit tests
// ---------------------------------------------------------------------------

// firewallPolicyBoolAttr names a boolean attribute of terrifi_firewall_policy
// that defaults to false, with accessors for its model and controller fields.
type firewallPolicyBoolAttr struct {
	name     string
	getModel func(*firewallPolicyResourceModel) types.Bool
	setModel func(*firewallPolicyResourceModel, types.Bool)
	setAPI   func(*unifi.FirewallPolicy, bool)
}

var firewallPolicyBoolAttrs = []firewallPolicyBoolAttr{
	{
		name:     "match_ipsec",
		getModel: func(m *firewallPolicyResourceModel) types.Bool { return m.MatchIPSec },
		setModel: func(m *firewallPolicyResourceModel, v types.Bool) { m.MatchIPSec = v },
		setAPI:   func(p *unifi.FirewallPolicy, v bool) { p.MatchIPSec = v },
	},
	{
		name:     "logging",
		getModel: func(m *firewallPolicyResourceModel) types.Bool { return m.Logging },
		setModel: func(m *firewallPolicyResourceModel, v types.Bool) { m.Logging = v },
		setAPI:   func(p *unifi.FirewallPolicy, v bool) { p.Logging = v },
	},
	{
		name:     "create_allow_respond",
		getModel: func(m *firewallPolicyResourceModel) types.Bool { return m.CreateAllowRespond },
		setModel: func(m *firewallPolicyResourceModel, v types.Bool) { m.CreateAllowRespond = v },
		setAPI:   func(p *unifi.FirewallPolicy, v bool) { p.CreateAllowRespond = v },
	},
}

func firewallPolicyBoolTestPolicy() *unifi.FirewallPolicy {
	return &unifi.FirewallPolicy{
		ID:          "pol-bool",
		Name:        "bool test",
		Action:      "ALLOW",
		Enabled:     true,
		Source:      &unifi.FirewallPolicySource{ZoneID: "zone-src", MatchingTarget: "ANY"},
		Destination: &unifi.FirewallPolicyDestination{ZoneID: "zone-dst", MatchingTarget: "ANY"},
	}
}

func TestFirewallPolicyBoolSchemaDefaultsFalse(t *testing.T) {
	var resp resource.SchemaResponse
	(&firewallPolicyResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)

	for _, a := range firewallPolicyBoolAttrs {
		t.Run(a.name, func(t *testing.T) {
			attr, ok := resp.Schema.Attributes[a.name].(schema.BoolAttribute)
			require.True(t, ok)
			assert.True(t, attr.Optional)
			assert.True(t, attr.Computed)
			require.NotNil(t, attr.Default)
			var dresp defaults.BoolResponse
			attr.Default.DefaultBool(context.Background(), defaults.BoolRequest{}, &dresp)
			assert.Equal(t, types.BoolValue(false), dresp.PlanValue)
		})
	}
}

// TestFirewallPolicyBoolRead checks that refresh and import report the
// controller value regardless of the prior state, so a legacy null state is
// upgraded to false and controller-side changes surface as drift.
func TestFirewallPolicyBoolRead(t *testing.T) {
	r := &firewallPolicyResource{}
	priors := []types.Bool{types.BoolNull(), types.BoolValue(false), types.BoolValue(true)}

	for _, a := range firewallPolicyBoolAttrs {
		for _, prior := range priors {
			for _, apiValue := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s prior %s controller %t", a.name, prior, apiValue), func(t *testing.T) {
					var state firewallPolicyResourceModel
					state.ID = types.StringValue("pol-bool")
					a.setModel(&state, prior)
					policy := firewallPolicyBoolTestPolicy()
					a.setAPI(policy, apiValue)
					r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &state, "default")
					assert.Equal(t, types.BoolValue(apiValue), a.getModel(&state))
				})
			}
		}
	}
}

// TestFirewallPolicyBoolWrite checks that every planned transition is sent to
// the controller and that the echoed response yields state equal to the plan.
func TestFirewallPolicyBoolWrite(t *testing.T) {
	r := &firewallPolicyResource{}
	values := []types.Bool{types.BoolValue(false), types.BoolValue(true)}

	for _, a := range firewallPolicyBoolAttrs {
		for _, from := range values {
			for _, to := range values {
				t.Run(fmt.Sprintf("%s %s to %s", a.name, from, to), func(t *testing.T) {
					var state, plan firewallPolicyResourceModel
					r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: firewallPolicyBoolTestPolicy()}, &state, "default")
					plan = state
					a.setModel(&state, from)
					a.setModel(&plan, to)
					r.applyPlanToState(&plan, &state)
					sent := r.modelToAPI(context.Background(), &state)
					sent.ID = "pol-bool"
					r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: sent}, &state, "default")
					assert.Equal(t, to, a.getModel(&state))
				})
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Acceptance tests
// ---------------------------------------------------------------------------

func testAccFirewallPolicyBoolConfig(zone1Name, zone2Name, policyName, attrName, value string) string {
	line := ""
	if value != "" {
		line = fmt.Sprintf("  %s = %s\n", attrName, value)
	}
	return testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "ALLOW"
%s
  source {
    zone_id = terrifi_firewall_zone.zone1.id
    ips     = ["192.168.1.100"]
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName, line)
}

// testAccFirewallPolicyBoolSteps applies each value in turn ("" omits the
// attribute), checks the resulting state, confirms an empty plan, and verifies
// import of every attribute.
func testAccFirewallPolicyBoolSteps(t *testing.T, attrName, abbrev string, values []string) {
	zone1Name := fmt.Sprintf("tfacc-pol-%s-z1-%s", abbrev, randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-%s-z2-%s", abbrev, randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-%s-%s", abbrev, randomSuffix())
	addr := "terrifi_firewall_policy.test"

	var steps []tfresource.TestStep
	for _, value := range values {
		want := value
		if want == "" {
			want = "false"
		}
		cfg := testAccFirewallPolicyBoolConfig(zone1Name, zone2Name, policyName, attrName, value)
		steps = append(steps,
			tfresource.TestStep{Config: cfg, Check: tfresource.TestCheckResourceAttr(addr, attrName, want)},
			tfresource.TestStep{Config: cfg, PlanOnly: true},
			tfresource.TestStep{ResourceName: addr, ImportState: true, ImportStateVerify: true},
		)
	}

	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func TestAccFirewallPolicy_loggingFalseLifecycle(t *testing.T) {
	testAccFirewallPolicyBoolSteps(t, "logging", "logf", []string{"false", "true", "false", "", "false"})
}

func TestAccFirewallPolicy_loggingTrueThenOmit(t *testing.T) {
	testAccFirewallPolicyBoolSteps(t, "logging", "logt", []string{"true", ""})
}

func TestAccFirewallPolicy_createAllowRespondFalseLifecycle(t *testing.T) {
	testAccFirewallPolicyBoolSteps(t, "create_allow_respond", "carf", []string{"false", "true", "false", "", "false"})
}

func TestAccFirewallPolicy_createAllowRespondTrueThenOmit(t *testing.T) {
	testAccFirewallPolicyBoolSteps(t, "create_allow_respond", "cart", []string{"true", ""})
}

// match_ipsec = true has no acceptance coverage, so these cover only false
// and omission.
func TestAccFirewallPolicy_matchIPSecFalseLifecycle(t *testing.T) {
	testAccFirewallPolicyBoolSteps(t, "match_ipsec", "ipsf", []string{"false", "", "false"})
}

func TestAccFirewallPolicy_matchIPSecOmitThenFalse(t *testing.T) {
	testAccFirewallPolicyBoolSteps(t, "match_ipsec", "ipso", []string{"", "false"})
}
