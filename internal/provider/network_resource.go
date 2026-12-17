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
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &networkResource{}
	_ resource.ResourceWithImportState = &networkResource{}
	_ resource.ResourceWithModifyPlan  = &networkResource{}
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
				MarkdownDescription: "The purpose of the network. One of: `corporate`, `guest`, `vlan-only`. `corporate` and `guest` networks carry a subnet and DHCP settings; `vlan-only` networks carry no IP configuration.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf("corporate", "guest", "vlan-only"),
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
	wantGuest := plan.Purpose.ValueString() == "guest"

	var created *unifi.Network
	var err error
	var hotspot unifi.FirewallZone
	if wantGuest {
		// The controller derives a network's stored purpose from its firewall
		// zone and silently stores purpose=guest as corporate unless the
		// network is placed in the built-in Hotspot zone.
		zones, listErr := r.client.ListFirewallZone(ctx, site)
		if listErr != nil {
			resp.Diagnostics.AddError(
				"Error Creating Guest Network",
				fmt.Sprintf("Could not list firewall zones to find the Hotspot zone; no network was created: %s", listErr),
			)
			return
		}
		var zoneErr error
		hotspot, zoneErr = selectHotspotZone(zones)
		if zoneErr != nil {
			resp.Diagnostics.AddError(
				"Error Creating Guest Network",
				fmt.Sprintf("Guest networks require the built-in Hotspot firewall zone (zone-based firewall) on site %q; no network was created: %s", site, zoneErr),
			)
			return
		}
		created, err = r.client.CreateNetworkInZone(ctx, site, network, hotspot.ID)
	} else {
		created, err = r.client.CreateNetwork(ctx, site, network)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Network", err.Error())
		return
	}
	// Port profiles and firewall policies written shortly after this verify
	// themselves against the controller's background network processing.
	r.client.recentNetworks.record(site, created.ID)

	r.apiToModel(ctx, created, &plan, site)
	if wantGuest && created.Purpose != "guest" {
		// State records the purpose the controller actually stored, so
		// Terraform tracks (and taints) the created network instead of
		// orphaning it, and never records it as a guest network.
		resp.Diagnostics.AddError(
			"Error Creating Guest Network",
			fmt.Sprintf(
				"The controller created network %s with purpose %q instead of \"guest\" despite placing it in the Hotspot firewall zone %q (%s). "+
					"Guest networks require the built-in Hotspot zone of the zone-based firewall; the network will be replaced on the next apply.",
				created.ID, created.Purpose, hotspot.Name, hotspot.ID,
			),
		)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// selectHotspotZone picks the built-in Hotspot firewall zone, which a network
// must belong to for the controller to store it as a guest network. The
// zone_key identifies built-in zones regardless of their display name, so a
// zone_key match wins over a name match; a user-created zone can share the
// Hotspot name but not its default_zone flag, which breaks ties.
func selectHotspotZone(zones []unifi.FirewallZone) (unifi.FirewallZone, error) {
	var candidates []unifi.FirewallZone
	for _, z := range zones {
		if z.ZoneKey == "hotspot" {
			candidates = append(candidates, z)
		}
	}
	if len(candidates) == 0 {
		for _, z := range zones {
			if strings.EqualFold(z.Name, "Hotspot") {
				candidates = append(candidates, z)
			}
		}
	}

	switch len(candidates) {
	case 0:
		return unifi.FirewallZone{}, fmt.Errorf("no firewall zone with zone_key \"hotspot\" or name \"Hotspot\" exists")
	case 1:
		return candidates[0], nil
	}

	var defaults []unifi.FirewallZone
	for _, z := range candidates {
		if z.DefaultZone {
			defaults = append(defaults, z)
		}
	}
	if len(defaults) == 1 {
		return defaults[0], nil
	}
	ids := make([]string, len(candidates))
	for i, z := range candidates {
		ids[i] = z.ID
	}
	return unifi.FirewallZone{}, fmt.Errorf("%d firewall zones match Hotspot and %d of them are default zones: %s", len(candidates), len(defaults), strings.Join(ids, ", "))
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

	// vlan-only networks carry no IP configuration or DHCP. Null out those
	// fields so schema defaults (e.g. dhcp_lease=86400) don't produce a
	// perpetual plan diff against the API response, which omits them entirely.
	plan.Subnet = types.StringNull()
	plan.DHCPEnabled = types.BoolValue(false)
	plan.DHCPStart = types.StringNull()
	plan.DHCPStop = types.StringNull()
	plan.DHCPLease = types.Int64Null()
	plan.DHCPDns = types.ListNull(types.StringType)

	// internet_access_enabled is not meaningful for vlan-only networks. Override
	// the schema default (true) to false — but only when the user did not
	// explicitly set the field in their config. If the user set it explicitly we
	// must leave the plan value alone or Terraform will reject the plan with
	// "planned value does not match config value".
	var config networkResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.InternetAccessEnabled.IsNull() {
		plan.InternetAccessEnabled = types.BoolValue(false)
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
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
}

// managedFields returns the controller fields this resource manages, keyed by
// their JSON name, for a read-modify-write update. Unset (null or unknown)
// attributes are left out, so the stored value is kept. A known dhcp_dns list
// sets all four slots, with "" for the unused ones so dropped servers are
// cleared.
//
// firewall_zone_id is deliberately absent: the managed fields are merged onto
// the raw stored network, so a guest network keeps the Hotspot zone it was
// created in, and purpose changes force replacement, so an update never needs
// to move a network between zones.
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

	// Subnet and DHCP only apply to networks with IP configuration, as in
	// modelToAPI.
	if !networkHasIPConfig(m.Purpose.ValueString()) {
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
	// corporate and guest networks. vlan-only networks carry no IP
	// configuration.
	if networkHasIPConfig(m.Purpose.ValueString()) {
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
	// corporate and guest networks. Null them out for vlan-only so the state
	// matches what ModifyPlan produces and there is no perpetual diff.
	if networkHasIPConfig(net.Purpose) {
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
	}
}

// networkHasIPConfig reports whether networks with the given purpose carry a
// subnet, DHCP, and internet access settings. Guest networks are configured
// like corporate networks; vlan-only networks carry no IP configuration.
func networkHasIPConfig(purpose string) bool {
	return purpose == "corporate" || purpose == "guest"
}

func toAttrValues(vals []types.String) []attr.Value {
	result := make([]attr.Value, len(vals))
	for i, v := range vals {
		result[i] = v
	}
	return result
}
