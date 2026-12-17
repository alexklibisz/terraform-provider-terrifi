package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var macRegexp = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)

var (
	_ resource.Resource                     = &clientDeviceResource{}
	_ resource.ResourceWithImportState      = &clientDeviceResource{}
	_ resource.ResourceWithConfigValidators = &clientDeviceResource{}
)

func NewClientDeviceResource() resource.Resource {
	return &clientDeviceResource{}
}

type clientDeviceResource struct {
	client *Client
}

type clientDeviceResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Site              types.String `tfsdk:"site"`
	MAC               types.String `tfsdk:"mac"`
	Name              types.String `tfsdk:"name"`
	Note              types.String `tfsdk:"note"`
	FixedIP           types.String `tfsdk:"fixed_ip"`
	NetworkID         types.String `tfsdk:"network_id"`
	NetworkOverrideID types.String `tfsdk:"network_override_id"`
	LocalDNSRecord    types.String `tfsdk:"local_dns_record"`
	ClientGroupIDs    types.Set    `tfsdk:"client_group_ids"`
	DeviceTypeID      types.Int64  `tfsdk:"device_type_id"`
	FixedApMAC        types.String `tfsdk:"fixed_ap_mac"`
	Blocked           types.Bool   `tfsdk:"blocked"`
}

func (r *clientDeviceResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_client_device"
}

func (r *clientDeviceResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a client device on the UniFi controller. Use this resource to set " +
			"aliases, notes, fixed IPs, VLAN overrides, local DNS records, custom device icons, AP locking, and blocked status for known clients.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the client device.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"site": schema.StringAttribute{
				MarkdownDescription: "The site to associate the client device with. Defaults to the provider site.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"mac": schema.StringAttribute{
				MarkdownDescription: "The MAC address of the client device (e.g. `aa:bb:cc:dd:ee:ff`).",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						macRegexp,
						"must be a valid MAC address (e.g. aa:bb:cc:dd:ee:ff)",
					),
				},
			},

			"name": schema.StringAttribute{
				MarkdownDescription: "The alias/display name for the client device.",
				Optional:            true,
			},

			"note": schema.StringAttribute{
				MarkdownDescription: "A free-text note for the client device.\n\n" +
					"This attribute is optional *and* computed: when the configuration does not " +
					"set it, whatever note the controller already holds (for example one added " +
					"through the UI) is adopted into state instead of being reported as drift. " +
					"Removing `note` from the configuration therefore does not clear it on the " +
					"controller; the provider does not support clearing notes.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					// unifi.BuildClientDeviceRequest omits an empty note from the request
					// body, so it would read back as null and contradict a planned "".
					// Reject it at validate time rather than failing after apply.
					stringvalidator.LengthAtLeast(1),
				},
			},

			"fixed_ip": schema.StringAttribute{
				MarkdownDescription: "A fixed IP address to assign to this client via DHCP reservation. " +
					"Requires `network_id` or `network_override_id` to also be set.",
				Optional: true,
			},

			"network_id": schema.StringAttribute{
				MarkdownDescription: "The network ID for fixed IP assignment. " +
					"Required when `fixed_ip` is set unless `network_override_id` provides the network context.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},

			"network_override_id": schema.StringAttribute{
				MarkdownDescription: "The network ID for VLAN/network override. When set, the client " +
					"will be placed on this network regardless of the SSID or port profile it connects to.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},

			"local_dns_record": schema.StringAttribute{
				MarkdownDescription: "A local DNS hostname for this client device. " +
					"Requires `fixed_ip` to also be set (controller requirement).",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.AlsoRequires(path.MatchRoot("fixed_ip")),
				},
			},

			"client_group_ids": schema.SetAttribute{
				MarkdownDescription: "Set of client group IDs to assign this device to. " +
					"Use `terrifi_client_group` to manage groups.",
				ElementType: types.StringType,
				Optional:    true,
			},

			"device_type_id": schema.Int64Attribute{
				MarkdownDescription: "The device type ID (fingerprint override) to set a custom icon for this " +
					"client device. Use `terrifi list-device-types` to list IDs as CSV, or " +
					"`terrifi list-device-types --html` to generate a browsable page with icons and fuzzy search.",
				Optional: true,
			},

			"fixed_ap_mac": schema.StringAttribute{
				MarkdownDescription: "The MAC address of the access point to lock this client to " +
					"(e.g. `aa:bb:cc:dd:ee:ff`). When set, the client will only connect to this AP.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						macRegexp,
						"must be a valid MAC address (e.g. aa:bb:cc:dd:ee:ff)",
					),
				},
			},

			"blocked": schema.BoolAttribute{
				MarkdownDescription: "Whether the client device is blocked from network access. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
		},
	}
}

