package unifi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A policy created in the UniFi UI with an ICMP type and a destination port
// list, shaped like the v2 firewall-policies response.
const firewallPolicyICMPAndPortListJSON = `{
	"_id": "pol-1",
	"name": "UI policy",
	"enabled": true,
	"action": "ALLOW",
	"ip_version": "BOTH",
	"protocol": "icmp",
	"icmp_typename": "ECHO_REQUEST",
	"icmp_v6_typename": "ANY",
	"connection_state_type": "ALL",
	"index": 10000,
	"source": {
		"zone_id": "zone-src",
		"matching_target": "ANY",
		"port_matching_type": "SPECIFIC",
		"port": "8000-8100"
	},
	"destination": {
		"zone_id": "zone-dst",
		"matching_target": "ANY",
		"port_matching_type": "SPECIFIC",
		"port": "80,443,32400"
	},
	"schedule": {"mode": "ALWAYS"}
}`

func TestFirewallPolicyResponseICMPTypenames(t *testing.T) {
	var raw FirewallPolicyResponse
	require.NoError(t, json.Unmarshal([]byte(firewallPolicyICMPAndPortListJSON), &raw))

	p := raw.ToPolicy()
	assert.Equal(t, "ECHO_REQUEST", p.ICMPTypename)
	assert.Equal(t, "ANY", p.ICMPV6Typename)
}

func TestFirewallPolicyEndpointResponsePorts(t *testing.T) {
	cases := []struct {
		name      string
		port      string
		wantPort  *int64
		wantPorts []string
	}{
		{name: "absent", port: ``},
		{name: "null", port: `null`},
		{name: "empty string", port: `""`},
		{name: "number", port: `443`, wantPort: int64Ptr(443)},
		{name: "numeric string", port: `"443"`, wantPort: int64Ptr(443)},
		{name: "comma-separated list", port: `"80,443,32400"`, wantPorts: []string{"80", "443", "32400"}},
		{name: "list with spaces", port: `"80, 443"`, wantPorts: []string{"80", "443"}},
		{name: "range", port: `"8000-8100"`, wantPorts: []string{"8000-8100"}},
		{name: "list with a range", port: `"53,8000-8100"`, wantPorts: []string{"53", "8000-8100"}},
		// Values the provider does not recognize are kept, not dropped, so an
		// update writes them back instead of sending SPECIFIC with no port.
		{name: "unrecognized value", port: `"http"`, wantPorts: []string{"http"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ep := FirewallPolicyEndpointResponse{ZoneID: "z", PortMatchingType: "SPECIFIC"}
			if tc.port != "" {
				ep.Port = json.RawMessage(tc.port)
			}
			src := ep.ToSource()
			dst := ep.ToDestination()
			assert.Equal(t, tc.wantPort, src.Port)
			assert.Equal(t, tc.wantPorts, src.Ports)
			assert.Equal(t, tc.wantPort, dst.Port)
			assert.Equal(t, tc.wantPorts, dst.Ports)
		})
	}
}

