package unifi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A client record ID can become stale, for example after the controller
// recreates the record for an imported MAC. Updating a stale ID returns HTTP
// 400 with api.err.IdInvalid, which must be reported as *NotFoundError so the
// provider can recover by MAC. Any other failure must keep its original error.
func TestUpdateClientDeviceErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		missing    bool
	}{
		{"stale ID", `{"meta":{"rc":"error","msg":"api.err.IdInvalid"},"data":[]}`, 400, true},
		{"not found", `{"meta":{"rc":"error","msg":"api.err.NotFound"},"data":[]}`, 404, true},
		{"unrelated bad request", `{"meta":{"rc":"error","msg":"api.err.InvalidPayload"},"data":[]}`, 400, false},
		{"message with ID suffix", `{"meta":{"rc":"error","msg":"api.err.IdInvalidFoo"},"data":[]}`, 400, false},
		{"message mentioned elsewhere", `{"meta":{"rc":"error","msg":"api.err.InvalidPayload"},"data":[],"detail":"api.err.IdInvalid"}`, 400, false},
		{"malformed body", `api.err.IdInvalid`, 400, false},
		{"empty body", ``, 400, false},
		{"other status", `{"meta":{"rc":"error","msg":"api.err.IdInvalid"},"data":[]}`, 409, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				require.Equal(t, http.MethodPut, req.Method)
				require.Equal(t, "/proxy/network/api/s/office/rest/user/stale-id", req.URL.Path)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			_, err := newTestClient(t, srv.URL, false).UpdateClientDevice(t.Context(), "office", &Client{ID: "stale-id", MAC: "aa:bb:cc:dd:ee:ff"})
			require.Error(t, err)
			var missing *NotFoundError
			if tc.missing {
				require.ErrorAs(t, err, &missing)
				return
			}
			require.NotErrorAs(t, err, &missing)
			var httpErr *HTTPError
			require.ErrorAs(t, err, &httpErr, "other failures must keep the controller response")
			require.Equal(t, tc.status, httpErr.StatusCode)
		})
	}
}

// Only updates translate api.err.IdInvalid; reads keep the original error.
func TestGetClientDeviceKeepsIdInvalid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"meta":{"rc":"error","msg":"api.err.IdInvalid"},"data":[]}`)
	}))
	defer srv.Close()
	_, err := newTestClient(t, srv.URL, false).GetClientDevice(t.Context(), "office", "stale-id")
	var httpErr *HTTPError
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, http.StatusBadRequest, httpErr.StatusCode)
}
func TestClientDecodesLastConnectionNetworkID(t *testing.T) {
	var c Client
	require.NoError(t, json.Unmarshal([]byte(`{"_id":"client-id","mac":"aa:bb:cc:dd:ee:ff","use_fixedip":true,"fixed_ip":"10.0.0.20","last_connection_network_id":"seen-network"}`), &c))
	assert.Equal(t, "seen-network", c.LastConnectionNetworkID)
	assert.Empty(t, c.NetworkID)
}

func TestClientReservationNetworkID(t *testing.T) {
	enabled, disabled := true, false
	for _, tc := range []struct {
		name string
		c    Client
		want string
	}{
		{"explicit network wins", Client{UseFixedIP: true, FixedIP: "10.0.0.20", NetworkID: "explicit", LastConnectionNetworkID: "seen"}, "explicit"},
		{"fixed reservation without network falls back", Client{UseFixedIP: true, FixedIP: "10.0.0.20", LastConnectionNetworkID: "seen"}, "seen"},
		{"disabled override still falls back", Client{UseFixedIP: true, FixedIP: "10.0.0.20", LastConnectionNetworkID: "seen", VirtualNetworkOverrideEnabled: &disabled}, "seen"},
		{"no fallback when override is enabled", Client{UseFixedIP: true, FixedIP: "10.0.0.20", LastConnectionNetworkID: "seen", VirtualNetworkOverrideEnabled: &enabled, VirtualNetworkOverrideID: "override"}, ""},
		{"no fallback when override is enabled without ID", Client{UseFixedIP: true, FixedIP: "10.0.0.20", LastConnectionNetworkID: "seen", VirtualNetworkOverrideEnabled: &enabled}, ""},
		{"no fallback without fixed IP enabled", Client{FixedIP: "10.0.0.20", LastConnectionNetworkID: "seen"}, ""},
		{"no fallback without fixed IP value", Client{UseFixedIP: true, LastConnectionNetworkID: "seen"}, ""},
		{"no fallback for an ordinary client", Client{LastConnectionNetworkID: "seen"}, ""},
		{"nothing to report", Client{UseFixedIP: true, FixedIP: "10.0.0.20"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.c.ReservationNetworkID())
		})
	}
}

// The last connection network is controller-reported and must never be
// written back, either as network_id or as its own field.
func TestBuildClientDeviceRequestIgnoresLastConnectionNetwork(t *testing.T) {
	for _, tc := range []struct {
		name        string
		c           Client
		wantNetwork string
		wantFixed   bool
	}{
		{"without explicit network", Client{MAC: "aa:bb:cc:dd:ee:ff", UseFixedIP: true, FixedIP: "10.0.0.20", LastConnectionNetworkID: "seen"}, "", false},
		{"with explicit network", Client{MAC: "aa:bb:cc:dd:ee:ff", UseFixedIP: true, FixedIP: "10.0.0.20", NetworkID: "explicit", LastConnectionNetworkID: "seen"}, "explicit", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := BuildClientDeviceRequest(&tc.c)
			assert.Equal(t, tc.wantNetwork, req.NetworkID)
			require.NotNil(t, req.UseFixedIP)
			assert.Equal(t, tc.wantFixed, *req.UseFixedIP)
			body, err := json.Marshal(clientDeviceUpdateRequest{ID: "client-id", clientDeviceRequest: req})
			require.NoError(t, err)
			assert.NotContains(t, string(body), "last_connection")
			assert.NotContains(t, string(body), "seen")
		})
	}
}
