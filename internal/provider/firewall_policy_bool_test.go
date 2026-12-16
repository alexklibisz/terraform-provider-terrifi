package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/assert"
)

// ---------------------------------------------------------------------------
// Unit tests
// ---------------------------------------------------------------------------

// firewallPolicyBoolAttr names an optional boolean attribute of
// terrifi_firewall_policy together with accessors for its model field and its
// controller field.
type firewallPolicyBoolAttr struct {
	name     string
	getModel func(*firewallPolicyResourceModel) types.Bool
	setModel func(*firewallPolicyResourceModel, types.Bool)
	getAPI   func(*unifi.FirewallPolicy) bool
	setAPI   func(*unifi.FirewallPolicy, bool)
}

var firewallPolicyBoolAttrs = []firewallPolicyBoolAttr{
	{
		name:     "logging",
		getModel: func(m *firewallPolicyResourceModel) types.Bool { return m.Logging },
		setModel: func(m *firewallPolicyResourceModel, v types.Bool) { m.Logging = v },
		getAPI:   func(p *unifi.FirewallPolicy) bool { return p.Logging },
		setAPI:   func(p *unifi.FirewallPolicy, v bool) { p.Logging = v },
	},
	{
		name:     "create_allow_respond",
		getModel: func(m *firewallPolicyResourceModel) types.Bool { return m.CreateAllowRespond },
		setModel: func(m *firewallPolicyResourceModel, v types.Bool) { m.CreateAllowRespond = v },
		getAPI:   func(p *unifi.FirewallPolicy) bool { return p.CreateAllowRespond },
		setAPI:   func(p *unifi.FirewallPolicy, v bool) { p.CreateAllowRespond = v },
	},
}

func firewallPolicyBoolTestPolicy() *unifi.FirewallPolicy {
	return &unifi.FirewallPolicy{
		ID:      "pol-bool",
		Name:    "bool test",
		Action:  "ALLOW",
		Enabled: true,
		Source: &unifi.FirewallPolicySource{
			ZoneID:         "zone-src",
			MatchingTarget: "ANY",
		},
		Destination: &unifi.FirewallPolicyDestination{
			ZoneID:         "zone-dst",
			MatchingTarget: "ANY",
		},
	}
}

func firewallPolicyBoolTestModel(a firewallPolicyBoolAttr, v types.Bool) firewallPolicyResourceModel {
	var m firewallPolicyResourceModel
	r := &firewallPolicyResource{}
	r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: firewallPolicyBoolTestPolicy()}, &m, "default")
	a.setModel(&m, v)
	return m
}

// simulateControllerWrite mimics the controller storing the request payload
// and echoing it back.
func simulateControllerWrite(r *firewallPolicyResource, m *firewallPolicyResourceModel) *unifi.FirewallPolicyFull {
	sent := r.modelToAPI(context.Background(), m)
	sent.ID = "pol-bool"
	return &unifi.FirewallPolicyFull{FirewallPolicy: sent}
}

func TestFirewallPolicyOptionalBools(t *testing.T) {
	r := &firewallPolicyResource{}

	for _, a := range firewallPolicyBoolAttrs {
		t.Run(a.name, func(t *testing.T) {
			// Create: the state stored after apply must equal the planned value.
			for _, planned := range []types.Bool{types.BoolValue(false), types.BoolValue(true), types.BoolNull()} {
				t.Run("create "+planned.String(), func(t *testing.T) {
					plan := firewallPolicyBoolTestModel(a, planned)
					created := simulateControllerWrite(r, &plan)
					r.apiToModel(created, &plan, "default")
					assert.Equal(t, planned, a.getModel(&plan))
				})
			}

			// Update: every transition between false, true and null must
			// produce state equal to the plan.
			values := []types.Bool{types.BoolValue(false), types.BoolValue(true), types.BoolNull()}
			for _, from := range values {
				for _, to := range values {
					if from.Equal(to) {
						continue
					}
					t.Run(fmt.Sprintf("update %s to %s", from, to), func(t *testing.T) {
						state := firewallPolicyBoolTestModel(a, from)
						plan := firewallPolicyBoolTestModel(a, to)
						r.applyPlanToState(&plan, &state)
						sent := r.modelToAPI(context.Background(), &state)
						assert.Equal(t, to.ValueBool(), a.getAPI(sent))
						updated := simulateControllerWrite(r, &state)
						r.apiToModel(updated, &state, "default")
						assert.Equal(t, to, a.getModel(&state))
					})
				}
			}

			// Read without drift keeps the prior value, including explicit false.
			for _, prior := range values {
				t.Run("read unchanged "+prior.String(), func(t *testing.T) {
					state := firewallPolicyBoolTestModel(a, prior)
					policy := firewallPolicyBoolTestPolicy()
					a.setAPI(policy, prior.ValueBool())
					r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &state, "default")
					assert.Equal(t, prior, a.getModel(&state))
				})
			}

			// Read with drift reports the controller value so Terraform plans
			// a correction.
			t.Run("read drift false to true", func(t *testing.T) {
				state := firewallPolicyBoolTestModel(a, types.BoolValue(false))
				policy := firewallPolicyBoolTestPolicy()
				a.setAPI(policy, true)
				r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &state, "default")
				assert.Equal(t, types.BoolValue(true), a.getModel(&state))
			})
			t.Run("read drift null to true", func(t *testing.T) {
				state := firewallPolicyBoolTestModel(a, types.BoolNull())
				policy := firewallPolicyBoolTestPolicy()
				a.setAPI(policy, true)
				r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &state, "default")
				assert.Equal(t, types.BoolValue(true), a.getModel(&state))
			})
			t.Run("read drift true to false", func(t *testing.T) {
				state := firewallPolicyBoolTestModel(a, types.BoolValue(true))
				policy := firewallPolicyBoolTestPolicy()
				r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &state, "default")
				// Null differs from the configured true, so Terraform plans
				// to restore it.
				assert.Equal(t, types.BoolNull(), a.getModel(&state))
			})

			// Import starts from a state that only holds the ID.
			t.Run("import false", func(t *testing.T) {
				var state firewallPolicyResourceModel
				state.ID = types.StringValue("pol-bool")
				policy := firewallPolicyBoolTestPolicy()
				r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &state, "default")
				assert.Equal(t, types.BoolNull(), a.getModel(&state))
			})
			t.Run("import true", func(t *testing.T) {
				var state firewallPolicyResourceModel
				state.ID = types.StringValue("pol-bool")
				policy := firewallPolicyBoolTestPolicy()
				a.setAPI(policy, true)
				r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &state, "default")
				assert.Equal(t, types.BoolValue(true), a.getModel(&state))
			})
		})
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

