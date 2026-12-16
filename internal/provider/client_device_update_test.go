package provider

import (
	"encoding/json"
	"fmt"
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

// An update of a client whose stored ID is stale must recover by MAC: it
// retries on the current record when one exists and creates one otherwise.
// Errors other than a stale or missing ID must fail without recovery.
func TestClientDeviceUpdateStaleID(t *testing.T) {
	const (
		mac       = "aa:bb:cc:dd:ee:ff"
		userPath  = "/proxy/network/api/s/office/rest/user"
		idInvalid = `{"meta":{"rc":"error","msg":"api.err.IdInvalid"},"data":[]}`
	)
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		listed     bool
		wantID     string
		wantErr    string
		wantRoutes []string
	}{
		{
			name: "stale ID retried on current record", status: 400, body: idInvalid, listed: true, wantID: "current-id",
			wantRoutes: []string{"PUT " + userPath + "/stale-id", "GET " + userPath, "PUT " + userPath + "/current-id"},
		},
		{
			name: "stale ID recreated when MAC is unknown", status: 400, body: idInvalid, wantID: "created-id",
			wantRoutes: []string{"PUT " + userPath + "/stale-id", "GET " + userPath, "POST " + userPath},
		},
		{
			name: "missing ID retried on current record", status: 404, body: `{"meta":{"rc":"error","msg":"api.err.NotFound"},"data":[]}`, listed: true, wantID: "current-id",
			wantRoutes: []string{"PUT " + userPath + "/stale-id", "GET " + userPath, "PUT " + userPath + "/current-id"},
		},
		{
			name: "unrelated bad request", status: 400, body: `{"meta":{"rc":"error","msg":"api.err.InvalidPayload"},"data":[]}`, listed: true, wantErr: "api.err.InvalidPayload",
			wantRoutes: []string{"PUT " + userPath + "/stale-id"},
		},
		{
			name: "malformed bad request", status: 400, body: `api.err.IdInvalid`, listed: true, wantErr: "(400)",
			wantRoutes: []string{"PUT " + userPath + "/stale-id"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var routes []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if strings.Contains(req.URL.Path, "/v2/") {
					fmt.Fprint(w, `{}`)
					return
				}
				mu.Lock()
				routes = append(routes, req.Method+" "+req.URL.Path)
				mu.Unlock()
				record := func(id string) {
					var body map[string]any
					require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					require.Equal(t, mac, body["mac"])
					require.Equal(t, "renamed", body["name"])
					fmt.Fprintf(w, `{"meta":{"rc":"ok"},"data":[{"_id":%q,"mac":%q,"name":"renamed"}]}`, id, mac)
				}
				switch req.Method + " " + req.URL.Path {
				case "PUT " + userPath + "/stale-id":
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.body)
				case "GET " + userPath:
					if tc.listed {
						fmt.Fprintf(w, `{"meta":{"rc":"ok"},"data":[{"_id":"other-id","mac":"11:22:33:44:55:66"},{"_id":"current-id","mac":%q}]}`, strings.ToUpper(mac))
						return
					}
					fmt.Fprint(w, `{"meta":{"rc":"ok"},"data":[]}`)
				case "PUT " + userPath + "/current-id":
					record("current-id")
				case "POST " + userPath:
					record("created-id")
				default:
					http.Error(w, "unexpected request", http.StatusTeapot)
				}
			}))
			defer srv.Close()

			r := &clientDeviceResource{client: newTestClient(t, srv.URL, false)}
			var schema resource.SchemaResponse
			r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
			model := clientDeviceResourceModel{
				ID: types.StringValue("stale-id"), Site: types.StringValue("office"), MAC: types.StringValue(mac),
				Name: types.StringValue("original"), ClientGroupIDs: types.SetNull(types.StringType), Blocked: types.BoolValue(false),
			}
			state := tfsdk.State{Schema: schema.Schema}
			require.False(t, state.Set(t.Context(), &model).HasError())
			model.Name = types.StringValue("renamed")
			plan := tfsdk.Plan{Schema: schema.Schema}
			require.False(t, plan.Set(t.Context(), &model).HasError())

			resp := resource.UpdateResponse{State: state}
			r.Update(t.Context(), resource.UpdateRequest{State: state, Plan: plan}, &resp)
			require.Equal(t, tc.wantRoutes, routes)
			if tc.wantErr != "" {
				require.True(t, resp.Diagnostics.HasError())
				require.Equal(t, "Error Updating Client Device", resp.Diagnostics.Errors()[0].Summary())
				require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantErr)
				return
			}
			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			var got clientDeviceResourceModel
			require.False(t, resp.State.Get(t.Context(), &got).HasError())
			require.Equal(t, tc.wantID, got.ID.ValueString())
			require.Equal(t, "renamed", got.Name.ValueString())
			require.Equal(t, mac, got.MAC.ValueString())
		})
	}
}
