package provider

import (
	"encoding/json"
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

// Importing and reading networks from a console whose WireGuard servers report
// local_port as a string or a number succeeds for the LAN and for each
// WireGuard network, so a decode error never blocks a plan.
func TestNetworkImportAndRead_WireGuardLocalPort(t *testing.T) {
	networks := map[string]string{
		"net-lan":       `{"_id":"net-lan","purpose":"corporate","name":"Default","networkgroup":"LAN","ip_subnet":"192.168.10.1/24","internet_access_enabled":true,"enabled":true}`,
		"net-wg-string": `{"_id":"net-wg-string","purpose":"remote-user-vpn","vpn_type":"wireguard-server","name":"WireGuard String","local_port":"51820","enabled":true}`,
		"net-wg-number": `{"_id":"net-wg-number","purpose":"remote-user-vpn","vpn_type":"wireguard-server","name":"WireGuard Number","local_port":51821,"enabled":true}`,
	}
	const prefix = "/proxy/network/api/s/default/rest/networkconf/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		network, ok := networks[strings.TrimPrefix(req.URL.Path, prefix)]
		if req.Method != http.MethodGet || !strings.HasPrefix(req.URL.Path, prefix) || !ok {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]string{"rc": "ok"}, "data": []json.RawMessage{json.RawMessage(network)}})
	}))
	defer server.Close()

	r := &networkResource{client: newTestClient(t, server.URL, false)}
	r.client.Site = "default"
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)

	for id, want := range map[string][2]string{
		"net-lan":       {"corporate", "Default"},
		"net-wg-string": {"remote-user-vpn", "WireGuard String"},
		"net-wg-number": {"remote-user-vpn", "WireGuard Number"},
	} {
		t.Run(id, func(t *testing.T) {
			state := tfsdk.State{Schema: schema.Schema}
			require.False(t, state.Set(t.Context(), &networkResourceModel{DHCPDns: types.ListNull(types.StringType)}).HasError())
			imported := resource.ImportStateResponse{State: state}
			r.ImportState(t.Context(), resource.ImportStateRequest{ID: id}, &imported)
			require.False(t, imported.Diagnostics.HasError(), imported.Diagnostics)

			read := resource.ReadResponse{State: imported.State}
			r.Read(t.Context(), resource.ReadRequest{State: imported.State}, &read)
			require.False(t, read.Diagnostics.HasError(), read.Diagnostics)
			var model networkResourceModel
			require.False(t, read.State.Get(t.Context(), &model).HasError())
			assert.Equal(t, id, model.ID.ValueString())
			assert.Equal(t, want[0], model.Purpose.ValueString())
			assert.Equal(t, want[1], model.Name.ValueString())
		})
	}
}
