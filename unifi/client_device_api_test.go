package unifi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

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
