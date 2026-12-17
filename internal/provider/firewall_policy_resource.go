package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ resource.Resource                   = &firewallPolicyResource{}
	_ resource.ResourceWithImportState    = &firewallPolicyResource{}
	_ resource.ResourceWithModifyPlan     = &firewallPolicyResource{}
	_ resource.ResourceWithValidateConfig = &firewallPolicyResource{}
)

func NewFirewallPolicyResource() resource.Resource {
	return &firewallPolicyResource{}
}

type firewallPolicyResource struct {
	client *Client
}

type firewallPolicyResourceModel struct {
	ID                  types.String `tfsdk:"id"`
	Site                types.String `tfsdk:"site"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Action              types.String `tfsdk:"action"`
	IPVersion           types.String `tfsdk:"ip_version"`
	Protocol            types.String `tfsdk:"protocol"`
	ConnectionStateType types.String `tfsdk:"connection_state_type"`
	ConnectionStates    types.Set    `tfsdk:"connection_states"`
	MatchIPSec          types.Bool   `tfsdk:"match_ipsec"`
	Logging             types.Bool   `tfsdk:"logging"`
	CreateAllowRespond  types.Bool   `tfsdk:"create_allow_respond"`
	Index               types.Int64  `tfsdk:"index"`
	Source              types.Object `tfsdk:"source"`
	Destination         types.Object `tfsdk:"destination"`
	Schedule            types.Object `tfsdk:"schedule"`
}

type firewallPolicyEndpointModel struct {
	ZoneID             types.String `tfsdk:"zone_id"`
	IPs                types.Set    `tfsdk:"ips"`
	MACAddresses       types.Set    `tfsdk:"mac_addresses"`
	NetworkIDs         types.Set    `tfsdk:"network_ids"`
	DeviceIDs          types.Set    `tfsdk:"device_ids"`
	PortMatchingType   types.String `tfsdk:"port_matching_type"`
	Port               types.Int64  `tfsdk:"port"`
	PortGroupID        types.String `tfsdk:"port_group_id"`
	MatchOppositePorts types.Bool   `tfsdk:"match_opposite_ports"`
	MatchOppositeIPs   types.Bool   `tfsdk:"match_opposite_ips"`
}

type firewallPolicyScheduleModel struct {
	Mode           types.String `tfsdk:"mode"`
	Date           types.String `tfsdk:"date"`
	TimeAllDay     types.Bool   `tfsdk:"time_all_day"`
	TimeRangeStart types.String `tfsdk:"time_range_start"`
	TimeRangeEnd   types.String `tfsdk:"time_range_end"`
	RepeatOnDays   types.Set    `tfsdk:"repeat_on_days"`
	DateStart      types.String `tfsdk:"date_start"`
	DateEnd        types.String `tfsdk:"date_end"`
}

// endpointAttrTypes defines the attribute types for source/destination nested objects.
var endpointAttrTypes = map[string]attr.Type{
	"zone_id":              types.StringType,
	"ips":                  types.SetType{ElemType: types.StringType},
	"mac_addresses":        types.SetType{ElemType: types.StringType},
	"network_ids":          types.SetType{ElemType: types.StringType},
	"device_ids":           types.SetType{ElemType: types.StringType},
	"port_matching_type":   types.StringType,
	"port":                 types.Int64Type,
	"port_group_id":        types.StringType,
	"match_opposite_ports": types.BoolType,
	"match_opposite_ips":   types.BoolType,
}

// scheduleAttrTypes defines the attribute types for the schedule nested object.
var scheduleAttrTypes = map[string]attr.Type{
	"mode":             types.StringType,
	"date":             types.StringType,
	"time_all_day":     types.BoolType,
	"time_range_start": types.StringType,
	"time_range_end":   types.StringType,
	"repeat_on_days":   types.SetType{ElemType: types.StringType},
	"date_start":       types.StringType,
	"date_end":         types.StringType,
}

func (r *firewallPolicyResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_firewall_policy"
}

func (r *firewallPolicyResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	endpointAttributes := map[string]schema.Attribute{
		"zone_id": schema.StringAttribute{
			MarkdownDescription: "The ID of the firewall zone.",
			Required:            true,
		},
		"ips": schema.SetAttribute{
			MarkdownDescription: "IP addresses or CIDR ranges to match.",
			ElementType:         types.StringType,
			Optional:            true,
		},
		"mac_addresses": schema.SetAttribute{
			MarkdownDescription: "MAC addresses to match.",
			ElementType:         types.StringType,
			Optional:            true,
		},
		"network_ids": schema.SetAttribute{
			MarkdownDescription: "Network IDs to match.",
			ElementType:         types.StringType,
			Optional:            true,
		},
		"device_ids": schema.SetAttribute{
			MarkdownDescription: "Client device MAC addresses to match. Use the `mac` attribute from `terrifi_client_device` resources. Only supported in `source`; in `destination`, use `ips` with the clients' IP addresses or `network_ids` instead.",
			ElementType:         types.StringType,
			Optional:            true,
		},
		"port_matching_type": schema.StringAttribute{
			MarkdownDescription: "Port matching type. Valid values: `ANY`, `SPECIFIC`, `OBJECT`. When omitted, it is `OBJECT` if `port_group_id` is set, `SPECIFIC` if only `port` is set, and `ANY` otherwise.",
			Optional:            true,
			Computed:            true,
			Validators: []validator.String{
				stringvalidator.OneOf("ANY", "SPECIFIC", "OBJECT"),
			},
		},
		"port": schema.Int64Attribute{
			MarkdownDescription: "Specific port number to match (when `port_matching_type` is `SPECIFIC`).",
			Optional:            true,
		},
		"port_group_id": schema.StringAttribute{
			MarkdownDescription: "Port group ID to match (when `port_matching_type` is `OBJECT`).",
			Optional:            true,
		},
		"match_opposite_ports": schema.BoolAttribute{
			MarkdownDescription: "Inverts port matching. When `true` and action is `ALLOW`, all ports except the specified ones are allowed. When `true` and action is `BLOCK`, all ports except the specified ones are blocked.",
			Optional:            true,
		},
		"match_opposite_ips": schema.BoolAttribute{
			MarkdownDescription: "Inverts the match on `ips` or `network_ids`. When `true` and action is `ALLOW`, everything except the specified IPs or networks is allowed. When `true` and action is `BLOCK`, everything except the specified IPs or networks is blocked.",
			Optional:            true,
		},
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a firewall policy on the UniFi controller. Firewall policies define traffic rules between firewall zones.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the firewall policy.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"site": schema.StringAttribute{
				MarkdownDescription: "The site to associate the firewall policy with. Defaults to the provider site.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the firewall policy.",
				Required:            true,
			},

			"description": schema.StringAttribute{
				MarkdownDescription: "A description of the firewall policy.",
				Optional:            true,
			},

			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the firewall policy is enabled. Default: `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},

			"action": schema.StringAttribute{
				MarkdownDescription: "The action to take when traffic matches this policy. Valid values: `ALLOW`, `BLOCK`, `REJECT`.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.OneOf("ALLOW", "BLOCK", "REJECT"),
				},
			},

			"ip_version": schema.StringAttribute{
				MarkdownDescription: "IP version to match. Valid values: `BOTH`, `IPV4`, `IPV6`. Default: `BOTH`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("BOTH"),
				Validators: []validator.String{
					stringvalidator.OneOf("BOTH", "IPV4", "IPV6"),
				},
			},

			"protocol": schema.StringAttribute{
				MarkdownDescription: "Protocol to match. Valid values: `all`, `tcp`, `udp`, `tcp_udp`, `icmp`, `icmpv6`. Default: `all`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("all"),
				Validators: []validator.String{
					stringvalidator.OneOf("all", "tcp", "udp", "tcp_udp", "icmp", "icmpv6"),
				},
			},

			"connection_state_type": schema.StringAttribute{
				MarkdownDescription: "Connection state type. Valid values: `ALL`, `RESPOND_ONLY`, `CUSTOM`. When set to `CUSTOM`, specify individual states via `connection_states`. Default: `ALL`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("ALL"),
				Validators: []validator.String{
					stringvalidator.OneOf("ALL", "RESPOND_ONLY", "CUSTOM"),
				},
			},

			"connection_states": schema.SetAttribute{
				MarkdownDescription: "Set of connection states to match (e.g. `NEW`, `ESTABLISHED`, `RELATED`, `INVALID`).",
				ElementType:         types.StringType,
				Optional:            true,
			},

			"match_ipsec": schema.BoolAttribute{
				MarkdownDescription: "Whether to match IPsec traffic. Default: `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},

			"logging": schema.BoolAttribute{
				MarkdownDescription: "Whether to enable syslog logging for matched traffic. Default: `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},

			"create_allow_respond": schema.BoolAttribute{
				MarkdownDescription: "Whether to automatically create a corresponding allow-respond rule. Not supported when the destination zone is the external zone — UniFi handles WAN return traffic at the stateful firewall level automatically. Default: `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},

			"index": schema.Int64Attribute{
				MarkdownDescription: "The ordering index of the policy, assigned by the controller.",
				Computed:            true,
			},
		},

		Blocks: map[string]schema.Block{
			"source": schema.SingleNestedBlock{
				MarkdownDescription: "Source endpoint configuration for the firewall policy.",
				Attributes:          endpointAttributes,
			},

			"destination": schema.SingleNestedBlock{
				MarkdownDescription: "Destination endpoint configuration for the firewall policy.",
				Attributes:          endpointAttributes,
			},

			"schedule": schema.SingleNestedBlock{
				MarkdownDescription: "Schedule configuration for when this policy is active.",
				Validators:          []validator.Object{scheduleCustomRequiresDatesValidator{}},
				Attributes: map[string]schema.Attribute{
					"mode": schema.StringAttribute{
						MarkdownDescription: "Schedule mode. Valid values: `ALWAYS`, `EVERY_DAY`, `EVERY_WEEK`, `ONE_TIME_ONLY`, `CUSTOM`.",
						Optional:            true,
						Validators: []validator.String{
							stringvalidator.OneOf("ALWAYS", "EVERY_DAY", "EVERY_WEEK", "ONE_TIME_ONLY", "CUSTOM"),
						},
					},
					"date": schema.StringAttribute{
						MarkdownDescription: "Date for one-time schedules.",
						Optional:            true,
					},
					"time_all_day": schema.BoolAttribute{
						MarkdownDescription: "Whether the schedule applies all day.",
						Optional:            true,
					},
					"time_range_start": schema.StringAttribute{
						MarkdownDescription: "Start time for the schedule (e.g. `08:00`).",
						Optional:            true,
					},
					"time_range_end": schema.StringAttribute{
						MarkdownDescription: "End time for the schedule (e.g. `17:00`).",
						Optional:            true,
					},
					"repeat_on_days": schema.SetAttribute{
						MarkdownDescription: "Days of the week to repeat on. Valid values: `mon`, `tue`, `wed`, `thu`, `fri`, `sat`, `sun`.",
						ElementType:         types.StringType,
						Optional:            true,
					},
					"date_start": schema.StringAttribute{
						MarkdownDescription: "Start date of the schedule range (e.g. `2026-01-01`). Required for `CUSTOM` mode.",
						Optional:            true,
					},
					"date_end": schema.StringAttribute{
						MarkdownDescription: "End date of the schedule range (e.g. `2026-12-31`). Required for `CUSTOM` mode.",
						Optional:            true,
					},
				},
			},
		},
	}
}