func TestBuildFirewallPolicyCreateRequestPorts(t *testing.T) {
	marshalEndpoint := func(t *testing.T, req firewallPolicyCreateRequest) map[string]any {
		t.Helper()
		b, err := json.Marshal(req)
		require.NoError(t, err)
		var body map[string]any
		require.NoError(t, json.Unmarshal(b, &body))
		return body["destination"].(map[string]any)
	}

	t.Run("port list is sent as one string and derives SPECIFIC", func(t *testing.T) {
		req := BuildFirewallPolicyCreateRequest(&FirewallPolicy{
			Name:        "p",
			Action:      "ALLOW",
			Destination: &FirewallPolicyDestination{ZoneID: "z", PortMatchingType: "ANY", Ports: []string{"80", "443", "8000-8100"}},
		}, nil)
		dst := marshalEndpoint(t, req)
		assert.Equal(t, "80,443,8000-8100", dst["port"])
		assert.Equal(t, "SPECIFIC", dst["port_matching_type"])
	})

	t.Run("source port list", func(t *testing.T) {
		req := BuildFirewallPolicyCreateRequest(&FirewallPolicy{
			Name:   "p",
			Action: "ALLOW",
			Source: &FirewallPolicySource{ZoneID: "z", Ports: []string{"8000-8100"}},
		}, nil)
		b, err := json.Marshal(req)
		require.NoError(t, err)
		var body map[string]any
		require.NoError(t, json.Unmarshal(b, &body))
		src := body["source"].(map[string]any)
		assert.Equal(t, "8000-8100", src["port"])
		assert.Equal(t, "SPECIFIC", src["port_matching_type"])
	})

	t.Run("numeric port is still sent as a number", func(t *testing.T) {
		req := BuildFirewallPolicyCreateRequest(&FirewallPolicy{
			Name:        "p",
			Action:      "ALLOW",
			Destination: &FirewallPolicyDestination{ZoneID: "z", Port: int64Ptr(443)},
		}, nil)
		dst := marshalEndpoint(t, req)
		assert.Equal(t, float64(443), dst["port"])
		assert.Equal(t, "SPECIFIC", dst["port_matching_type"])
	})

	t.Run("no port omits the key", func(t *testing.T) {
		req := BuildFirewallPolicyCreateRequest(&FirewallPolicy{
			Name:        "p",
			Action:      "ALLOW",
			Destination: &FirewallPolicyDestination{ZoneID: "z", PortMatchingType: "ANY"},
		}, nil)
		dst := marshalEndpoint(t, req)
		assert.NotContains(t, dst, "port")
		assert.Equal(t, "ANY", dst["port_matching_type"])
	})

	t.Run("port group wins over a port list", func(t *testing.T) {
		req := BuildFirewallPolicyCreateRequest(&FirewallPolicy{
			Name:        "p",
			Action:      "ALLOW",
			Destination: &FirewallPolicyDestination{ZoneID: "z", PortGroupID: "pg", Ports: []string{"80", "443"}},
		}, nil)
		dst := marshalEndpoint(t, req)
		assert.Equal(t, "OBJECT", dst["port_matching_type"])
		assert.NotContains(t, dst, "port")
	})
}

// A policy read from the controller and written back unchanged, as on an
// update of an unrelated attribute, keeps its ICMP types and port lists.
func TestUpdateFirewallPolicyPreservesICMPTypeAndPortList(t *testing.T) {
	var put map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/proxy/network/v2/api/site/default/firewall-policies" &&
			req.URL.Path != "/proxy/network/v2/api/site/default/firewall-policies/pol-1" {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte("[" + firewallPolicyICMPAndPortListJSON + "]"))
		case http.MethodPut:
			if err := json.NewDecoder(req.Body).Decode(&put); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(firewallPolicyICMPAndPortListJSON))
		default:
			http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	client := &APIClient{BaseURL: server.URL, APIPath: "/proxy/network", HTTP: newRetryableHTTPClient(false), cache: newResponseCache()}

	got, err := client.GetFirewallPolicy(t.Context(), "default", "pol-1")
	require.NoError(t, err)
	policy := *got.FirewallPolicy
	policy.Description = "changed"

	_, err = client.UpdateFirewallPolicy(t.Context(), "default", &policy, got.RawSchedule)
	require.NoError(t, err)
	require.NotNil(t, put)

	assert.Equal(t, "changed", put["description"])
	assert.Equal(t, "ECHO_REQUEST", put["icmp_typename"])
	assert.Equal(t, "ANY", put["icmp_v6_typename"])
	dst := put["destination"].(map[string]any)
	assert.Equal(t, "SPECIFIC", dst["port_matching_type"])
	assert.Equal(t, "80,443,32400", dst["port"])
	src := put["source"].(map[string]any)
	assert.Equal(t, "SPECIFIC", src["port_matching_type"])
	assert.Equal(t, "8000-8100", src["port"])
}

func int64Ptr(v int64) *int64 { return &v }
