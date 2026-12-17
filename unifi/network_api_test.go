package unifi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Verifies the workaround that strips quotes from string-encoded
// ipv6_ra_preferred_lifetime values so the SDK's Network.UnmarshalJSON does not
// fail on payloads from controllers that emit the field as a JSON string.
func TestFixNetworkBytes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "string ipv6_ra_preferred_lifetime gets unquoted",
			in:   `{"ipv6_ra_preferred_lifetime":"14400"}`,
			want: `{"ipv6_ra_preferred_lifetime":14400}`,
		},
		{
			name: "string with spaces around colon gets unquoted",
			in:   `{"ipv6_ra_preferred_lifetime" : "14400"}`,
			want: `{"ipv6_ra_preferred_lifetime":14400}`,
		},
		{
			name: "numeric ipv6_ra_preferred_lifetime is left alone",
			in:   `{"ipv6_ra_preferred_lifetime":14400}`,
			want: `{"ipv6_ra_preferred_lifetime":14400}`,
		},
		{
			name: "empty string becomes null",
			in:   `{"ipv6_ra_preferred_lifetime":""}`,
			want: `{"ipv6_ra_preferred_lifetime":null}`,
		},
		{
			name: "null is left alone",
			in:   `{"ipv6_ra_preferred_lifetime":null}`,
			want: `{"ipv6_ra_preferred_lifetime":null}`,
		},
		{
			name: "other string fields are not affected",
			in:   `{"name":"LAN","ipv6_ra_preferred_lifetime":"14400"}`,
			want: `{"name":"LAN","ipv6_ra_preferred_lifetime":14400}`,
		},
		{
			name: "multiple networks all coerced",
			in:   `[{"ipv6_ra_preferred_lifetime":"14400"},{"ipv6_ra_preferred_lifetime":""}]`,
			want: `[{"ipv6_ra_preferred_lifetime":14400},{"ipv6_ra_preferred_lifetime":null}]`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(fixNetworkBytes([]byte(tc.in)))
			assert.Equal(t, tc.want, got)
		})
	}
}

// Verifies that a networkconf payload with a string-encoded
// ipv6_ra_preferred_lifetime decodes cleanly after the workaround. Without it
// the SDK's Network.UnmarshalJSON returns "cannot unmarshal string into Go
// struct field .Alias.ipv6_ra_preferred_lifetime of type int64".
func TestFixNetworkBytes_decodesIntoUnifiNetwork(t *testing.T) {
	const payload = `{
		"meta": {"rc": "ok"},
		"data": [{
			"_id": "abc123",
			"name": "LAN",
			"ipv6_ra_preferred_lifetime": "14400"
		}]
	}`

	// The local contract decodes the controller response directly.
	var rawEnvelope struct {
		Data []Network `json:"data"`
	}
	rawErr := json.Unmarshal([]byte(payload), &rawEnvelope)
	require.NoError(t, rawErr, "local contract accepts string-encoded IPv6 lifetimes")

	patched := fixNetworkBytes([]byte(payload))
	var envelope struct {
		Data []Network `json:"data"`
	}
	require.NoError(t, json.Unmarshal(patched, &envelope))
	require.Len(t, envelope.Data, 1)

	n := envelope.Data[0]
	require.NotNil(t, n.IPV6RaPreferredLifetime)
	assert.Equal(t, int64(14400), *n.IPV6RaPreferredLifetime)
}

