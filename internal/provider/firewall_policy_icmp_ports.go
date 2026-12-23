package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The firewall policy resource validates the ports and ICMP type attributes
// here, next to their validators and plan modifiers.
var _ resource.ResourceWithValidateConfig = &firewallPolicyResource{}

// icmpTypenameValidator checks the form of a controller ICMP type name.
// The controller's list of names is not part of the local API contract, so
// unknown names are left to the controller to reject.
var icmpTypenameValidator = stringvalidator.RegexMatches(
	regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`),
	"must be a controller ICMP type name in upper case, such as ANY or ECHO_REQUEST",
)

// icmpTypenameStatePlanModifier plans an omitted ICMP type from prior state
// while protocol stays the same, so updates of other attributes write back the
// controller's value instead of omitting it.
// When protocol changes, the value stays unknown and is omitted from the
// request, so the controller chooses the type that fits the new protocol.
type icmpTypenameStatePlanModifier struct{}

func (m icmpTypenameStatePlanModifier) Description(_ context.Context) string {
	return "Keeps the prior ICMP type unless protocol changes."
}

func (m icmpTypenameStatePlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m icmpTypenameStatePlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() || req.State.Raw.IsNull() {
		return
	}
	// A configured value stays unknown, so an expression that resolves during
	// apply is not replaced by the prior type and then contradicted by it.
	if req.ConfigValue.IsUnknown() {
		return
	}
	var planned, prior types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("protocol"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("protocol"), &prior)...)
	if resp.Diagnostics.HasError() || planned.IsUnknown() || !planned.Equal(prior) {
		return
	}
	resp.PlanValue = req.StateValue
}

// validateFirewallPolicyPorts requires an explicit SPECIFIC port matching type
// alongside ports.
// port_matching_type carries a static ANY default, and the controller request
// derives SPECIFIC from ports, so a configuration that leaves the type out
// would plan ANY and differ from the applied state on every plan.
func validateFirewallPolicyPorts(ctx context.Context, config tfsdk.Config) diag.Diagnostics {
	var diags diag.Diagnostics
	if config.Raw.IsNull() {
		return diags
	}
	for _, endpoint := range []string{"source", "destination"} {
		var ports types.Set
		diags.Append(config.GetAttribute(ctx, path.Root(endpoint).AtName("ports"), &ports)...)
		if diags.HasError() || ports.IsNull() || ports.IsUnknown() {
			continue
		}
		var matchingType types.String
		diags.Append(config.GetAttribute(ctx, path.Root(endpoint).AtName("port_matching_type"), &matchingType)...)
		if diags.HasError() {
			return diags
		}
		if matchingType.IsUnknown() {
			continue
		}
		if matchingType.ValueString() == "SPECIFIC" {
			continue
		}
		diags.AddAttributeError(
			path.Root(endpoint).AtName("port_matching_type"),
			"Missing Port Matching Type",
			fmt.Sprintf("Set port_matching_type to SPECIFIC in the %s block when ports is set.", endpoint),
		)
	}
	return diags
}

// knownOrNull returns v, or null when v is unknown.
func knownOrNull(v types.String) types.String {
	if v.IsUnknown() {
		return types.StringNull()
	}
	return v
}

func portsModelToAPI(ctx context.Context, s types.Set) []string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	var ports []string
	s.ElementsAs(ctx, &ports, false)
	return ports
}

func portsAPIToModel(ports []string) types.Set {
	if len(ports) == 0 {
		return types.SetNull(types.StringType)
	}
	vals := make([]attr.Value, len(ports))
	for i, p := range ports {
		vals[i] = types.StringValue(p)
	}
	return types.SetValueMust(types.StringType, vals)
}

// firewallPolicyPortsValidator checks that each entry of ports is a port number
// or range and that the set does not hold just one port number, which the
// controller stores like port and reads back as port.
type firewallPolicyPortsValidator struct{}

func (v firewallPolicyPortsValidator) Description(_ context.Context) string {
	return "Each entry must be a port number from 1 to 65535 or a range such as 8000-8100. A single port number belongs in port."
}

func (v firewallPolicyPortsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v firewallPolicyPortsValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	elems := req.ConfigValue.Elements()
	// An empty set sends no port, so the controller returns ports the plan does
	// not hold. Removing the attribute leaves ports unset instead.
	if len(elems) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty Ports",
			"ports must hold at least one port number or range. Remove the attribute to leave ports unset.")
		return
	}
	hasRange := false
	for _, e := range elems {
		s, ok := e.(types.String)
		if !ok {
			continue
		}
		if s.IsUnknown() {
			continue
		}
		if s.IsNull() {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid Port", "A ports entry cannot be null.")
			continue
		}
		isRange, err := parsePortEntry(s.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid Port", fmt.Sprintf("%q: %s.", s.ValueString(), err))
			continue
		}
		hasRange = hasRange || isRange
	}
	if len(elems) == 1 && !hasRange && !resp.Diagnostics.HasError() {
		if s, ok := elems[0].(types.String); ok && !s.IsUnknown() {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid Port",
				"Use port for a single port number. ports takes a list of ports or a range.")
		}
	}
}

// parsePortEntry reports whether s is a range, or an error if s is neither a
// port number nor a range.
func parsePortEntry(s string) (bool, error) {
	start, end, isRange := strings.Cut(s, "-")
	first, err := parsePortNumber(start)
	if err != nil || !isRange {
		return false, err
	}
	last, err := parsePortNumber(end)
	if err != nil {
		return true, err
	}
	if first > last {
		return true, fmt.Errorf("range start must not exceed its end")
	}
	return true, nil
}

func parsePortNumber(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || strconv.Itoa(n) != s || n < 1 || n > 65535 {
		return 0, fmt.Errorf("must be a port number from 1 to 65535 or a range such as 8000-8100")
	}
	return n, nil
}