func (r *clientDeviceResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		clientDeviceFixedIPNetworkValidator{},
	}
}

func (r *clientDeviceResource) Configure(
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

func (r *clientDeviceResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan clientDeviceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save fields before the API call that need to be restored after
	// apiToModel because the API response may differ from the user's config:
	// - client_group_ids: the API may not return network_members_group_ids in responses
	// - network_id: when fixed_ip uses network_override_id as fallback, the
	//   API returns network_id but the user didn't configure it
	// - device_type_id: managed via a separate v2 API, not returned by v1
	plannedGroupIDs := plan.ClientGroupIDs
	plannedNetworkID := plan.NetworkID
	plannedDeviceTypeID := plan.DeviceTypeID

	site := r.client.SiteOrDefault(plan.Site)
	apiObj := r.modelToAPI(ctx, &plan)

	created, err := r.client.CreateClientDevice(ctx, site, apiObj)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Client Device", err.Error())
		return
	}

	// Set fingerprint override via the separate v2 API if configured.
	if !plannedDeviceTypeID.IsNull() && !plannedDeviceTypeID.IsUnknown() {
		mac := strings.ToLower(plan.MAC.ValueString())
		if err := r.client.SetFingerprintOverride(ctx, site, mac, plannedDeviceTypeID.ValueInt64()); err != nil {
			resp.Diagnostics.AddError("Error Setting Fingerprint Override", err.Error())
			return
		}
	}

	r.apiToModel(created, &plan, site)
	plan.ClientGroupIDs = plannedGroupIDs
	plan.NetworkID = plannedNetworkID
	plan.DeviceTypeID = plannedDeviceTypeID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clientDeviceResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var state clientDeviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Initial imports contain only ID/site. Retain controller values on that
	// first read; ordinary refreshes preserve fields that the API may omit or
	// derive from network_override_id rather than the configured network_id.
	importing := state.MAC.IsNull() || state.MAC.IsUnknown()
	priorGroupIDs := state.ClientGroupIDs
	priorNetworkID := state.NetworkID
	priorDeviceTypeID := state.DeviceTypeID

	site := r.client.SiteOrDefault(state.Site)

	// Import sets the ID to a MAC address, but GetClientDevice expects the
	// controller's internal _id. Detect MAC format and use the MAC lookup
	// endpoint instead. After the first successful read, apiToModel sets
	// ID to the internal _id, so subsequent reads use the direct path.
	id := state.ID.ValueString()
	var apiObj *unifi.Client
	var err error
	if macRegexp.MatchString(id) {
		apiObj, err = r.client.GetClientDeviceByMAC(ctx, site, id)
	} else {
		apiObj, err = r.client.GetClientDevice(ctx, site, id)
	}
	if err != nil {
		if _, ok := err.(*unifi.NotFoundError); ok {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Client Device",
			fmt.Sprintf("Could not read client device %s: %s", id, err.Error()),
		)
		return
	}

	r.apiToModel(apiObj, &state, site)
	if !importing {
		state.ClientGroupIDs = priorGroupIDs
		// Keep a network_id already in state, and keep it null when the
		// controller's network_id comes from network_override_id. Fill an absent
		// value only from the read-only fallback for UI-created reservations.
		if !priorNetworkID.IsNull() || apiObj.NetworkID != "" {
			state.NetworkID = priorNetworkID
		}
	}

	// Read fingerprint override via the v2 client info API. This may fail for
	// clients that have never connected (404) — treat as no override. Other
	// errors are non-fatal: preserve the prior state value if we can't read.
	mac := strings.ToLower(state.MAC.ValueString())
	devTypeID, err := r.client.GetFingerprintOverride(ctx, site, mac)
	if err != nil {
		// Non-fatal: keep prior device_type_id state rather than failing Read.
		state.DeviceTypeID = priorDeviceTypeID
	} else if devTypeID != 0 {
		state.DeviceTypeID = types.Int64Value(devTypeID)
	} else {
		state.DeviceTypeID = types.Int64Null()
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *clientDeviceResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var state, plan clientDeviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save fields before the API call that need to be restored after apiToModel.
	plannedGroupIDs := plan.ClientGroupIDs
	plannedNetworkID := plan.NetworkID
	plannedDeviceTypeID := plan.DeviceTypeID

	r.applyPlanToState(&plan, &state)

	site := r.client.SiteOrDefault(state.Site)
	mac := strings.ToLower(state.MAC.ValueString())
	apiObj := r.modelToAPI(ctx, &state)
	apiObj.ID = state.ID.ValueString()

	updated, err := r.client.UpdateClientDevice(ctx, site, apiObj)
	if err != nil {
		if _, ok := err.(*unifi.NotFoundError); !ok {
			resp.Diagnostics.AddError("Error Updating Client Device", err.Error())
			return
		}
		// Controller auto-cleaned the user record (common for non-connected
		// MACs). Try MAC lookup + retry update, then fall back to creating
		// a new record if the update still fails.
		found, lookupErr := r.client.GetClientDeviceByMAC(ctx, site, mac)
		if lookupErr == nil {
			apiObj.ID = found.ID
			updated, err = r.client.UpdateClientDevice(ctx, site, apiObj)
		}
		if err != nil {
			// Update failed (either MAC lookup failed or retry update failed).
			// Create a new user record as a last resort.
			updated, err = r.client.CreateClientDevice(ctx, site, apiObj)
			if err != nil {
				resp.Diagnostics.AddError("Error Creating Client Device (after update not-found)", err.Error())
				return
			}
		}
	}

	if err := r.syncFingerprintOverride(ctx, site, mac, plannedDeviceTypeID); err != nil {
		resp.Diagnostics.AddError("Error Setting Fingerprint Override", err.Error())
		return
	}

	r.apiToModel(updated, &state, site)
	state.ClientGroupIDs = plannedGroupIDs
	state.NetworkID = plannedNetworkID
	state.DeviceTypeID = plannedDeviceTypeID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *clientDeviceResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var state clientDeviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(state.Site)

	// Clear fingerprint override before deleting if one was set.
	if !state.DeviceTypeID.IsNull() && !state.DeviceTypeID.IsUnknown() {
		mac := strings.ToLower(state.MAC.ValueString())
		_ = r.client.SetFingerprintOverride(ctx, site, mac, 0)
	}

	// Clear all network and group bindings before deleting. The controller
	// retains DHCP reservations, DNS records, and group references even after
	// the user record is removed. Sending an update with all bindings cleared
	// ensures dependent resources (networks, client groups) can be deleted.
	mac := strings.ToLower(state.MAC.ValueString())
	clearObj := &unifi.Client{
		ID:  state.ID.ValueString(),
		MAC: mac,
	}
	_, err := r.client.UpdateClientDevice(ctx, site, clearObj)
	if err != nil {
		if _, ok := err.(*unifi.NotFoundError); ok {
			// Controller auto-cleaned the user record (common for non-connected
			// MACs), but network references may persist. Look up by MAC and
			// clear bindings on the current record before forgetting.
			if found, lookupErr := r.client.GetClientDeviceByMAC(ctx, site, mac); lookupErr == nil {
				clearObj.ID = found.ID
				_, _ = r.client.UpdateClientDevice(ctx, site, clearObj)
			}
		}
		// Non-404 errors clearing bindings are not fatal — proceed to delete.
		// The delete itself may still succeed, and dependent resource deletes
		// (e.g., client groups) have retry logic for stale references.
	}

	if err := r.client.ForgetClientDevicesByMAC(ctx, site, []string{mac}); err != nil {
		// Treat "not found" as success — the resource is already gone.
		if _, ok := err.(*unifi.NotFoundError); ok {
			return
		}
		resp.Diagnostics.AddError("Error Deleting Client Device", err.Error())
	}
}

func (r *clientDeviceResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	site, id, err := parseClientDeviceImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Client Device Import ID", err.Error())
		return
	}
	if site != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("site"), site)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// parseClientDeviceImportID accepts controller IDs and colon-separated MACs,
