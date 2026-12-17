package generate

import (
	"fmt"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
)

// ClientDeviceBlocks generates import + resource blocks for client devices.
// The overrides map contains MAC→device_type_id mappings from the v2 fingerprint API.
func ClientDeviceBlocks(clients []unifi.Client, overrides map[string]int64) []ResourceBlock {
	blocks := make([]ResourceBlock, 0, len(clients))
	for _, c := range clients {
		name := c.Name
		if name == "" {
			name = c.MAC
		}
		block := ResourceBlock{
			ResourceType: "terrifi_client_device",
			ResourceName: ToTerraformName(name),
			ImportID:     c.ID,
		}

		block.Attributes = append(block.Attributes, Attr{Key: "mac", Value: HCLString(c.MAC)})

		if c.Name != "" {
			block.Attributes = append(block.Attributes, Attr{Key: "name", Value: HCLString(c.Name)})
		}
		if c.Note != "" {
			block.Attributes = append(block.Attributes, Attr{Key: "note", Value: HCLString(c.Note)})
		}
		if c.UseFixedIP && c.FixedIP != "" {
			block.Attributes = append(block.Attributes, Attr{Key: "fixed_ip", Value: HCLString(c.FixedIP)})
			// Only emit network_id when network_override_id is not providing the network context.
			hasNetworkOverride := c.VirtualNetworkOverrideEnabled != nil && *c.VirtualNetworkOverrideEnabled && c.VirtualNetworkOverrideID != ""
			if !hasNetworkOverride {
				// A reservation the controller stores without network_id resolves
				// its network from the client's connection history. Emitting that
				// value keeps a generated configuration zero-diff, but it is an
				// inference rather than a controller-reported reservation network,
				// so say so where an operator reads it.
				comment := "TODO: find and reference corresponding terrifi_network resource"
				if c.NetworkID == "" && c.ReservationNetworkID() != "" {
					comment += ", inferred from the client's last connection, confirm it matches the subnet of fixed_ip"
				}
				block.Attributes = append(block.Attributes, Attr{
					Key:     "network_id",
					Value:   HCLString(c.ReservationNetworkID()),
					Comment: comment,
				})
			}
		}
		if c.LocalDNSRecordEnabled && c.LocalDNSRecord != "" {
			block.Attributes = append(block.Attributes, Attr{Key: "local_dns_record", Value: HCLString(c.LocalDNSRecord)})
		}
		if c.VirtualNetworkOverrideEnabled != nil && *c.VirtualNetworkOverrideEnabled && c.VirtualNetworkOverrideID != "" {
			block.Attributes = append(block.Attributes, Attr{
				Key:     "network_override_id",
				Value:   HCLString(c.VirtualNetworkOverrideID),
				Comment: "TODO: find and reference corresponding terrifi_network resource",
			})
		}
		if len(c.NetworkMembersGroupIDs) > 0 {
			block.Attributes = append(block.Attributes, Attr{
				Key:     "client_group_ids",
				Value:   HCLStringList(c.NetworkMembersGroupIDs),
				Comment: "TODO: find and reference corresponding terrifi_client_group resources",
			})
		}
		if devTypeID, ok := overrides[c.MAC]; ok && devTypeID != 0 {
			block.Attributes = append(block.Attributes, Attr{
				Key:     "device_type_id",
				Value:   fmt.Sprintf("%d", devTypeID),
				Comment: "use 'terrifi list-device-types' to browse available IDs",
			})
		}
		if c.FixedApEnabled && c.FixedApMAC != "" {
			block.Attributes = append(block.Attributes, Attr{Key: "fixed_ap_mac", Value: HCLString(c.FixedApMAC)})
		}
		if c.Blocked != nil && *c.Blocked {
			block.Attributes = append(block.Attributes, Attr{Key: "blocked", Value: HCLBool(true)})
		}

		blocks = append(blocks, block)
	}
	DeduplicateNames(blocks)
	return blocks
}
