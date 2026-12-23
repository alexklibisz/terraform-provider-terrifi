package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

// A reservation created in the controller UI has use_fixedip and fixed_ip but
// no network_id; the controller resolves the DHCP scope from the IP subnet and
// reports the client's network as last_connection_network_id.
const uiReservation = `{"_id":"client-id","mac":"aa:bb:cc:dd:ee:ff","name":"Printer","use_fixedip":true,"fixed_ip":"10.0.0.20","last_connection_network_id":"seen-network"}`

// fakeClientController serves one /rest/user record and records writes.
type fakeClientController struct {
	mu     sync.Mutex
	record map[string]any
	writes []string
}

func newFakeClientController(t *testing.T, record string) (*fakeClientController, *httptest.Server) {
	t.Helper()
	f := &fakeClientController{}
	require.NoError(t, json.Unmarshal([]byte(record), &f.record))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.Contains(req.URL.Path, "/v2/") {
			if req.Method != http.MethodGet {
				f.mu.Lock()
				f.writes = append(f.writes, req.Method+" "+req.URL.Path)
				f.mu.Unlock()
			}
			fmt.Fprint(w, `{}`)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if req.Method == http.MethodPut {
			body, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			f.writes = append(f.writes, string(body))
			var update map[string]any
			require.NoError(t, json.Unmarshal(body, &update))
			maps.Copy(f.record, update)
		} else {
			require.Equal(t, http.MethodGet, req.Method, "unexpected controller write")
		}
		out, err := json.Marshal(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": []any{f.record}})
		require.NoError(t, err)
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func readClientDevice(t *testing.T, r *clientDeviceResource, state tfsdk.State) (tfsdk.State, clientDeviceResourceModel) {
	t.Helper()
	resp := resource.ReadResponse{State: state}
	r.Read(t.Context(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	var model clientDeviceResourceModel
	require.False(t, resp.State.Get(t.Context(), &model).HasError())
	return resp.State, model
}

func clientDeviceSchemaState(t *testing.T, r *clientDeviceResource, model clientDeviceResourceModel) tfsdk.State {
	t.Helper()
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	state := tfsdk.State{Schema: schema.Schema}
	require.False(t, state.Set(t.Context(), &model).HasError())
	return state
}

// Import of a UI-created reservation stays zero-diff against a configuration
// that names the network, without writing to the controller.
func TestClientDeviceImportReservationNetworkFallback(t *testing.T) {
	for _, tc := range []struct {
		name, record, want string
	}{
		{"missing network uses last connection", uiReservation, "seen-network"},
		{"explicit network wins", `{"_id":"client-id","mac":"aa:bb:cc:dd:ee:ff","use_fixedip":true,"fixed_ip":"10.0.0.20","network_id":"explicit-network","last_connection_network_id":"seen-network"}`, "explicit-network"},
		{"network override disables fallback", `{"_id":"client-id","mac":"aa:bb:cc:dd:ee:ff","use_fixedip":true,"fixed_ip":"10.0.0.20","virtual_network_override_enabled":true,"virtual_network_override_id":"override-network","last_connection_network_id":"override-network"}`, ""},
		{"no reservation disables fallback", `{"_id":"client-id","mac":"aa:bb:cc:dd:ee:ff","use_fixedip":false,"fixed_ip":"10.0.0.20","last_connection_network_id":"seen-network"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newFakeClientController(t, tc.record)
			r := &clientDeviceResource{client: newTestClient(t, srv.URL, false)}
			imported := clientDeviceImportState(t, r, "client-id")
			require.False(t, imported.Diagnostics.HasError(), imported.Diagnostics)
			state := imported.State
			for range 2 {
				var model clientDeviceResourceModel
				state, model = readClientDevice(t, r, state)
				if tc.want == "" {
					require.True(t, model.NetworkID.IsNull(), "network_id = %s", model.NetworkID)
				} else {
					require.Equal(t, tc.want, model.NetworkID.ValueString())
				}
			}
			require.Empty(t, f.writes, "import and refresh must be read-only")
		})
	}
}

// Ordinary refresh fills an absent network_id from the fallback, but keeps a
// network_id already in state and never invents one for a network override.
func TestClientDeviceRefreshReservationNetworkFallback(t *testing.T) {
	for _, tc := range []struct {
		name, record   string
		prior          types.String
		override, want string
	}{
		{"absent network is hydrated", uiReservation, types.StringNull(), "", "seen-network"},
		{"configured network is kept", uiReservation, types.StringValue("configured-network"), "", "configured-network"},
		{"override without network stays null", `{"_id":"client-id","mac":"aa:bb:cc:dd:ee:ff","use_fixedip":true,"fixed_ip":"10.0.0.20","virtual_network_override_enabled":true,"virtual_network_override_id":"override-network","last_connection_network_id":"override-network"}`, types.StringNull(), "override-network", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newFakeClientController(t, tc.record)
			r := &clientDeviceResource{client: newTestClient(t, srv.URL, false)}
			prior := clientDeviceResourceModel{
				ID: types.StringValue("client-id"), Site: types.StringValue("default"), MAC: types.StringValue("aa:bb:cc:dd:ee:ff"),
				FixedIP: types.StringValue("10.0.0.20"), NetworkID: tc.prior, NetworkOverrideID: stringValueOrNull(tc.override),
				ClientGroupIDs: types.SetNull(types.StringType), Blocked: types.BoolValue(false),
			}
			_, model := readClientDevice(t, r, clientDeviceSchemaState(t, r, prior))
			if tc.want == "" {
				require.True(t, model.NetworkID.IsNull(), "network_id = %s", model.NetworkID)
			} else {
				require.Equal(t, tc.want, model.NetworkID.ValueString())
			}
			require.Empty(t, f.writes, "refresh must be read-only")
		})
	}
}

// An unrelated update after import writes only configured values. The
// controller-reported last connection network is never sent.
func TestClientDeviceUpdateAfterFallbackImport(t *testing.T) {
	for _, tc := range []struct {
		name, network, override string
		fixedIP                 bool
		wantNetwork             any
	}{
		{"configured network matches fallback", "seen-network", "", true, "seen-network"},
		{"configured network differs from fallback", "configured-network", "", true, "configured-network"},
		{"reservation removed", "", "", false, nil},
		{"override provides network", "", "override-network", true, "override-network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newFakeClientController(t, uiReservation)
			r := &clientDeviceResource{client: newTestClient(t, srv.URL, false)}
			imported := clientDeviceImportState(t, r, "client-id")
			require.False(t, imported.Diagnostics.HasError(), imported.Diagnostics)
			state, model := readClientDevice(t, r, imported.State)
			require.Equal(t, "seen-network", model.NetworkID.ValueString())

			planned := model
			planned.Name = types.StringValue("Renamed")
			planned.NetworkID = stringValueOrNull(tc.network)
			planned.NetworkOverrideID = stringValueOrNull(tc.override)
			if !tc.fixedIP {
				planned.FixedIP = types.StringNull()
			}
			plan := clientDeviceSchemaState(t, r, planned)
			update := resource.UpdateResponse{State: state}
			r.Update(t.Context(), resource.UpdateRequest{State: state, Plan: tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw}}, &update)
			require.False(t, update.Diagnostics.HasError(), update.Diagnostics)

			var puts []map[string]any
			for _, w := range f.writes {
				if strings.HasPrefix(w, "{") {
					var body map[string]any
					require.NoError(t, json.Unmarshal([]byte(w), &body))
					puts = append(puts, body)
				}
			}
			require.Len(t, puts, 1)
			require.NotContains(t, puts[0], "last_connection_network_id")
			require.Equal(t, tc.wantNetwork, puts[0]["network_id"])
			require.Equal(t, "Renamed", puts[0]["name"])

			var updated clientDeviceResourceModel
			require.False(t, update.State.Get(t.Context(), &updated).HasError())
			require.Equal(t, planned.NetworkID, updated.NetworkID, "state must match the plan")
		})
	}
}
