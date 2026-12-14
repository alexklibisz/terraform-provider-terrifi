package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// clientGroupType is the type value the v2 network-members-group API uses for
// client groups (the "Groups" feature visible in the UniFi UI). The endpoint
// also supports "USERS" (legacy QoS user groups), which terrifi does not
// manage via this resource.
const clientGroupType = "CLIENTS"

var (
	_ resource.Resource                = &clientGroupResource{}
	_ resource.ResourceWithImportState = &clientGroupResource{}
)

func NewClientGroupResource() resource.Resource {
	return &clientGroupResource{}
}

type clientGroupResource struct {
	client *Client
}

type clientGroupResourceModel struct {
	ID   types.String `tfsdk:"id"`
	Site types.String `tfsdk:"site"`
	Name types.String `tfsdk:"name"`
}

func (r *clientGroupResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_client_group"
}

func (r *clientGroupResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a client group on the UniFi controller. " +
			"Client groups can be referenced when assigning client devices.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the client group.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"site": schema.StringAttribute{
				MarkdownDescription: "The site to associate the client group with. Defaults to the provider site.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the client group. Must be 1-128 characters.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 128),
				},
			},
		},
	}
}

func (r *clientGroupResource) Configure(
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

func (r *clientGroupResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan clientGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(plan.Site)
	group := r.modelToAPI(&plan)

	created, err := r.client.CreateNetworkMembersGroup(ctx, site, group)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Client Group", err.Error())
		return
	}

	r.apiToModel(created, &plan, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clientGroupResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var state clientGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(state.Site)

	group, err := r.client.GetNetworkMembersGroup(ctx, site, state.ID.ValueString())
	if err != nil {
		if _, ok := err.(*unifi.NotFoundError); ok {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Client Group",
			fmt.Sprintf("Could not read client group %s: %s", state.ID.ValueString(), err.Error()),
		)
		return
	}

	r.apiToModel(group, &state, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *clientGroupResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var state, plan clientGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyPlanToState(&plan, &state)

	site := r.client.SiteOrDefault(state.Site)
	group := r.modelToAPI(&state)
	group.ID = state.ID.ValueString()

	updated, err := r.client.UpdateNetworkMembersGroup(ctx, site, group)
	if err != nil {
		resp.Diagnostics.AddError("Error Updating Client Group", err.Error())
		return
	}

	r.apiToModel(updated, &state, site)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *clientGroupResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var state clientGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site := r.client.SiteOrDefault(state.Site)

	// Retry on ObjectReferredBy errors. When a client device is moved between
	// groups or deleted, the controller may take a moment to fully clear the
	// back-reference from the group. This causes a 400 ObjectReferredBy error
	// if Terraform tries to delete the group concurrently. A brief retry loop
	// accommodates the controller's eventual consistency.
	const maxRetries = 5
	for i := range maxRetries {
		err := r.client.DeleteNetworkMembersGroup(ctx, site, state.ID.ValueString())
		if err == nil {
			return
		}
		if strings.Contains(err.Error(), "ObjectReferredBy") && i < maxRetries-1 {
			time.Sleep(time.Duration(i+1) * time.Second)
			continue
		}
		resp.Diagnostics.AddError("Error Deleting Client Group", err.Error())
		return
	}
}

func (r *clientGroupResource) ImportState(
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

// ---------------------------------------------------------------------------
// Helper methods
// ---------------------------------------------------------------------------

func (r *clientGroupResource) applyPlanToState(plan, state *clientGroupResourceModel) {
	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		state.Name = plan.Name
	}
}

func (r *clientGroupResource) modelToAPI(m *clientGroupResourceModel) *unifi.NetworkMembersGroup {
	// Members are managed on the client device side via network_members_group_ids.
	// Always send an empty slice rather than nil so the API gets a concrete list.
	return &unifi.NetworkMembersGroup{
		Name:    m.Name.ValueString(),
		Type:    clientGroupType,
		Members: []string{},
	}
}

func (r *clientGroupResource) apiToModel(group *unifi.NetworkMembersGroup, m *clientGroupResourceModel, site string) {
	m.ID = types.StringValue(group.ID)
	m.Site = types.StringValue(site)
	m.Name = types.StringValue(group.Name)
}
