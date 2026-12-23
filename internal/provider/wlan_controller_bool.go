package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// keepControllerBool plans a boolean setting the controller owns when the
// attribute is omitted: the prior value on an update, and unknown on a create,
// where the controller has yet to say what the value is.
//
// boolplanmodifier.UseStateForUnknown is not enough for that. It plans an
// omitted attribute as null on create, and the controller then reports a value
// for it, which Terraform rejects with "provider produced inconsistent result
// after apply".
type keepControllerBool struct{}

func (keepControllerBool) Description(_ context.Context) string {
	return "Keeps the controller's value when the attribute is omitted."
}

func (keepControllerBool) MarkdownDescription(_ context.Context) string {
	return "Keeps the controller's value when the attribute is omitted."
}

func (keepControllerBool) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.ConfigValue.IsNull() {
		// Written in configuration, so Terraform owns it.
		return
	}
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		// Nothing to keep: the controller decides, and read records it.
		resp.PlanValue = types.BoolUnknown()
		return
	}
	resp.PlanValue = req.StateValue
}