// testAccFirewallPolicyBoolLifecycle walks an optional boolean attribute
// through explicit false, true, false, omitted and false again, checking for
// a clean plan after every apply and verifying import from both true and
// false.
func testAccFirewallPolicyBoolLifecycle(t *testing.T, attrName, abbrev string) {
	zone1Name := fmt.Sprintf("tfacc-pol-%s-z1-%s", abbrev, randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-%s-z2-%s", abbrev, randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-%s-%s", abbrev, randomSuffix())
	addr := "terrifi_firewall_policy.test"
	cfg := func(value string) string {
		return testAccFirewallPolicyBoolConfig(zone1Name, zone2Name, policyName, attrName, value)
	}
	applyAndPlan := func(value string, check resource.TestCheckFunc) []resource.TestStep {
		return []resource.TestStep{
			{Config: cfg(value), Check: check},
			{Config: cfg(value), PlanOnly: true},
		}
	}

	var steps []resource.TestStep
	// Create with explicit false.
	steps = append(steps, applyAndPlan("false", resource.TestCheckResourceAttr(addr, attrName, "false"))...)
	// Change to true, then import and verify every attribute.
	steps = append(steps, applyAndPlan("true", resource.TestCheckResourceAttr(addr, attrName, "true"))...)
	steps = append(steps, resource.TestStep{
		ResourceName:      addr,
		ImportState:       true,
		ImportStateVerify: true,
	})
	// Change back to explicit false.
	steps = append(steps, applyAndPlan("false", resource.TestCheckResourceAttr(addr, attrName, "false"))...)
	// The controller reports false the same way whether it was set
	// explicitly or omitted, so import leaves this attribute null.
	steps = append(steps, resource.TestStep{
		ResourceName:            addr,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: []string{attrName},
	})
	// Omit the attribute.
	steps = append(steps, applyAndPlan("", resource.TestCheckNoResourceAttr(addr, attrName))...)
	// Set explicit false again after omission.
	steps = append(steps, applyAndPlan("false", resource.TestCheckResourceAttr(addr, attrName, "false"))...)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func TestAccFirewallPolicy_loggingFalseLifecycle(t *testing.T) {
	testAccFirewallPolicyBoolLifecycle(t, "logging", "logf")
}

func TestAccFirewallPolicy_createAllowRespondFalseLifecycle(t *testing.T) {
	testAccFirewallPolicyBoolLifecycle(t, "create_allow_respond", "carf")
}

// TestAccFirewallPolicy_boolTrueThenOmit covers creating with true and
// then omitting the attribute, which must turn the setting off.
func TestAccFirewallPolicy_boolTrueThenOmit(t *testing.T) {
	for _, a := range []struct{ attr, abbrev string }{{"logging", "logt"}, {"create_allow_respond", "cart"}} {
		t.Run(a.attr, func(t *testing.T) {
			zone1Name := fmt.Sprintf("tfacc-pol-%s-z1-%s", a.abbrev, randomSuffix())
			zone2Name := fmt.Sprintf("tfacc-pol-%s-z2-%s", a.abbrev, randomSuffix())
			policyName := fmt.Sprintf("tfacc-pol-%s-%s", a.abbrev, randomSuffix())
			addr := "terrifi_firewall_policy.test"
			cfg := func(value string) string {
				return testAccFirewallPolicyBoolConfig(zone1Name, zone2Name, policyName, a.attr, value)
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { preCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: cfg("true"), Check: resource.TestCheckResourceAttr(addr, a.attr, "true")},
					{Config: cfg(""), Check: resource.TestCheckNoResourceAttr(addr, a.attr)},
					{Config: cfg(""), PlanOnly: true},
				},
			})
		})
	}
}