// optionally prefixed with a site. Controller IDs remain opaque.
func parseClientDeviceImportID(input string) (site, id string, err error) {
	invalid := func() (string, string, error) {
		return "", "", fmt.Errorf("Expected an internal ID, site:ID, MAC, or site:MAC; got %q.", input)
	}
	if input == "" || strings.ContainsAny(input, " \t\r\n") {
		return invalid()
	}
	id = input
	colonCount := strings.Count(input, ":")
	switch colonCount {
	case 0:
	case 1:
		site, id, _ = strings.Cut(input, ":")
	case 5:
		if !macRegexp.MatchString(id) {
			return invalid()
		}
	case 6:
		site, id, _ = strings.Cut(input, ":")
		if !macRegexp.MatchString(id) {
			return invalid()
		}
	default:
		return invalid()
	}
	if id == "" || (colonCount == 1 || colonCount == 6) && site == "" {
		return invalid()
	}
	return site, id, nil
}

// ---------------------------------------------------------------------------
// Config validators
// ---------------------------------------------------------------------------

// clientDeviceFixedIPNetworkValidator ensures that when fixed_ip is specified,
// at least one of network_id or network_override_id is also specified.
type clientDeviceFixedIPNetworkValidator struct{}

func (v clientDeviceFixedIPNetworkValidator) Description(_ context.Context) string {
	return "When fixed_ip is specified, either network_id or network_override_id must also be specified."
}

func (v clientDeviceFixedIPNetworkValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v clientDeviceFixedIPNetworkValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var fixedIP, networkID, networkOverrideID types.String

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("fixed_ip"), &fixedIP)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("network_id"), &networkID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("network_override_id"), &networkOverrideID)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if fixedIP.IsNull() || fixedIP.IsUnknown() {
		return
	}

	// Treat unknown values (e.g. references to other resources) as "set" —
	// the user configured the attribute, the value is just not resolved yet.
	networkIDSet := !networkID.IsNull()
	networkOverrideIDSet := !networkOverrideID.IsNull()

	if !networkIDSet && !networkOverrideIDSet {
		resp.Diagnostics.AddAttributeError(
			path.Root("fixed_ip"),
			"Missing Network Attribute",
			"Attribute \"network_id\" or \"network_override_id\" must be specified when \"fixed_ip\" is specified.",
		)
	}
}

// ---------------------------------------------------------------------------
// Helper methods
// ---------------------------------------------------------------------------

// syncFingerprintOverride sets or clears the fingerprint override based on the
// planned device_type_id value. If the plan value is null (user removed the
// attribute), the override is cleared. If set, the override is applied.
func (r *clientDeviceResource) syncFingerprintOverride(ctx context.Context, site, mac string, planned types.Int64) error {
	if !planned.IsNull() && !planned.IsUnknown() {
		return r.client.SetFingerprintOverride(ctx, site, mac, planned.ValueInt64())
	}
	// Clear the override when the attribute is removed from config.
	return r.client.SetFingerprintOverride(ctx, site, mac, 0)
}

func (r *clientDeviceResource) applyPlanToState(plan, state *clientDeviceResourceModel) {
	if !plan.MAC.IsNull() && !plan.MAC.IsUnknown() {
		state.MAC = plan.MAC
	}
	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		state.Name = plan.Name
	} else {
		state.Name = types.StringNull()
	}
	// note is optional+computed, so an absent config value plans as unknown
	// rather than null. Copy only when known and let apiToModel hydrate the
	// unknown case from the controller's response; forcing null here is what
	// produced "provider produced inconsistent result after apply" whenever the
	// controller held a note the configuration did not set.
	if !plan.Note.IsUnknown() {
		state.Note = plan.Note
	}
	if !plan.FixedIP.IsNull() && !plan.FixedIP.IsUnknown() {
		state.FixedIP = plan.FixedIP
	} else {
		state.FixedIP = types.StringNull()
	}
	if !plan.NetworkID.IsNull() && !plan.NetworkID.IsUnknown() {
		state.NetworkID = plan.NetworkID
	} else {
		state.NetworkID = types.StringNull()
	}
	if !plan.NetworkOverrideID.IsNull() && !plan.NetworkOverrideID.IsUnknown() {
		state.NetworkOverrideID = plan.NetworkOverrideID
	} else {
		state.NetworkOverrideID = types.StringNull()
	}
	if !plan.LocalDNSRecord.IsNull() && !plan.LocalDNSRecord.IsUnknown() {
		state.LocalDNSRecord = plan.LocalDNSRecord
	} else {
		state.LocalDNSRecord = types.StringNull()
	}
	if !plan.ClientGroupIDs.IsNull() && !plan.ClientGroupIDs.IsUnknown() {
		state.ClientGroupIDs = plan.ClientGroupIDs
	} else {
		state.ClientGroupIDs = types.SetNull(types.StringType)
	}
	if !plan.DeviceTypeID.IsNull() && !plan.DeviceTypeID.IsUnknown() {
		state.DeviceTypeID = plan.DeviceTypeID
	} else {
		state.DeviceTypeID = types.Int64Null()
	}
	if !plan.FixedApMAC.IsNull() && !plan.FixedApMAC.IsUnknown() {
		state.FixedApMAC = plan.FixedApMAC
	} else {
		state.FixedApMAC = types.StringNull()
	}
	if !plan.Blocked.IsNull() && !plan.Blocked.IsUnknown() {
		state.Blocked = plan.Blocked
	} else {
		state.Blocked = types.BoolNull()
	}
}