func (r *firewallPolicyResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *Client, got: %T.", req.ProviderData),
		)
		return
	}

	r.client = client
}

func (r *firewallPolicyResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan firewallPolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(plan.Site)
	policy := r.modelToAPI(ctx, &plan)
	schedReq := scheduleModelToRequest(ctx, &plan)

	created, err := r.client.CreateFirewallPolicy(ctx, site, policy, schedReq)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Firewall Policy", err.Error())
		return
	}
	policy.ID = created.ID
	// Retain the created ID if asynchronous verification fails or is cancelled.
	createdState := plan
	r.apiToModel(created, &createdState, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &createdState)...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err = r.settleFreshNetworkPolicy(ctx, site, policy, schedReq, created)
	if err != nil {
		resp.Diagnostics.AddError("Error Verifying Firewall Policy", err.Error())
		return
	}

	r.apiToModel(created, &plan, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *firewallPolicyResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var state firewallPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(state.Site)

	full, err := r.client.GetFirewallPolicy(ctx, site, state.ID.ValueString())
	if err != nil {
		if _, ok := err.(*unifi.NotFoundError); ok {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Firewall Policy",
			fmt.Sprintf("Could not read firewall policy %s: %s", state.ID.ValueString(), err.Error()),
		)
		return
	}

	r.apiToModel(full, &state, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *firewallPolicyResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var state, plan firewallPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyPlanToState(&plan, &state)

	site := r.client.SiteOrDefault(state.Site)
	policy := r.modelToAPI(ctx, &state)
	policy.ID = state.ID.ValueString()
	schedReq := scheduleModelToRequest(ctx, &state)

	updated, err := r.client.UpdateFirewallPolicy(ctx, site, policy, schedReq)
	if err != nil {
		resp.Diagnostics.AddError("Error Updating Firewall Policy", err.Error())
		return
	}
	updated, err = r.settleFreshNetworkPolicy(ctx, site, policy, schedReq, updated)
	if err != nil {
		resp.Diagnostics.AddError("Error Verifying Firewall Policy", err.Error())
		return
	}

	r.apiToModel(updated, &state, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *firewallPolicyResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var state firewallPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(state.Site)

	err := r.client.DeleteFirewallPolicy(ctx, site, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error Deleting Firewall Policy", err.Error())
	}
}

func (r *firewallPolicyResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	parts := strings.SplitN(req.ID, ":", 2)

	if len(parts) == 2 {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("site"), parts[0])...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
		return
	}

	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *firewallPolicyResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	resp.Diagnostics.Append(validateDestinationDeviceIDs(ctx, req.Config)...)
}

// destinationDeviceIDsPath is the configuration path of destination.device_ids.
var destinationDeviceIDsPath = path.Root("destination").AtName("device_ids")

// validateDestinationDeviceIDs rejects device_ids in the destination block.
// The controller accepts client matching (matching_target CLIENT) only for the
// policy source, so a destination with device_ids would fail at apply time.
// A wholly unknown value is skipped because it may still resolve to null;
// ModifyPlan repeats this check once the value is known.
func validateDestinationDeviceIDs(ctx context.Context, config tfsdk.Config) diag.Diagnostics {
	var deviceIDs types.Set
	diags := config.GetAttribute(ctx, destinationDeviceIDsPath, &deviceIDs)
	if diags.HasError() || deviceIDs.IsNull() || deviceIDs.IsUnknown() {
		return diags
	}
	diags.AddAttributeError(
		destinationDeviceIDsPath,
		"Unsupported Attribute Configuration",
		"device_ids is only supported in source. "+
			"The UniFi controller cannot match client devices in a firewall policy destination. "+
			"To match specific clients in destination, use destination.ips with the clients' IP addresses "+
			"(for example, the fixed_ip of a terrifi_client_device), or use destination.network_ids to match their networks.",
	)
	return diags
}

func (r *firewallPolicyResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	// Nothing to plan during destroy.
	if req.Plan.Raw.IsNull() {
		return
	}

	// Port matching derivation needs only the config and plan, so it runs
	// before the provider-dependent checks below.
	for _, endpoint := range []string{"source", "destination"} {
		resp.Diagnostics.Append(planPortMatchingType(ctx, req, resp, endpoint)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// Skip if provider not yet configured.
	if r.client == nil {
		return
	}

	var plan firewallPolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Re-check values that were unknown during ValidateConfig.
	resp.Diagnostics.Append(validateDestinationDeviceIDs(ctx, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only validate when create_allow_respond is explicitly true.
	if plan.CreateAllowRespond.IsNull() || plan.CreateAllowRespond.IsUnknown() || !plan.CreateAllowRespond.ValueBool() {
		return
	}

	// Skip if destination or its zone_id is unknown (e.g. zone not yet created).
	if plan.Destination.IsNull() || plan.Destination.IsUnknown() {
		return
	}

	var dst firewallPolicyEndpointModel
	plan.Destination.As(ctx, &dst, basetypes.ObjectAsOptions{})

	if dst.ZoneID.IsNull() || dst.ZoneID.IsUnknown() {
		return
	}

	site := r.client.SiteOrDefault(plan.Site)
	zone, err := r.client.GetFirewallZone(ctx, site, dst.ZoneID.ValueString())
	if err != nil {
		// Zone lookup failed — skip provider-side validation and let the API respond.
		return
	}

	if zone.ZoneKey == "external" {
		resp.Diagnostics.AddAttributeError(
			path.Root("create_allow_respond"),
			"Unsupported Attribute Configuration",
			"create_allow_respond is not supported for policies targeting the external zone. "+
				"UniFi handles WAN return traffic at the stateful firewall level automatically.",
		)
	}
}

// planPortMatchingType sets the planned port_matching_type of the given
// endpoint block when the configuration omits it.
// The attribute carries no schema default on purpose: a static default makes
// the plan differ from the applied state whenever port or port_group_id comes
// out at another value, and for any plan that differs the framework then marks
// every computed attribute with a null configuration value, including index, as
// unknown. ModifyPlan runs after that pass, so the policy would come back with
// a non-empty plan right after a clean apply.
// The controller request derives SPECIFIC from port and OBJECT from
// port_group_id (see unifi.ResolvePortMatchingType), so the plan derives the
// same value here.
// An explicitly configured value, including an unknown one, is kept as is.
func planPortMatchingType(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, endpoint string) diag.Diagnostics {
	var diags diag.Diagnostics
	var configured types.Object
	diags.Append(req.Config.GetAttribute(ctx, path.Root(endpoint), &configured)...)
	if diags.HasError() || configured.IsNull() || configured.IsUnknown() {
		return diags
	}

	var configType, portGroupID types.String
	var port types.Int64
	typePath := path.Root(endpoint).AtName("port_matching_type")
	diags.Append(req.Config.GetAttribute(ctx, typePath, &configType)...)
	diags.Append(resp.Plan.GetAttribute(ctx, path.Root(endpoint).AtName("port"), &port)...)
	diags.Append(resp.Plan.GetAttribute(ctx, path.Root(endpoint).AtName("port_group_id"), &portGroupID)...)
	if diags.HasError() || !configType.IsNull() {
		return diags
	}

	diags.Append(resp.Plan.SetAttribute(ctx, typePath, derivePortMatchingType(port, portGroupID))...)
	return diags
}

// derivePortMatchingType returns the port_matching_type the controller request
// will use for the given port and port_group_id, mirroring
// unifi.ResolvePortMatchingType: a port group wins over a port.
// It returns an unknown value when the outcome depends on an unknown input,
// and ANY when neither is set.
func derivePortMatchingType(port types.Int64, portGroupID types.String) types.String {
	switch {
	case portGroupID.IsUnknown():
		return types.StringUnknown()
	case portGroupID.ValueString() != "":
		return types.StringValue("OBJECT")
	case port.IsUnknown():
		return types.StringUnknown()
	case !port.IsNull():
		return types.StringValue("SPECIFIC")
	default:
		return types.StringValue("ANY")
	}
}

// ---------------------------------------------------------------------------
// Helper methods
// ---------------------------------------------------------------------------

func (r *firewallPolicyResource) applyPlanToState(plan, state *firewallPolicyResourceModel) {
	if !plan.Name.IsUnknown() {
		state.Name = plan.Name
	}
	// For optional-only fields (no Computed/Default), null means the user removed
	// the field. Propagate null so the API receives a cleared value instead of the
	// stale state value, which would cause a "provider produced inconsistent result"
	// error when the API echoes the old value back.
	if !plan.Description.IsUnknown() {
		state.Description = plan.Description
	}
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		state.Enabled = plan.Enabled
	}
	if !plan.Action.IsUnknown() {
		state.Action = plan.Action
	}
	if !plan.IPVersion.IsNull() && !plan.IPVersion.IsUnknown() {
		state.IPVersion = plan.IPVersion
	}
	if !plan.Protocol.IsNull() && !plan.Protocol.IsUnknown() {
		state.Protocol = plan.Protocol
	}
	if !plan.ConnectionStateType.IsNull() && !plan.ConnectionStateType.IsUnknown() {
		state.ConnectionStateType = plan.ConnectionStateType
	}
	if !plan.ConnectionStates.IsUnknown() {
		state.ConnectionStates = plan.ConnectionStates
	}
	if !plan.MatchIPSec.IsUnknown() {
		state.MatchIPSec = plan.MatchIPSec
	}
	if !plan.Logging.IsUnknown() {
		state.Logging = plan.Logging
	}
	if !plan.CreateAllowRespond.IsUnknown() {
		state.CreateAllowRespond = plan.CreateAllowRespond
	}
	if !plan.Index.IsNull() && !plan.Index.IsUnknown() {
		state.Index = plan.Index
	}
	if !plan.Source.IsUnknown() {
		state.Source = plan.Source
	}
	if !plan.Destination.IsUnknown() {
		state.Destination = plan.Destination
	}
	if !plan.Schedule.IsUnknown() {
		state.Schedule = plan.Schedule
	}
}

func (r *firewallPolicyResource) modelToAPI(ctx context.Context, m *firewallPolicyResourceModel) *unifi.FirewallPolicy {
	policy := &unifi.FirewallPolicy{
		Name:                m.Name.ValueString(),
		Description:         m.Description.ValueString(),
		Enabled:             m.Enabled.ValueBool(),
		Action:              m.Action.ValueString(),
		IPVersion:           m.IPVersion.ValueString(),
		Protocol:            m.Protocol.ValueString(),
		ConnectionStateType: m.ConnectionStateType.ValueString(),
		Logging:             m.Logging.ValueBool(),
		MatchIPSec:          m.MatchIPSec.ValueBool(),
		CreateAllowRespond:  m.CreateAllowRespond.ValueBool(),
	}

	if !m.Index.IsNull() && !m.Index.IsUnknown() {
		v := m.Index.ValueInt64()
		policy.Index = &v
	}

	if !m.ConnectionStates.IsNull() && !m.ConnectionStates.IsUnknown() {
		var states []string
		m.ConnectionStates.ElementsAs(ctx, &states, false)
		policy.ConnectionStates = states
	}

	if !m.Source.IsNull() && !m.Source.IsUnknown() {
		var src firewallPolicyEndpointModel
		m.Source.As(ctx, &src, basetypes.ObjectAsOptions{})
		policy.Source = endpointModelToAPI(ctx, &src)
	}

	if !m.Destination.IsNull() && !m.Destination.IsUnknown() {
		var dst firewallPolicyEndpointModel
		m.Destination.As(ctx, &dst, basetypes.ObjectAsOptions{})
		policy.Destination = destinationModelToAPI(ctx, &dst)
	}

	if !m.Schedule.IsNull() && !m.Schedule.IsUnknown() {
		var sched firewallPolicyScheduleModel
		m.Schedule.As(ctx, &sched, basetypes.ObjectAsOptions{})
		policy.Schedule = scheduleModelToAPI(ctx, &sched)
	}

	return policy
}

func endpointModelToAPI(ctx context.Context, m *firewallPolicyEndpointModel) *unifi.FirewallPolicySource {
	ep := &unifi.FirewallPolicySource{
		ZoneID:             m.ZoneID.ValueString(),
		PortMatchingType:   m.PortMatchingType.ValueString(),
		PortGroupID:        m.PortGroupID.ValueString(),
		MatchOppositePorts: m.MatchOppositePorts.ValueBool(),
		MatchOppositeIPs:   m.MatchOppositeIPs.ValueBool(),
	}

	if !m.Port.IsNull() && !m.Port.IsUnknown() {
		v := m.Port.ValueInt64()
		ep.Port = &v
	}

	ep.MatchingTarget, ep.IPs = resolveMatchingTarget(ctx, m)

	return ep
}

func destinationModelToAPI(ctx context.Context, m *firewallPolicyEndpointModel) *unifi.FirewallPolicyDestination {
	ep := &unifi.FirewallPolicyDestination{
		ZoneID:             m.ZoneID.ValueString(),
		PortMatchingType:   m.PortMatchingType.ValueString(),
		PortGroupID:        m.PortGroupID.ValueString(),
		MatchOppositePorts: m.MatchOppositePorts.ValueBool(),
		MatchOppositeIPs:   m.MatchOppositeIPs.ValueBool(),
	}

	if !m.Port.IsNull() && !m.Port.IsUnknown() {
		v := m.Port.ValueInt64()
		ep.Port = &v
	}

	ep.MatchingTarget, ep.IPs = resolveMatchingTarget(ctx, m)

	return ep
}

// resolveMatchingTarget derives the API matching_target and ips values from the
// typed endpoint fields. Exactly one of ips, mac_addresses, network_ids, or
// device_ids should be set. If none is set, matching_target is ANY.
func resolveMatchingTarget(ctx context.Context, m *firewallPolicyEndpointModel) (string, []string) {
	type targetField struct {
		field  types.Set
		target string
	}
	for _, tf := range []targetField{
		{m.IPs, "IP"},
		{m.MACAddresses, "MAC"},
		{m.NetworkIDs, "NETWORK"},
		{m.DeviceIDs, "CLIENT"},
	} {
		if !tf.field.IsNull() && !tf.field.IsUnknown() {
			var vals []string
			tf.field.ElementsAs(ctx, &vals, false)
			return tf.target, vals
		}
	}
	return "ANY", nil
}

func scheduleModelToAPI(ctx context.Context, m *firewallPolicyScheduleModel) *unifi.FirewallPolicySchedule {
	sched := &unifi.FirewallPolicySchedule{
		Mode:           m.Mode.ValueString(),
		Date:           m.Date.ValueString(),
		TimeAllDay:     m.TimeAllDay.ValueBool(),
		TimeRangeStart: m.TimeRangeStart.ValueString(),
		TimeRangeEnd:   m.TimeRangeEnd.ValueString(),
	}

	if !m.RepeatOnDays.IsNull() && !m.RepeatOnDays.IsUnknown() {
		var days []string
		m.RepeatOnDays.ElementsAs(ctx, &days, false)
		sched.RepeatOnDays = days
	}

	return sched
}

func scheduleModelToRequest(ctx context.Context, m *firewallPolicyResourceModel) *unifi.FirewallPolicyScheduleRequest {
	if m.Schedule.IsNull() || m.Schedule.IsUnknown() {
		return nil
	}
	var sched firewallPolicyScheduleModel
	m.Schedule.As(ctx, &sched, basetypes.ObjectAsOptions{})

	req := &unifi.FirewallPolicyScheduleRequest{
		Mode:           sched.Mode.ValueString(),
		Date:           sched.Date.ValueString(),
		TimeRangeStart: sched.TimeRangeStart.ValueString(),
		TimeRangeEnd:   sched.TimeRangeEnd.ValueString(),
		DateStart:      sched.DateStart.ValueString(),
		DateEnd:        sched.DateEnd.ValueString(),
	}
	if sched.TimeAllDay.ValueBool() {
		req.TimeAllDay = unifi.BoolPtr(true)
	}
	if !sched.RepeatOnDays.IsNull() && !sched.RepeatOnDays.IsUnknown() {
		var days []string
		sched.RepeatOnDays.ElementsAs(ctx, &days, false)
		req.RepeatOnDays = days
	}
	return req
}

func (r *firewallPolicyResource) apiToModel(full *unifi.FirewallPolicyFull, m *firewallPolicyResourceModel, site string) {
	policy := full.FirewallPolicy
	m.ID = types.StringValue(policy.ID)
	m.Site = types.StringValue(site)
	m.Name = types.StringValue(policy.Name)

	if policy.Description != "" {
		m.Description = types.StringValue(policy.Description)
	} else {
		m.Description = types.StringNull()
	}

	m.Enabled = types.BoolValue(policy.Enabled)
	m.Action = types.StringValue(policy.Action)

	if policy.IPVersion != "" {
		m.IPVersion = types.StringValue(policy.IPVersion)
	} else {
		m.IPVersion = types.StringValue("BOTH")
	}

	if policy.Protocol != "" {
		m.Protocol = types.StringValue(policy.Protocol)
	} else {
		m.Protocol = types.StringValue("all")
	}

	if policy.ConnectionStateType != "" {
		m.ConnectionStateType = types.StringValue(policy.ConnectionStateType)
	} else {
		m.ConnectionStateType = types.StringValue("ALL")
	}

	// Only propagate connection_states when the type is CUSTOM or RESPOND_ONLY.
	// When ALL, the API may still return stale states from a prior config, so
	// we discard them to avoid spurious diffs.
	if m.ConnectionStateType.ValueString() != "ALL" && len(policy.ConnectionStates) > 0 {
		vals := make([]attr.Value, len(policy.ConnectionStates))
		for i, s := range policy.ConnectionStates {
			vals[i] = types.StringValue(s)
		}
		m.ConnectionStates = types.SetValueMust(types.StringType, vals)
	} else {
		m.ConnectionStates = types.SetNull(types.StringType)
	}

	m.MatchIPSec = types.BoolValue(policy.MatchIPSec)
	m.Logging = types.BoolValue(policy.Logging)
	m.CreateAllowRespond = types.BoolValue(policy.CreateAllowRespond)

	if policy.Index != nil {
		m.Index = types.Int64Value(*policy.Index)
	} else {
		m.Index = types.Int64Null()
	}

	if policy.Source != nil {
		m.Source = endpointAPIToModel(policy.Source)
	} else {
		m.Source = types.ObjectNull(endpointAttrTypes)
	}

	if policy.Destination != nil {
		m.Destination = destinationAPIToModel(policy.Destination)
	} else {
		m.Destination = types.ObjectNull(endpointAttrTypes)
	}

	if full.RawSchedule != nil && !isDefaultSchedule(full.RawSchedule) {
		m.Schedule = scheduleAPIToModel(full.RawSchedule)
	} else {
		m.Schedule = types.ObjectNull(scheduleAttrTypes)
	}
}

func boolValueOrNull(b bool) types.Bool {
	if b {
		return types.BoolValue(true)
	}
	return types.BoolNull()
}

func endpointAPIToModel(src *unifi.FirewallPolicySource) types.Object {
	attrs := map[string]attr.Value{
		"zone_id":              types.StringValue(src.ZoneID),
		"port_matching_type":   stringValueOrNull(src.PortMatchingType),
		"port_group_id":        stringValueOrNull(src.PortGroupID),
		"match_opposite_ports": boolValueOrNull(src.MatchOppositePorts),
		"match_opposite_ips":   boolValueOrNull(src.MatchOppositeIPs),
	}

	if src.Port != nil {
		attrs["port"] = types.Int64Value(*src.Port)
	} else {
		attrs["port"] = types.Int64Null()
	}

	populateTypedEndpointFields(attrs, src.MatchingTarget, src.IPs)

	return types.ObjectValueMust(endpointAttrTypes, attrs)
}

func destinationAPIToModel(dst *unifi.FirewallPolicyDestination) types.Object {
	attrs := map[string]attr.Value{
		"zone_id":              types.StringValue(dst.ZoneID),
		"port_matching_type":   stringValueOrNull(dst.PortMatchingType),
		"port_group_id":        stringValueOrNull(dst.PortGroupID),
		"match_opposite_ports": boolValueOrNull(dst.MatchOppositePorts),
		"match_opposite_ips":   boolValueOrNull(dst.MatchOppositeIPs),
	}

	if dst.Port != nil {
		attrs["port"] = types.Int64Value(*dst.Port)
	} else {
		attrs["port"] = types.Int64Null()
	}

	populateTypedEndpointFields(attrs, dst.MatchingTarget, dst.IPs)

	return types.ObjectValueMust(endpointAttrTypes, attrs)
}

// populateTypedEndpointFields sets the correct typed field (ips, mac_addresses,
// network_ids, device_ids) based on the API's matching_target value, and sets
// the others to null.
func populateTypedEndpointFields(attrs map[string]attr.Value, matchingTarget string, ips []string) {
	setType := types.SetType{ElemType: types.StringType}
	nullSet := types.SetNull(types.StringType)

	// Default: all null.
	attrs["ips"] = nullSet
	attrs["mac_addresses"] = nullSet
	attrs["network_ids"] = nullSet
	attrs["device_ids"] = nullSet

	if ips == nil {
		return
	}

	vals := make([]attr.Value, len(ips))
	for i, v := range ips {
		vals[i] = types.StringValue(v)
	}
	sv := types.SetValueMust(setType.ElemType, vals)

	switch matchingTarget {
	case "IP":
		attrs["ips"] = sv
	case "IID", "MAC":
		attrs["mac_addresses"] = sv
	case "NETWORK":
		attrs["network_ids"] = sv
	case "CLIENT":
		attrs["device_ids"] = sv
	default:
		// ANY or unknown — leave all null.
	}
}

func scheduleAPIToModel(sched *unifi.FirewallPolicyScheduleRequest) types.Object {
	timeAllDay := false
	if sched.TimeAllDay != nil {
		timeAllDay = *sched.TimeAllDay
	}
	attrs := map[string]attr.Value{
		"mode":             stringValueOrNull(sched.Mode),
		"date":             stringValueOrNull(sched.Date),
		"time_all_day":     boolValueOrNull(timeAllDay),
		"time_range_start": stringValueOrNull(sched.TimeRangeStart),
		"time_range_end":   stringValueOrNull(sched.TimeRangeEnd),
		"date_start":       stringValueOrNull(sched.DateStart),
		"date_end":         stringValueOrNull(sched.DateEnd),
	}

	if sched.RepeatOnDays != nil {
		vals := make([]attr.Value, len(sched.RepeatOnDays))
		for i, d := range sched.RepeatOnDays {
			vals[i] = types.StringValue(d)
		}
		attrs["repeat_on_days"] = types.SetValueMust(types.StringType, vals)
	} else {
		attrs["repeat_on_days"] = types.SetNull(types.StringType)
	}

	return types.ObjectValueMust(scheduleAttrTypes, attrs)
}

func stringValueOrNull(s string) types.String {
	if s != "" {
		return types.StringValue(s)
	}
	return types.StringNull()
}

// isDefaultSchedule returns true when the schedule is the API's default
// (mode=ALWAYS with no other fields set). We treat this as "no schedule
// configured" so that omitting the schedule block doesn't cause drift.
// scheduleCustomRequiresDatesValidator enforces that date_start and date_end are
// set whenever schedule mode is CUSTOM.
type scheduleCustomRequiresDatesValidator struct{}

func (v scheduleCustomRequiresDatesValidator) Description(_ context.Context) string {
	return "When mode is CUSTOM, date_start and date_end are required."
}

func (v scheduleCustomRequiresDatesValidator) MarkdownDescription(_ context.Context) string {
	return "When `mode` is `CUSTOM`, `date_start` and `date_end` are required."
}

func (v scheduleCustomRequiresDatesValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var sched firewallPolicyScheduleModel
	resp.Diagnostics.Append(req.ConfigValue.As(ctx, &sched, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	if sched.Mode.ValueString() != "CUSTOM" {
		return
	}
	if sched.DateStart.IsNull() || sched.DateStart.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path.AtName("date_start"),
			"Missing Required Attribute",
			"date_start is required when schedule mode is CUSTOM.",
		)
	}
	if sched.DateEnd.IsNull() || sched.DateEnd.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path.AtName("date_end"),
			"Missing Required Attribute",
			"date_end is required when schedule mode is CUSTOM.",
		)
	}
}

func isDefaultSchedule(s *unifi.FirewallPolicyScheduleRequest) bool {
	timeAllDay := s.TimeAllDay != nil && *s.TimeAllDay
	return s.Mode == "ALWAYS" &&
		s.Date == "" &&
		!timeAllDay &&
		s.TimeRangeStart == "" &&
		s.TimeRangeEnd == "" &&
		len(s.RepeatOnDays) == 0 &&
		s.DateStart == "" &&
		s.DateEnd == ""
}
