package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeUUIDNetworkID returns a network ID in the random UUID format of UniFi
// Network 11, which, unlike a MongoDB ObjectID, embeds no creation time.
func fakeUUIDNetworkID(n int) string {
	return fmt.Sprintf("7c9e6679-7425-40de-944b-%012x", n)
}

// createTestNetwork creates a corporate network through the terrifi_network
// resource, as Terraform would, and returns its ID.
func createTestNetwork(t *testing.T, client *Client, name string) string {
	t.Helper()
	resp := runNetworkCreate(t, client, name)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var created networkResourceModel
	require.False(t, resp.State.Get(t.Context(), &created).HasError())
	require.NotEmpty(t, created.ID.ValueString())
	return created.ID.ValueString()
}

// runNetworkCreate runs terrifi_network's Create for a corporate network on
// the default site.
func runNetworkCreate(t *testing.T, client *Client, name string) resource.CreateResponse {
	t.Helper()
	r := &networkResource{client: client}
	var schemaResp resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)
	plan := networkResourceModel{
		ID:                    types.StringUnknown(),
		Site:                  types.StringValue("default"),
		Name:                  types.StringValue(name),
		Purpose:               types.StringValue("corporate"),
		VLANId:                types.Int64Null(),
		Subnet:                types.StringNull(),
		NetworkGroup:          types.StringNull(),
		DHCPEnabled:           types.BoolNull(),
		DHCPStart:             types.StringNull(),
		DHCPStop:              types.StringNull(),
		DHCPLease:             types.Int64Null(),
		DHCPDns:               types.ListNull(types.StringType),
		InternetAccessEnabled: types.BoolNull(),
	}
	raw := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, raw.Set(t.Context(), &plan).HasError())
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(t.Context(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: raw.Raw}}, &resp)
	return resp
}

// A port profile tagging a network created earlier in the same apply is
// verified and repaired even when the controller assigns UUID network IDs.
func TestSettleFreshTaggedNetworks_UUIDNetworkCreatedByProvider(t *testing.T) {
	fake, r, _, _ := setupSettleTest(t)
	fresh := createTestNetwork(t, r.client, "fresh")
	require.Contains(t, fresh, "-", "Network 11 IDs are UUIDs")
	lan, err := r.client.ListLANNetworkIDs(t.Context(), "default")
	require.NoError(t, err)
	m := defaultPortProfileModel("settle")
	m.NativeNetworkID = types.StringValue(testNetA)
	m.TaggedVLANMgmt = types.StringValue("custom")
	m.TaggedNetworkIDs = stringSet(testNetC, fresh)

	sent := mustModelToAPI(t, &m, lan)
	fake.excludeAfterWrite = []string{fresh}
	written, err := r.client.CreatePortProfile(t.Context(), "default", sent)
	require.NoError(t, err)
	sent.ID = written.ID

	got, err := r.settleFreshTaggedNetworks(t.Context(), "default", &m, sent, written)
	require.NoError(t, err)
	assert.NotContains(t, got.ExcludedNetworkIDs, fresh)
	assert.Equal(t, []string{"POST", "GET", "GET", "PUT"}, requestMethods(fake))
}

// A UUID network the provider did not create is established: no extra requests.
func TestSettleFreshTaggedNetworks_UUIDNetworkNotCreatedByProvider(t *testing.T) {
	fake, r, _, _ := setupSettleTest(t)
	other := fakeUUIDNetworkID(999)
	fake.networks = append(fake.networks, map[string]any{"_id": other, "purpose": "corporate"})
	lan, err := r.client.ListLANNetworkIDs(t.Context(), "default")
	require.NoError(t, err)
	m := defaultPortProfileModel("settle")
	m.NativeNetworkID = types.StringValue(testNetA)
	m.TaggedVLANMgmt = types.StringValue("custom")
	m.TaggedNetworkIDs = stringSet(other)

	sent := mustModelToAPI(t, &m, lan)
	written, err := r.client.CreatePortProfile(t.Context(), "default", sent)
	require.NoError(t, err)
	sent.ID = written.ID
	got, err := r.settleFreshTaggedNetworks(t.Context(), "default", &m, sent, written)
	require.NoError(t, err)
	assert.Same(t, written, got)
	assert.Equal(t, []string{"POST"}, requestMethods(fake))
}

// withNetworkCreates serves terrifi_network creates with UUID IDs and passes
// every other request to next.
func withNetworkCreates(next http.HandlerFunc) http.HandlerFunc {
	n := 0
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/rest/networkconf") {
			next(w, req)
			return
		}
		var network map[string]any
		if err := json.NewDecoder(req.Body).Decode(&network); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		n++
		network["_id"] = fakeUUIDNetworkID(n)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": []any{network}})
	}
}

// A firewall policy matching a network created earlier in the same apply is
// verified and repaired even when the controller assigns UUID network IDs.
func TestSettleFreshNetworkPolicy_UUIDNetworkCreatedByProvider(t *testing.T) {
	api, r, sent, schedule, written := setupPolicySettleTest(t)
	server := httptest.NewServer(withNetworkCreates(api.serveHTTP))
	t.Cleanup(server.Close)
	r.client.BaseURL = server.URL
	fresh := createTestNetwork(t, r.client, "fresh")
	established := fakeUUIDNetworkID(999)
	sent.Source.IPs = []string{fresh}
	sent.Destination.IPs = []string{established}

	api.mu.Lock()
	api.stored.Source.NetworkIDs = []string{fresh}
	api.stored.Destination.NetworkIDs = []string{established}
	api.methods = nil
	// The controller's background job strips the fresh match and disables the policy.
	api.stored.Source.NetworkIDs = nil
	api.stored.Enabled = false
	api.mu.Unlock()

	got, err := r.settleFreshNetworkPolicy(t.Context(), "default", sent, schedule, written)
	require.NoError(t, err)
	require.True(t, networkPolicyMatches(sent, got.FirewallPolicy))
	api.mu.Lock()
	defer api.mu.Unlock()
	require.Equal(t, []string{"GET", "PUT", "GET"}, api.methods)
}