func (r *clientDeviceResource) modelToAPI(ctx context.Context, m *clientDeviceResourceModel) *unifi.Client {
	c := &unifi.Client{
		MAC: strings.ToLower(m.MAC.ValueString()),
	}

	if !m.Name.IsNull() && !m.Name.IsUnknown() {
		c.Name = m.Name.ValueString()
	}

	if !m.Note.IsNull() && !m.Note.IsUnknown() {
		c.Note = m.Note.ValueString()
	}

	if !m.FixedIP.IsNull() && !m.FixedIP.IsUnknown() {
		c.FixedIP = m.FixedIP.ValueString()
		c.UseFixedIP = true
		if !m.NetworkID.IsNull() && !m.NetworkID.IsUnknown() {
			c.NetworkID = m.NetworkID.ValueString()
		}
	}

	if !m.NetworkOverrideID.IsNull() && !m.NetworkOverrideID.IsUnknown() {
		c.VirtualNetworkOverrideID = m.NetworkOverrideID.ValueString()
		c.VirtualNetworkOverrideEnabled = unifi.BoolPtr(true)
	}

	if !m.LocalDNSRecord.IsNull() && !m.LocalDNSRecord.IsUnknown() {
		c.LocalDNSRecord = m.LocalDNSRecord.ValueString()
		c.LocalDNSRecordEnabled = true
	}

	if !m.ClientGroupIDs.IsNull() && !m.ClientGroupIDs.IsUnknown() {
		var ids []string
		m.ClientGroupIDs.ElementsAs(ctx, &ids, false)
		c.NetworkMembersGroupIDs = ids
	}

	if !m.FixedApMAC.IsNull() && !m.FixedApMAC.IsUnknown() {
		c.FixedApMAC = strings.ToLower(m.FixedApMAC.ValueString())
		c.FixedApEnabled = true
	}

	if !m.Blocked.IsNull() && !m.Blocked.IsUnknown() {
		v := m.Blocked.ValueBool()
		c.Blocked = &v
	}

	return c
}

func (r *clientDeviceResource) apiToModel(c *unifi.Client, m *clientDeviceResourceModel, site string) {
	m.ID = types.StringValue(c.ID)
	m.Site = types.StringValue(site)
	m.MAC = types.StringValue(c.MAC)

	m.Name = stringValueOrNull(c.Name)
	m.Note = stringValueOrNull(c.Note)

	// Only populate fixed IP when the controller says it's enabled and has a value.
	if c.UseFixedIP && c.FixedIP != "" {
		m.FixedIP = types.StringValue(c.FixedIP)
		m.NetworkID = stringValueOrNull(c.ReservationNetworkID())
	} else {
		m.FixedIP = types.StringNull()
		m.NetworkID = types.StringNull()
	}

	// Only populate network override when enabled and has a value.
	if c.VirtualNetworkOverrideEnabled != nil && *c.VirtualNetworkOverrideEnabled && c.VirtualNetworkOverrideID != "" {
		m.NetworkOverrideID = types.StringValue(c.VirtualNetworkOverrideID)
	} else {
		m.NetworkOverrideID = types.StringNull()
	}

	// Only populate local DNS record when enabled and has a value.
	if c.LocalDNSRecordEnabled && c.LocalDNSRecord != "" {
		m.LocalDNSRecord = types.StringValue(c.LocalDNSRecord)
	} else {
		m.LocalDNSRecord = types.StringNull()
	}

	// Only populate fixed AP MAC when the controller says it's enabled and has a value.
	if c.FixedApEnabled && c.FixedApMAC != "" {
		m.FixedApMAC = types.StringValue(c.FixedApMAC)
	} else {
		m.FixedApMAC = types.StringNull()
	}

	if len(c.NetworkMembersGroupIDs) > 0 {
		vals := make([]attr.Value, len(c.NetworkMembersGroupIDs))
		for i, id := range c.NetworkMembersGroupIDs {
			vals[i] = types.StringValue(id)
		}
		m.ClientGroupIDs = types.SetValueMust(types.StringType, vals)
	} else {
		m.ClientGroupIDs = types.SetNull(types.StringType)
	}

	// Treat nil Blocked as false — the absence of the field in the API
	// response means the device is not blocked.
	if c.Blocked != nil {
		m.Blocked = types.BoolValue(*c.Blocked)
	} else {
		m.Blocked = types.BoolValue(false)
	}
}
