package generate

import (
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/stretchr/testify/require"
)

func TestFirewallPolicyOrderBlocks_StableZonePairs(t *testing.T) {
	policy := func(src, dst string) *unifi.FirewallPolicy {
		return &unifi.FirewallPolicy{
			ID: src + dst, Name: "Allow",
			Source:      &unifi.FirewallPolicySource{ZoneID: src},
			Destination: &unifi.FirewallPolicyDestination{ZoneID: dst},
		}
	}
	blocks := FirewallPolicyOrderBlocks([]*unifi.FirewallPolicy{
		policy("b", "c"), policy("a", "c"), policy("b", "a"), policy("a", "b"),
	})
	require.Len(t, blocks, 4)
	for i, id := range []string{"a:b", "a:c", "b:a", "b:c"} {
		require.Equal(t, id, blocks[i].ImportID)
	}
	require.Equal(t, "allow_and_others", blocks[0].ResourceName)
	require.Equal(t, "allow_and_others_2", blocks[1].ResourceName)
}