// TestUpdateNetworkManagedFreshRead exercises the HTTP update path with stale
// cached data, a disabled network, and UI changes between consecutive updates.
func TestUpdateNetworkManagedFreshRead(t *testing.T) {
	for _, emptyPutResponse := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty PUT response=%t", emptyPutResponse), func(t *testing.T) {
			stored := map[string]any{
				"_id": "net-1", "purpose": "corporate", "name": "original", "enabled": false,
				"mdns_enabled": true, "domain_name": "ui.example",
				"ipv6_interface_type": "pd", "ipv6_pd_interface": "wan",
				"ipv6_ra_preferred_lifetime": "14400",
			}
			var mu sync.Mutex
			gets, puts := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if req.URL.Path != "/proxy/network/api/s/default/rest/networkconf/net-1" {
					http.NotFound(w, req)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch req.Method {
				case http.MethodGet:
					gets++
				case http.MethodPut:
					puts++
					var body map[string]any
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						http.Error(w, err.Error(), http.StatusBadRequest)
						return
					}
					for _, key := range []string{"enabled", "mdns_enabled", "domain_name", "ipv6_interface_type", "ipv6_pd_interface", "ipv6_ra_preferred_lifetime"} {
						assert.Equal(t, stored[key], body[key], "preserve %s", key)
					}
					stored = body
					if emptyPutResponse {
						_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[]}`))
						return
					}
				default:
					http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]string{"rc": "ok"}, "data": []any{stored}})
			}))
			defer server.Close()
			client := &APIClient{BaseURL: server.URL, APIPath: "/proxy/network", HTTP: newRetryableHTTPClient(false), cache: newResponseCache()}
			url := client.NetworkURL("default", "net-1")
			// A stale refresh result must not overwrite the latest controller settings.
			client.cache.set(url, []byte(`{"meta":{"rc":"ok"},"data":[{"_id":"net-1","purpose":"corporate","enabled":true,"domain_name":"stale.example"}]}`))
			for _, name := range []string{"renamed", "renamed-again"} {
				updated, err := client.UpdateNetworkManaged(t.Context(), "default", "net-1", map[string]any{"name": name})
				require.NoError(t, err)
				require.NotNil(t, updated.Name)
				assert.Equal(t, name, *updated.Name)
				assert.False(t, updated.Enabled)
				require.NotNil(t, updated.IPV6RaPreferredLifetime)
				assert.Equal(t, int64(14400), *updated.IPV6RaPreferredLifetime)
				// Re-prime the cache before a UI edit that does not invalidate it.
				_, err = client.GetNetwork(t.Context(), "default", "net-1")
				require.NoError(t, err)
				mu.Lock()
				stored["domain_name"] = "changed-in-ui.example"
				stored["mdns_enabled"] = false
				mu.Unlock()
			}
			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, 2, puts)
			assert.GreaterOrEqual(t, gets, 2, "each update must read the controller")
		})
	}
}

// wireGuardMixedNetworks is a networkconf list as returned by a console with
// WireGuard VPN servers, which report local_port as a JSON string or number.
const wireGuardMixedNetworks = `[
	{"_id":"net-lan","purpose":"corporate","name":"Default","networkgroup":"LAN","ip_subnet":"192.168.10.1/24","enabled":true},
	{"_id":"net-vlan","purpose":"vlan-only","name":"Cameras","vlan":30,"vlan_enabled":true,"enabled":true},
	{"_id":"net-wg-string","purpose":"remote-user-vpn","vpn_type":"wireguard-server","name":"WireGuard String","local_port":"51820","enabled":true},
	{"_id":"net-wg-number","purpose":"remote-user-vpn","vpn_type":"wireguard-server","name":"WireGuard Number","local_port":51821,"enabled":true},
	{"_id":"net-wan","purpose":"wan","name":"Internet 1","enabled":true}
]`

// newWireGuardNetworkServer serves wireGuardMixedNetworks from rest/networkconf
// and accepts PUTs to a single network, recording each PUT body.
func newWireGuardNetworkServer(t *testing.T) (*APIClient, func() []map[string]json.RawMessage) {
	t.Helper()
	var stored []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(wireGuardMixedNetworks), &stored))
	var mu sync.Mutex
	var puts []map[string]json.RawMessage
	const prefix = "/proxy/network/api/s/default/rest/networkconf"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reply := func(data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]string{"rc": "ok"}, "data": data})
		}
		if req.URL.Path == prefix && req.Method == http.MethodGet {
			reply(stored)
			return
		}
		id := strings.TrimPrefix(req.URL.Path, prefix+"/")
		for i, n := range stored {
			if string(n["_id"]) != `"`+id+`"` {
				continue
			}
			switch req.Method {
			case http.MethodGet:
				reply([]any{n})
			case http.MethodPut:
				var body map[string]json.RawMessage
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				puts = append(puts, body)
				stored[i] = body
				reply([]any{body})
			default:
				http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
			}
			return
		}
		http.NotFound(w, req)
	}))
	t.Cleanup(server.Close)
	client := &APIClient{BaseURL: server.URL, APIPath: "/proxy/network", HTTP: newRetryableHTTPClient(false)}
	return client, func() []map[string]json.RawMessage {
		mu.Lock()
		defer mu.Unlock()
		return puts
	}
}

// A networkconf list mixing LANs with WireGuard servers whose local_port is a
// string or a number decodes through every client read path.
func TestNetworkList_WireGuardLocalPortStringAndNumber(t *testing.T) {
	client, _ := newWireGuardNetworkServer(t)

	networks, err := client.ListNetwork(t.Context(), "default")
	require.NoError(t, err)
	got := map[string]string{}
	for _, n := range networks {
		require.NotNil(t, n.Name)
		got[n.ID] = n.Purpose + "/" + *n.Name
	}
	assert.Equal(t, map[string]string{
		"net-lan":       "corporate/Default",
		"net-vlan":      "vlan-only/Cameras",
		"net-wg-string": "remote-user-vpn/WireGuard String",
		"net-wg-number": "remote-user-vpn/WireGuard Number",
		"net-wan":       "wan/Internet 1",
	}, got)

	for _, id := range []string{"net-lan", "net-wg-string", "net-wg-number"} {
		n, err := client.GetNetwork(t.Context(), "default", id)
		require.NoError(t, err, id)
		assert.Equal(t, id, n.ID)
	}

	lan, err := client.ListLANNetworkIDs(t.Context(), "default")
	require.NoError(t, err)
	assert.Equal(t, []string{"net-lan"}, lan)
}

// A managed update writes local_port back exactly as the controller stored it,
// keeping the string or number encoding.
func TestUpdateNetworkManaged_PreservesWireGuardLocalPortEncoding(t *testing.T) {
	client, puts := newWireGuardNetworkServer(t)
	for id, want := range map[string]string{"net-wg-string": `"51820"`, "net-wg-number": `51821`} {
		updated, err := client.UpdateNetworkManaged(t.Context(), "default", id, map[string]any{"name": "renamed"})
		require.NoError(t, err, id)
		require.NotNil(t, updated.Name)
		assert.Equal(t, "renamed", *updated.Name)
		body := puts()[len(puts())-1]
		assert.Equal(t, `"`+id+`"`, string(body["_id"]))
		assert.Equal(t, want, string(body["local_port"]), id)
		assert.Equal(t, `"wireguard-server"`, string(body["vpn_type"]), id)
	}
}

// TestNetworkDomainAndBootJSON checks the wire names of the DHCP domain and
// network boot fields, and that an explicit empty domain name is serialized.
func TestNetworkDomainAndBootJSON(t *testing.T) {
	var n Network
	require.NoError(t, json.Unmarshal([]byte(`{"domain_name":"lan.example","dhcpd_boot_enabled":true,"dhcpd_boot_server":"192.0.2.10","dhcpd_boot_filename":"pxelinux.0"}`), &n))
	require.NotNil(t, n.DomainName)
	assert.Equal(t, "lan.example", *n.DomainName)
	require.NotNil(t, n.DHCPDBootEnabled)
	assert.True(t, *n.DHCPDBootEnabled)
	require.NotNil(t, n.DHCPDBootServer)
	assert.Equal(t, "192.0.2.10", *n.DHCPDBootServer)
	require.NotNil(t, n.DHCPDBootFilename)
	assert.Equal(t, "pxelinux.0", *n.DHCPDBootFilename)

	empty := ""
	b, err := json.Marshal(Network{DomainName: &empty})
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(b, &body))
	assert.Equal(t, "", body["domain_name"])
	for _, k := range []string{"dhcpd_boot_enabled", "dhcpd_boot_server", "dhcpd_boot_filename"} {
		assert.NotContains(t, body, k, "unset boot fields must not be sent")
	}
}
