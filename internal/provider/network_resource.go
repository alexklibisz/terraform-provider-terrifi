package provider

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &networkResource{}
	_ resource.ResourceWithImportState    = &networkResource{}
	_ resource.ResourceWithModifyPlan     = &networkResource{}
	_ resource.ResourceWithValidateConfig = &networkResource{}
)

// networkDeleteMu serializes network deletes. On delete, the controller
// removes the network's ID from every port profile's exclude list, and when
// several networks are deleted concurrently some of those removals are lost,
// leaving IDs of deleted networks behind (observed on UniFi OS 5.1 / Network
// 10.x).
var networkDeleteMu sync.Mutex

func NewNetworkResource() resource.Resource {
	return &networkResource{}
}

type networkResource struct {
	client *Client
}

type networkResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Site                  types.String `tfsdk:"site"`
	Name                  types.String `tfsdk:"name"`
	Purpose               types.String `tfsdk:"purpose"`
	VLANId                types.Int64  `tfsdk:"vlan_id"`
	Subnet                types.String `tfsdk:"subnet"`
	NetworkGroup          types.String `tfsdk:"network_group"`
	DHCPEnabled           types.Bool   `tfsdk:"dhcp_enabled"`
	DHCPStart             types.String `tfsdk:"dhcp_start"`
	DHCPStop              types.String `tfsdk:"dhcp_stop"`
	DHCPLease             types.Int64  `tfsdk:"dhcp_lease"`
	DHCPDns               types.List   `tfsdk:"dhcp_dns"`
	InternetAccessEnabled types.Bool   `tfsdk:"internet_access_enabled"`
	DomainName            types.String `tfsdk:"domain_name"`
	DHCPBootEnabled       types.Bool   `tfsdk:"dhcp_boot_enabled"`
	DHCPBootServer        types.String `tfsdk:"dhcp_boot_server"`
	DHCPBootFilename      types.String `tfsdk:"dhcp_boot_filename"`
}

func (r *networkResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_network"
}

