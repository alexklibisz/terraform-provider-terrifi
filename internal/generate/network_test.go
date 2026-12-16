package generate

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Import generation over an HTTP networkconf list that mixes LANs with
// WireGuard servers reporting local_port as a string and as a number keeps the
// supported networks and skips the rest.
func TestNetworkBlocks_MixedListWithWireGuardLocalPort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/proxy/network/api/s/default/rest/networkconf" {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"meta":{"rc":"ok"},"data":[
			{"_id":"net-lan","purpose":"corporate","name":"Default","networkgroup":"LAN","ip_subnet":"192.168.10.1/24","internet_access_enabled":true,"enabled":true},
			{"_id":"net-wg-string","purpose":"remote-user-vpn","vpn_type":"wireguard-server","name":"WireGuard String","local_port":"51820","enabled":true},
			{"_id":"net-vlan","purpose":"vlan-only","name":"Cameras","vlan":30,"vlan_enabled":true,"enabled":true},
			{"_id":"net-wg-number","purpose":"remote-user-vpn","vpn_type":"wireguard-server","name":"WireGuard Number","local_port":51821,"enabled":true},
			{"_id":"net-wan","purpose":"wan","name":"Internet 1","enabled":true}
		]}`)
	}))
	defer server.Close()
	httpClient := retryablehttp.NewClient()
	httpClient.Logger = nil
	httpClient.RetryMax = 0
	client := &unifi.APIClient{BaseURL: server.URL, APIPath: "/proxy/network", HTTP: httpClient}

	networks, err := client.ListNetwork(t.Context(), "default")
	require.NoError(t, err)
	blocks := NetworkBlocks(networks)

	require.Len(t, blocks, 2)
	assert.Equal(t, "net-lan", blocks[0].ImportID)
	assert.Equal(t, "default", blocks[0].ResourceName)
	assert.Equal(t, "net-vlan", blocks[1].ImportID)
	assert.Equal(t, "cameras", blocks[1].ResourceName)

	var out bytes.Buffer
	require.NoError(t, WriteBlocks(&out, blocks))
	assert.Contains(t, out.String(), `subnet = "192.168.10.1/24"`)
	assert.Contains(t, out.String(), `vlan_id = 30`)
	assert.NotContains(t, out.String(), "WireGuard")
	assert.NotContains(t, out.String(), "local_port")
}
