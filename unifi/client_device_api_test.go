package unifi

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