func (r *networkResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a network on the UniFi controller.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the network.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"site": schema.StringAttribute{
				MarkdownDescription: "The site to associate the network with. Defaults to the provider site.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the network.",
				Required:            true,
			},

			"purpose": schema.StringAttribute{
				MarkdownDescription: "The purpose of the network. One of: `corporate`, `vlan-only`.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf("corporate", "vlan-only"),
				},
			},

			"vlan_id": schema.Int64Attribute{
				MarkdownDescription: "The VLAN ID for the network. Must be between 2 and 4095.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(2, 4095),
				},
			},

			"subnet": schema.StringAttribute{
				MarkdownDescription: "The subnet for the network in CIDR notation (e.g., `192.168.33.0/24`).",
				Optional:            true,
			},

			"network_group": schema.StringAttribute{
				MarkdownDescription: "The network group. Default: `LAN`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("LAN"),
			},

			"dhcp_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether DHCP is enabled on this network. Default: `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},

			"dhcp_start": schema.StringAttribute{
				MarkdownDescription: "The starting IP address for the DHCP pool.",
				Optional:            true,
				Computed:            true,
			},

			"dhcp_stop": schema.StringAttribute{
				MarkdownDescription: "The ending IP address for the DHCP pool.",
				Optional:            true,
				Computed:            true,
			},

			"dhcp_lease": schema.Int64Attribute{
				MarkdownDescription: "The DHCP lease time in seconds. Default: `86400` (24 hours).",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(86400),
			},

			"dhcp_dns": schema.ListAttribute{
				MarkdownDescription: "List of DNS servers for DHCP clients. Maximum 4 servers. Set to an empty list to clear all custom DNS servers; omit to use the controller value.",
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Validators: []validator.List{
					listvalidator.SizeAtMost(4),
				},
			},

			"internet_access_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether internet access is enabled on this network. Default: `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},

			"domain_name": schema.StringAttribute{
				MarkdownDescription: "The domain name handed to DHCP clients. Set to `\"\"` to clear it; omit to keep the controller value. Only valid for `corporate` networks.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"dhcp_boot_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether DHCP network boot (PXE) is enabled. Setting `true` requires `dhcp_boot_server` and `dhcp_boot_filename`. Setting `false` keeps the boot server and filename on the controller. Omit to keep the controller value. Only valid for `corporate` networks.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},

			"dhcp_boot_server": schema.StringAttribute{
				MarkdownDescription: "The network boot server (`next-server`) handed to DHCP clients. The controller cannot clear this value, so it cannot be set to `\"\"`, and omitting it keeps the controller value. Only valid for `corporate` networks.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"dhcp_boot_filename": schema.StringAttribute{
				MarkdownDescription: "The network boot file name handed to DHCP clients. The controller cannot clear this value, so it cannot be set to `\"\"`, and omitting it keeps the controller value. Only valid for `corporate` networks.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *networkResource) Configure(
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

func (r *networkResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan networkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(plan.Site)
	network := r.modelToAPI(ctx, &plan)

	created, err := r.client.CreateNetwork(ctx, site, network)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Network", err.Error())
		return
	}
	// Port profiles and firewall policies written shortly after this verify
	// themselves against the controller's background network processing.
	r.client.recentNetworks.record(site, created.ID)

	r.apiToModel(ctx, created, &plan, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *networkResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var state networkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(state.Site)

	network, err := r.client.GetNetwork(ctx, site, state.ID.ValueString())
	if err != nil {
		if _, ok := err.(*unifi.NotFoundError); ok {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Network",
			fmt.Sprintf("Could not read network %s: %s", state.ID.ValueString(), err.Error()),
		)
		return
	}

	r.apiToModel(ctx, network, &state, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *networkResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var state, plan networkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyPlanToState(&plan, &state)

	site := r.client.SiteOrDefault(state.Site)

	// Only the attributes this resource manages are written; every other field
	// (IPv6, mDNS, IGMP snooping, DHCP relay, enabled, ...) keeps the value the
	// controller has, including changes made in the UniFi UI.
	updated, err := r.client.UpdateNetworkManaged(ctx, site, state.ID.ValueString(), r.managedFields(ctx, &state))
	if err != nil {
		resp.Diagnostics.AddError("Error Updating Network", err.Error())
		return
	}

	r.apiToModel(ctx, updated, &state, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *networkResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var state networkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(state.Site)

	networkDeleteMu.Lock()
	err := r.client.DeleteNetwork(ctx, site, state.ID.ValueString(), state.Name.ValueString())
	networkDeleteMu.Unlock()
	if err != nil {
		resp.Diagnostics.AddError("Error Deleting Network", err.Error())
	}
}

func (r *networkResource) ImportState(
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

func (r *networkResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	// During destroy the plan is null — nothing to modify.
	if req.Plan.Raw.IsNull() {
		return
	}

	var plan networkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.Purpose.ValueString() != "vlan-only" {
		return
	}

	var config networkResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// vlan-only networks carry no IP configuration or DHCP. Null out those
	// fields so schema defaults (e.g. dhcp_lease=86400) don't produce a
	// perpetual plan diff against the API response, which omits them entirely.
	// Leave values that are unknown at plan time alone: Terraform rejects a
	// known plan value for an unknown configuration value, and the unknown
	// may still resolve to null (for example a reference to an unset
	// computed attribute).
	if !config.Subnet.IsUnknown() {
		plan.Subnet = types.StringNull()
	}
	if !config.DHCPEnabled.IsUnknown() {
		plan.DHCPEnabled = types.BoolValue(false)
	}
	if !config.DHCPStart.IsUnknown() {
		plan.DHCPStart = types.StringNull()
	}
	if !config.DHCPStop.IsUnknown() {
		plan.DHCPStop = types.StringNull()
	}
	if !config.DHCPLease.IsUnknown() {
		plan.DHCPLease = types.Int64Null()
	}
	if !config.DHCPDns.IsUnknown() {
		plan.DHCPDns = types.ListNull(types.StringType)
	}
	// ValidateConfig rejects configured (known) domain and boot values for
	// vlan-only, so these only replace computed placeholders; deferred
	// unknown values are preserved for the same reason as above.
	if !config.DomainName.IsUnknown() {
		plan.DomainName = types.StringNull()
	}
	if !config.DHCPBootEnabled.IsUnknown() {
		plan.DHCPBootEnabled = types.BoolNull()
	}
	if !config.DHCPBootServer.IsUnknown() {
		plan.DHCPBootServer = types.StringNull()
	}
	if !config.DHCPBootFilename.IsUnknown() {
		plan.DHCPBootFilename = types.StringNull()
	}

	// internet_access_enabled is not meaningful for vlan-only networks. Override
	// the schema default (true) to false — but only when the user did not
	// explicitly set the field in their config. If the user set it explicitly we
	// must leave the plan value alone or Terraform will reject the plan with
	// "planned value does not match config value".
	if config.InternetAccessEnabled.IsNull() {
		plan.InternetAccessEnabled = types.BoolValue(false)
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func (r *networkResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var m networkResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateNetworkModel(&m)...)
}

// validateNetworkModel catches domain and network boot configurations the
// controller rejects with a 400 (or cannot represent) at plan time.
func validateNetworkModel(m *networkResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	configured := func(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

	if m.Purpose.ValueString() == "vlan-only" {
		for name, v := range map[string]attr.Value{
			"domain_name":        m.DomainName,
			"dhcp_boot_enabled":  m.DHCPBootEnabled,
			"dhcp_boot_server":   m.DHCPBootServer,
			"dhcp_boot_filename": m.DHCPBootFilename,
		} {
			if configured(v) {
				diags.AddAttributeError(path.Root(name), "Invalid Attribute Combination",
					fmt.Sprintf("`%s` is only valid for `corporate` networks; `vlan-only` networks have no DHCP server.", name))
			}
		}
		return diags
	}

	// The controller rejects an empty boot server (api.err.BootServerInvalid)
	// or filename (api.err.InvalidPayload), even with network boot disabled.
	for name, v := range map[string]types.String{
		"dhcp_boot_server":   m.DHCPBootServer,
		"dhcp_boot_filename": m.DHCPBootFilename,
	} {
		if configured(v) && v.ValueString() == "" {
			diags.AddAttributeError(path.Root(name), "Invalid Attribute Value",
				fmt.Sprintf("`%s` cannot be cleared: the controller rejects an empty value. Omit it to keep the controller value.", name))
		}
	}

	// Enabling network boot without a filename fails with
	// api.err.BootFilenameInvalid; require both values in configuration.
	if configured(m.DHCPBootEnabled) && m.DHCPBootEnabled.ValueBool() {
		for name, v := range map[string]types.String{
			"dhcp_boot_server":   m.DHCPBootServer,
			"dhcp_boot_filename": m.DHCPBootFilename,
		} {
			if v.IsNull() {
				diags.AddAttributeError(path.Root(name), "Missing Attribute Configuration",
					fmt.Sprintf("`%s` is required when `dhcp_boot_enabled` is true.", name))
			}
		}
	}
	return diags
}

// ---------------------------------------------------------------------------
// Helper methods
// ---------------------------------------------------------------------------

func (r *networkResource) applyPlanToState(plan, state *networkResourceModel) {
	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		state.Name = plan.Name
	}
	if !plan.VLANId.IsNull() && !plan.VLANId.IsUnknown() {
		state.VLANId = plan.VLANId
	}
	if !plan.Subnet.IsNull() && !plan.Subnet.IsUnknown() {
		state.Subnet = plan.Subnet
	}
	if !plan.NetworkGroup.IsNull() && !plan.NetworkGroup.IsUnknown() {
		state.NetworkGroup = plan.NetworkGroup
	}
	if !plan.DHCPEnabled.IsNull() && !plan.DHCPEnabled.IsUnknown() {
		state.DHCPEnabled = plan.DHCPEnabled
	}
	if !plan.DHCPStart.IsNull() && !plan.DHCPStart.IsUnknown() {
		state.DHCPStart = plan.DHCPStart
	}
	if !plan.DHCPStop.IsNull() && !plan.DHCPStop.IsUnknown() {
		state.DHCPStop = plan.DHCPStop
	}
	if !plan.DHCPLease.IsNull() && !plan.DHCPLease.IsUnknown() {
		state.DHCPLease = plan.DHCPLease
	}
	if !plan.DHCPDns.IsNull() && !plan.DHCPDns.IsUnknown() {
		state.DHCPDns = plan.DHCPDns
	}
	if !plan.InternetAccessEnabled.IsNull() && !plan.InternetAccessEnabled.IsUnknown() {
		state.InternetAccessEnabled = plan.InternetAccessEnabled
	}
	if !plan.DomainName.IsNull() && !plan.DomainName.IsUnknown() {
		state.DomainName = plan.DomainName
	}
	if !plan.DHCPBootEnabled.IsNull() && !plan.DHCPBootEnabled.IsUnknown() {
		state.DHCPBootEnabled = plan.DHCPBootEnabled
	}
	if !plan.DHCPBootServer.IsNull() && !plan.DHCPBootServer.IsUnknown() {
		state.DHCPBootServer = plan.DHCPBootServer
	}
	if !plan.DHCPBootFilename.IsNull() && !plan.DHCPBootFilename.IsUnknown() {
		state.DHCPBootFilename = plan.DHCPBootFilename
	}
}

// managedFields returns the controller fields this resource manages, keyed by
// their JSON name, for a read-modify-write update. Unset (null or unknown)
// attributes are left out, so the stored value is kept. A known dhcp_dns list
// sets all four slots, with "" for the unused ones so dropped servers are
// cleared.
func (r *networkResource) managedFields(ctx context.Context, m *networkResourceModel) map[string]any {
	set := func(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }
	f := map[string]any{"purpose": m.Purpose.ValueString()}

	if set(m.Name) {
		f["name"] = m.Name.ValueString()
	}
	if set(m.VLANId) {
		vlan := m.VLANId.ValueInt64()
		f["vlan"] = vlan
		f["vlan_enabled"] = vlan > 0
	}
	if set(m.NetworkGroup) {
		f["networkgroup"] = m.NetworkGroup.ValueString()
	}

	// Subnet and DHCP only apply to corporate networks, as in modelToAPI.
	if m.Purpose.ValueString() != "corporate" {
		return f
	}
	f["setting_preference"] = "manual"
	if set(m.Subnet) {
		f["ip_subnet"] = m.Subnet.ValueString()
	}
	if set(m.DHCPEnabled) {
		f["dhcpd_enabled"] = m.DHCPEnabled.ValueBool()
	}
	if set(m.DHCPStart) {
		f["dhcpd_start"] = m.DHCPStart.ValueString()
	}
	if set(m.DHCPStop) {
		f["dhcpd_stop"] = m.DHCPStop.ValueString()
	}
	if set(m.DHCPLease) {
		f["dhcpd_leasetime"] = m.DHCPLease.ValueInt64()
	}
	if set(m.DHCPDns) {
		var servers []types.String
		m.DHCPDns.ElementsAs(ctx, &servers, false)
		for i := 0; i < 4; i++ {
			v := ""
			if i < len(servers) {
				v = servers[i].ValueString()
			}
			f[fmt.Sprintf("dhcpd_dns_%d", i+1)] = v
		}
	}
	if set(m.InternetAccessEnabled) {
		f["internet_access_enabled"] = m.InternetAccessEnabled.ValueBool()
	}
	// A known "" clears the domain name; the controller accepts it.
	if set(m.DomainName) {
		f["domain_name"] = m.DomainName.ValueString()
	}
	if set(m.DHCPBootEnabled) {
		f["dhcpd_boot_enabled"] = m.DHCPBootEnabled.ValueBool()
	}
	if set(m.DHCPBootServer) {
		f["dhcpd_boot_server"] = m.DHCPBootServer.ValueString()
	}
	if set(m.DHCPBootFilename) {
		f["dhcpd_boot_filename"] = m.DHCPBootFilename.ValueString()
	}
	return f
}

func (r *networkResource) modelToAPI(ctx context.Context, m *networkResourceModel) *unifi.Network {
	net := &unifi.Network{
		Purpose: m.Purpose.ValueString(),
		Enabled: true,
	}

	if !m.Name.IsNull() {
		name := m.Name.ValueString()
		net.Name = &name
	}

	if !m.VLANId.IsNull() {
		vlan := m.VLANId.ValueInt64()
		net.VLAN = &vlan
		if vlan > 0 {
			net.VLANEnabled = true
		}
	}

	if !m.NetworkGroup.IsNull() {
		group := m.NetworkGroup.ValueString()
		net.NetworkGroup = &group
	}

	// Subnet, DHCP, and the setting_preference workaround only apply to
	// corporate networks. vlan-only networks carry no IP configuration.
	if m.Purpose.ValueString() == "corporate" {
		manual := "manual"
		net.SettingPreference = &manual

		if !m.Subnet.IsNull() {
			subnet := m.Subnet.ValueString()
			net.IPSubnet = &subnet
		}

		if !m.DHCPEnabled.IsNull() {
			net.DHCPDEnabled = m.DHCPEnabled.ValueBool()
		}

		if !m.DHCPStart.IsNull() && !m.DHCPStart.IsUnknown() {
			start := m.DHCPStart.ValueString()
			net.DHCPDStart = &start
		}

		if !m.DHCPStop.IsNull() && !m.DHCPStop.IsUnknown() {
			stop := m.DHCPStop.ValueString()
			net.DHCPDStop = &stop
		}

		if !m.DHCPLease.IsNull() && !m.DHCPLease.IsUnknown() {
			lease := m.DHCPLease.ValueInt64()
			net.DHCPDLeaseTime = &lease
		}

		if !m.DHCPDns.IsNull() && !m.DHCPDns.IsUnknown() {
			var dnsServers []types.String
			m.DHCPDns.ElementsAs(ctx, &dnsServers, false)

			for i, dns := range dnsServers {
				if i >= 4 {
					break
				}
				dnsVal := dns.ValueString()
				switch i {
				case 0:
					net.DHCPDDNS1 = dnsVal
				case 1:
					net.DHCPDDNS2 = dnsVal
				case 2:
					net.DHCPDDNS3 = dnsVal
				case 3:
					net.DHCPDDNS4 = dnsVal
				}
			}
		}

		if !m.InternetAccessEnabled.IsNull() {
			net.InternetAccessEnabled = m.InternetAccessEnabled.ValueBool()
		}

		// Unknown values are left out so the controller default applies; a
		// known "" domain name is sent to create the network without one.
		if !m.DomainName.IsNull() && !m.DomainName.IsUnknown() {
			net.DomainName = m.DomainName.ValueStringPointer()
		}
		if !m.DHCPBootEnabled.IsNull() && !m.DHCPBootEnabled.IsUnknown() {
			net.DHCPDBootEnabled = m.DHCPBootEnabled.ValueBoolPointer()
		}
		if !m.DHCPBootServer.IsNull() && !m.DHCPBootServer.IsUnknown() {
			net.DHCPDBootServer = m.DHCPBootServer.ValueStringPointer()
		}
		if !m.DHCPBootFilename.IsNull() && !m.DHCPBootFilename.IsUnknown() {
			net.DHCPDBootFilename = m.DHCPBootFilename.ValueStringPointer()
		}
	}

	return net
}

func (r *networkResource) apiToModel(ctx context.Context, net *unifi.Network, m *networkResourceModel, site string) {
	m.ID = types.StringValue(net.ID)
	m.Site = types.StringValue(site)
	m.Purpose = types.StringValue(net.Purpose)

	if net.Name != nil {
		m.Name = types.StringValue(*net.Name)
	} else {
		m.Name = types.StringNull()
	}

	if net.VLAN != nil && *net.VLAN != 0 {
		m.VLANId = types.Int64PointerValue(net.VLAN)
	} else {
		m.VLANId = types.Int64Null()
	}

	if net.NetworkGroup != nil && *net.NetworkGroup != "" {
		m.NetworkGroup = types.StringPointerValue(net.NetworkGroup)
	} else {
		// Fall back to the schema default so state is never null, which would
		// cause a perpetual diff against the default "LAN" value at plan time.
		m.NetworkGroup = types.StringValue("LAN")
	}

	// Subnet, DHCP, and internet_access_enabled are only meaningful for
	// corporate networks. Null them out for vlan-only so the state matches
	// what ModifyPlan produces and there is no perpetual diff.
	if net.Purpose == "corporate" {
		if net.IPSubnet != nil && *net.IPSubnet != "" {
			m.Subnet = types.StringPointerValue(net.IPSubnet)
		} else {
			m.Subnet = types.StringNull()
		}

		m.DHCPEnabled = types.BoolValue(net.DHCPDEnabled)

		if net.DHCPDStart != nil && *net.DHCPDStart != "" {
			m.DHCPStart = types.StringPointerValue(net.DHCPDStart)
		} else {
			m.DHCPStart = types.StringNull()
		}

		if net.DHCPDStop != nil && *net.DHCPDStop != "" {
			m.DHCPStop = types.StringPointerValue(net.DHCPDStop)
		} else {
			m.DHCPStop = types.StringNull()
		}

		if net.DHCPDLeaseTime != nil && *net.DHCPDLeaseTime != 0 {
			m.DHCPLease = types.Int64PointerValue(net.DHCPDLeaseTime)
		} else {
			m.DHCPLease = types.Int64Null()
		}

		// Collect non-empty DNS servers into a list.
		var dnsServers []string
		if net.DHCPDDNS1 != "" {
			dnsServers = append(dnsServers, net.DHCPDDNS1)
		}
		if net.DHCPDDNS2 != "" {
			dnsServers = append(dnsServers, net.DHCPDDNS2)
		}
		if net.DHCPDDNS3 != "" {
			dnsServers = append(dnsServers, net.DHCPDDNS3)
		}
		if net.DHCPDDNS4 != "" {
			dnsServers = append(dnsServers, net.DHCPDDNS4)
		}

		if len(dnsServers) > 0 {
			var dnsValues []types.String
			for _, dns := range dnsServers {
				dnsValues = append(dnsValues, types.StringValue(dns))
			}
			m.DHCPDns = types.ListValueMust(types.StringType, toAttrValues(dnsValues))
		} else if !m.DHCPDns.IsNull() && !m.DHCPDns.IsUnknown() && len(m.DHCPDns.Elements()) == 0 {
			// Preserve an explicitly configured empty list through apply and
			// refresh. Returning null would disagree with dhcp_dns = [].
			m.DHCPDns = types.ListValueMust(types.StringType, nil)
		} else {
			m.DHCPDns = types.ListNull(types.StringType)
		}

		m.InternetAccessEnabled = types.BoolValue(net.InternetAccessEnabled)

		// An absent or empty domain name reads as "" so `domain_name = ""`
		// stays consistent through apply, refresh, and import.
		domain := ""
		if net.DomainName != nil {
			domain = *net.DomainName
		}
		m.DomainName = types.StringValue(domain)
		m.DHCPBootEnabled = types.BoolValue(net.DHCPDBootEnabled != nil && *net.DHCPDBootEnabled)
		m.DHCPBootServer = nonEmptyStringOrNull(net.DHCPDBootServer)
		m.DHCPBootFilename = nonEmptyStringOrNull(net.DHCPDBootFilename)
	} else {
		// vlan-only: null out all IP/DHCP fields.
		m.Subnet = types.StringNull()
		m.DHCPEnabled = types.BoolValue(false)
		m.DHCPStart = types.StringNull()
		m.DHCPStop = types.StringNull()
		m.DHCPLease = types.Int64Null()
		m.DHCPDns = types.ListNull(types.StringType)
		// internet_access_enabled is not sent to the API for vlan-only networks.
		// Store false so it matches what ModifyPlan produces, avoiding a
		// perpetual diff after import or refresh.
		m.InternetAccessEnabled = types.BoolValue(false)
		m.DomainName = types.StringNull()
		m.DHCPBootEnabled = types.BoolNull()
		m.DHCPBootServer = types.StringNull()
		m.DHCPBootFilename = types.StringNull()
	}
}

func toAttrValues(vals []types.String) []attr.Value {
	result := make([]attr.Value, len(vals))
	for i, v := range vals {
		result[i] = v
	}
	return result
}
