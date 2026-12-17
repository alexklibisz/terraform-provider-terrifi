package generate

import (
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFirewallPolicyBlocks_icmpTypenamesAndPorts(t *testing.T) {
	port := int64(22)
	policies := []*unifi.FirewallPolicy{
		{
			ID:             "pol1",
			Name:           "Allow Ping",
			Enabled:        true,
			Action:         "ALLOW",
			Protocol:       "icmp",
			ICMPTypename:   "ECHO_REQUEST",
			ICMPV6Typename: "ANY",
			Source: &unifi.FirewallPolicySource{
				ZoneID:           "zone1",
				MatchingTarget:   "ANY",
				PortMatchingType: "SPECIFIC",
				Ports:            []string{"8000-8100"},
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:           "zone2",
				MatchingTarget:   "ANY",
				PortMatchingType: "SPECIFIC",
				Ports:            []string{"80", "443", "32400"},
			},
		},
		{
			ID:             "pol2",
			Name:           "Allow SSH",
			Enabled:        true,
			Action:         "ALLOW",
			Protocol:       "tcp",
			ICMPTypename:   "ANY",
			ICMPV6Typename: "ECHO_REPLY",
			Source:         &unifi.FirewallPolicySource{ZoneID: "zone1", MatchingTarget: "ANY"},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:           "zone2",
				MatchingTarget:   "ANY",
				PortMatchingType: "SPECIFIC",
				Port:             &port,
			},
		},
	}

	blocks := FirewallPolicyBlocks(policies)
	require.Len(t, blocks, 2)

	attrs := attrMapFromBlock(blocks[0])
	assert.Equal(t, `"ECHO_REQUEST"`, attrs["icmp_typename"])
	assert.NotContains(t, attrs, "icmp_v6_typename", "ANY is the controller default")
	require.Len(t, blocks[0].Blocks, 2)
	src := nestedAttrMap(blocks[0].Blocks[0])
	assert.Equal(t, `["8000-8100"]`, src["ports"])
	assert.Equal(t, `"SPECIFIC"`, src["port_matching_type"])
	assert.NotContains(t, src, "port")
	dst := nestedAttrMap(blocks[0].Blocks[1])
	assert.Equal(t, `["80", "443", "32400"]`, dst["ports"])
	assert.NotContains(t, dst, "port")

	attrs = attrMapFromBlock(blocks[1])
	assert.NotContains(t, attrs, "icmp_typename")
	assert.Equal(t, `"ECHO_REPLY"`, attrs["icmp_v6_typename"])
	dst = nestedAttrMap(blocks[1].Blocks[1])
	assert.Equal(t, "22", dst["port"])
	assert.NotContains(t, dst, "ports")
}
