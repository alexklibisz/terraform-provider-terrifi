package provider

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const policyOrderAddr = "terrifi_firewall_policy_order.test"

func TestAccFirewallPolicyOrder_importReorder(t *testing.T) {
	suffix := randomSuffix()
	z1, z2 := "tfacc-ord-ir-z1-"+suffix, "tfacc-ord-ir-z2-"+suffix
	p1, p2 := "tfacc-ord-ir-p1-"+suffix, "tfacc-ord-ir-p2-"+suffix
	initial := testAccFirewallPolicyOrderConfig(z1, z2, p1, p2, `[terrifi_firewall_policy.pol1.id, terrifi_firewall_policy.pol2.id]`)
	reversed := testAccFirewallPolicyOrderConfig(z1, z2, p1, p2, `[terrifi_firewall_policy.pol2.id, terrifi_firewall_policy.pol1.id]`)
	var importID string
	var order importedPolicyReorder
	checks := []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(policyOrderAddr, plancheck.ResourceActionUpdate),
		&order,
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t); requireHardware(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: initial,
				Check: func(s *terraform.State) error {
					rs := s.RootModule().Resources
					importID = rs[policyOrderAddr].Primary.ID
					order.first = rs["terrifi_firewall_policy.pol1"].Primary.ID
					order.second = rs["terrifi_firewall_policy.pol2"].Primary.ID
					return nil
				},
			},
			// Forget only the ordering. Keep the policies and their controller order intact.
			{
				Config: testAccFirewallPolicyOrderZonesConfig(z1, z2) + testAccFirewallPolicyOrderPoliciesConfig(p1, p2) + `
removed {
  from = terrifi_firewall_policy_order.test
  lifecycle {
    destroy = false
  }
}
`,
			},
			{
				Config:             reversed,
				ResourceName:       policyOrderAddr,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return importID, nil },
			},
			{
				Config:             reversed,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				// PlanOnly skips PreApply. Check both the persisted import and the refreshed plan.
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPreRefresh:  checks,
					PostApplyPostRefresh: checks,
				},
			},
		},
	})
}

type importedPolicyReorder struct{ first, second string }

func (o *importedPolicyReorder) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != policyOrderAddr {
			continue
		}
		before, _ := rc.Change.Before.(map[string]any)
		after, _ := rc.Change.After.(map[string]any)
		from, _ := before["policy_ids"].([]any)
		to, _ := after["policy_ids"].([]any)
		if !slices.Equal(from, []any{o.first, o.second}) || !slices.Equal(to, []any{o.second, o.first}) {
			resp.Error = fmt.Errorf("policy_ids: got %v -> %v, want [%s %s] -> [%s %s]", from, to, o.first, o.second, o.second, o.first)
		}
		return
	}
	resp.Error = fmt.Errorf("missing plan change for %s", policyOrderAddr)
}
