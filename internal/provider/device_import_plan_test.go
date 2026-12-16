package provider

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/alexklibisz/terrifi/internal/generate"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// TestAccDeviceResource_importGeneratedConfig imports an AP with the import and
// resource blocks that generate-imports writes for it. The import must plan no
// changes, and a later rename must show the controller's name as the prior value
// rather than adding the name (#265). Importing with unchanged settings sends no
// update, so the test does not provision the device.
func TestAccDeviceResource_importGeneratedConfig(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	preCheck(t)
	requireAdoptedAP(t)
	dev := findFirstAdoptedAP(t)

	for name, importID := range map[string]string{
		"mac":      dev.MAC,
		"site:mac": "default:" + dev.MAC,
	} {
		t.Run(name, func(t *testing.T) {
			generated := generatedDeviceBlock(t, dev)
			generated.ImportID = importID
			addr := "terrifi_device." + generated.ResourceName
			newName := "tfacc-device-import-plan-" + randomSuffix()
			checks := []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
				importedDeviceRename{addr: addr, from: dev.Name, to: newName},
			}

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					// The generated configuration imports without changes. The
					// framework then checks that refreshed plans stay empty.
					{
						Config: renderDeviceBlock(t, generated),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(addr, plancheck.ResourceActionNoop),
							},
						},
					},
					{
						Config:             renderDeviceBlock(t, withDeviceName(generated, newName)),
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
						// PlanOnly skips PreApply. Check both the imported and the refreshed plan.
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PostApplyPreRefresh:  checks,
							PostApplyPostRefresh: checks,
						},
					},
				},
			})
		})
	}
}

func generatedDeviceBlock(t *testing.T, dev *unifi.Device) generate.ResourceBlock {
	t.Helper()
	blocks := generate.DeviceBlocks([]unifi.Device{*dev})
	if len(blocks) != 1 {
		t.Fatalf("expected one generated block for %s, got %d", dev.MAC, len(blocks))
	}
	return blocks[0]
}

func renderDeviceBlock(t *testing.T, block generate.ResourceBlock) string {
	t.Helper()
	var b strings.Builder
	if err := generate.WriteBlocks(&b, []generate.ResourceBlock{block}); err != nil {
		t.Fatalf("rendering generated device block: %s", err)
	}
	return b.String()
}

// withDeviceName returns a copy of the generated block with name set after mac.
func withDeviceName(block generate.ResourceBlock, name string) generate.ResourceBlock {
	attrs := slices.DeleteFunc(slices.Clone(block.Attributes), func(a generate.Attr) bool { return a.Key == "name" })
	block.Attributes = slices.Insert(attrs, 1, generate.Attr{Key: "name", Value: generate.HCLString(name)})
	return block
}

// importedDeviceRename checks that the plan changes name from the controller's
// value, which is null when the device has no name.
type importedDeviceRename struct{ addr, from, to string }

func (c importedDeviceRename) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != c.addr {
			continue
		}
		before, _ := rc.Change.Before.(map[string]any)
		after, _ := rc.Change.After.(map[string]any)
		var want any
		if c.from != "" {
			want = c.from
		}
		if before["name"] != want || after["name"] != c.to {
			resp.Error = fmt.Errorf("name: got %v -> %v, want %v -> %s", before["name"], after["name"], want, c.to)
		}
		return
	}
	resp.Error = fmt.Errorf("missing plan change for %s", c.addr)
}
