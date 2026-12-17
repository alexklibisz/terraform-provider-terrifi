package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Unit tests
// ---------------------------------------------------------------------------

func TestFirewallPolicyModelToAPI(t *testing.T) {
	r := &firewallPolicyResource{}
	ctx := context.Background()

	t.Run("minimal block rule", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Block IoT"),
			Action:              types.StringValue("BLOCK"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "Block IoT", policy.Name)
		assert.Equal(t, "BLOCK", policy.Action)
		assert.True(t, policy.Enabled)
		assert.Equal(t, "BOTH", policy.IPVersion)
		assert.Equal(t, "all", policy.Protocol)
		assert.Equal(t, "ALL", policy.ConnectionStateType)
		assert.False(t, policy.Logging)
		assert.False(t, policy.MatchIPSec)
		assert.Nil(t, policy.Index)
		assert.Nil(t, policy.Schedule)
		assert.NotNil(t, policy.Source)
		assert.Equal(t, "zone-src", policy.Source.ZoneID)
		assert.NotNil(t, policy.Destination)
		assert.Equal(t, "zone-dst", policy.Destination.ZoneID)
	})

	t.Run("with source IPs and port", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id": types.StringValue("zone-src"),
			"ips": types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("10.0.0.1"),
				types.StringValue("10.0.0.2"),
			}),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("SPECIFIC"),
			"port":                 types.Int64Value(443),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Allow HTTPS"),
			Action:              types.StringValue("ALLOW"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("IPV4"),
			Protocol:            types.StringValue("tcp"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringValue("Allow HTTPS from specific IPs"),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolValue(true),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "Allow HTTPS", policy.Name)
		assert.Equal(t, "ALLOW", policy.Action)
		assert.Equal(t, "IPV4", policy.IPVersion)
		assert.Equal(t, "tcp", policy.Protocol)
		assert.Equal(t, "Allow HTTPS from specific IPs", policy.Description)
		assert.True(t, policy.Logging)
		assert.Equal(t, "IP", policy.Source.MatchingTarget)
		assert.ElementsMatch(t, []string{"10.0.0.1", "10.0.0.2"}, policy.Source.IPs)
		assert.Equal(t, "SPECIFIC", policy.Source.PortMatchingType)
		assert.Equal(t, int64(443), *policy.Source.Port)
	})

	t.Run("with schedule", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		schedObj := types.ObjectValueMust(scheduleAttrTypes, map[string]attr.Value{
			"mode":             types.StringValue("EVERY_WEEK"),
			"date":             types.StringNull(),
			"time_all_day":     types.BoolNull(),
			"time_range_start": types.StringValue("08:00"),
			"time_range_end":   types.StringValue("17:00"),
			"repeat_on_days": types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("mon"),
				types.StringValue("tue"),
				types.StringValue("wed"),
			}),
			"date_start": types.StringNull(),
			"date_end":   types.StringNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Weekday Block"),
			Action:              types.StringValue("BLOCK"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            schedObj,
		}

		policy := r.modelToAPI(ctx, model)

		assert.NotNil(t, policy.Schedule)
		assert.Equal(t, "EVERY_WEEK", policy.Schedule.Mode)
		assert.Equal(t, "08:00", policy.Schedule.TimeRangeStart)
		assert.Equal(t, "17:00", policy.Schedule.TimeRangeEnd)
		assert.ElementsMatch(t, []string{"mon", "tue", "wed"}, policy.Schedule.RepeatOnDays)
	})

	t.Run("with CUSTOM schedule mode", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		schedObj := types.ObjectValueMust(scheduleAttrTypes, map[string]attr.Value{
			"mode":             types.StringValue("CUSTOM"),
			"date":             types.StringNull(),
			"time_all_day":     types.BoolNull(),
			"time_range_start": types.StringValue("09:00"),
			"time_range_end":   types.StringValue("12:00"),
			"repeat_on_days": types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("mon"),
				types.StringValue("tue"),
				types.StringValue("wed"),
				types.StringValue("thu"),
				types.StringValue("fri"),
				types.StringValue("sat"),
				types.StringValue("sun"),
			}),
			"date_start": types.StringValue("2030-01-01"),
			"date_end":   types.StringValue("2030-12-31"),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Custom Schedule Block"),
			Action:              types.StringValue("BLOCK"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            schedObj,
		}

		policy := r.modelToAPI(ctx, model)

		assert.NotNil(t, policy.Schedule)
		assert.Equal(t, "CUSTOM", policy.Schedule.Mode)
		assert.Equal(t, "09:00", policy.Schedule.TimeRangeStart)
		assert.Equal(t, "12:00", policy.Schedule.TimeRangeEnd)
		assert.ElementsMatch(t, []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}, policy.Schedule.RepeatOnDays)
	})

	t.Run("disabled rule", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Disabled Rule"),
			Action:              types.StringValue("REJECT"),
			Enabled:             types.BoolValue(false),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "REJECT", policy.Action)
		assert.False(t, policy.Enabled)
	})

	t.Run("with connection states", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Stateful Rule"),
			Action:              types.StringValue("ALLOW"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("tcp"),
			ConnectionStateType: types.StringValue("RESPOND_ONLY"),
			ConnectionStates: types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("NEW"),
				types.StringValue("ESTABLISHED"),
			}),
			Description:        types.StringNull(),
			MatchIPSec:         types.BoolNull(),
			Logging:            types.BoolNull(),
			CreateAllowRespond: types.BoolNull(),
			Index:              types.Int64Null(),
			Source:             srcObj,
			Destination:        dstObj,
			Schedule:           types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "RESPOND_ONLY", policy.ConnectionStateType)
		assert.ElementsMatch(t, []string{"NEW", "ESTABLISHED"}, policy.ConnectionStates)
	})

	t.Run("CUSTOM connection state type with explicit states", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Block Invalid Traffic"),
			Action:              types.StringValue("BLOCK"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("CUSTOM"),
			ConnectionStates: types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("INVALID"),
			}),
			Description:        types.StringNull(),
			MatchIPSec:         types.BoolNull(),
			Logging:            types.BoolNull(),
			CreateAllowRespond: types.BoolNull(),
			Index:              types.Int64Null(),
			Source:             srcObj,
			Destination:        dstObj,
			Schedule:           types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "CUSTOM", policy.ConnectionStateType)
		assert.ElementsMatch(t, []string{"INVALID"}, policy.ConnectionStates)
	})

	t.Run("icmpv6 protocol", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Allow Neighbor Solicitations"),
			Action:              types.StringValue("ALLOW"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("IPV6"),
			Protocol:            types.StringValue("icmpv6"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "icmpv6", policy.Protocol)
		assert.Equal(t, "IPV6", policy.IPVersion)
	})

	t.Run("with MAC addresses", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id": types.StringValue("zone-src"),
			"ips":     types.SetNull(types.StringType),
			"mac_addresses": types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("aa:bb:cc:dd:ee:ff"),
			}),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("MAC Rule"),
			Action:              types.StringValue("BLOCK"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "MAC", policy.Source.MatchingTarget)
		assert.ElementsMatch(t, []string{"aa:bb:cc:dd:ee:ff"}, policy.Source.IPs)
		assert.Equal(t, "ANY", policy.Destination.MatchingTarget)
		assert.Nil(t, policy.Destination.IPs)
	})

	t.Run("with device IDs", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":       types.StringValue("zone-src"),
			"ips":           types.SetNull(types.StringType),
			"mac_addresses": types.SetNull(types.StringType),
			"network_ids":   types.SetNull(types.StringType),
			"device_ids": types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("02:aa:bb:cc:dd:01"),
				types.StringValue("02:aa:bb:cc:dd:02"),
			}),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Device Rule"),
			Action:              types.StringValue("BLOCK"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "CLIENT", policy.Source.MatchingTarget)
		assert.ElementsMatch(t, []string{"02:aa:bb:cc:dd:01", "02:aa:bb:cc:dd:02"}, policy.Source.IPs)
		assert.Equal(t, "ANY", policy.Destination.MatchingTarget)
		assert.Nil(t, policy.Destination.IPs)
	})

	t.Run("with network IDs", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":       types.StringValue("zone-src"),
			"ips":           types.SetNull(types.StringType),
			"mac_addresses": types.SetNull(types.StringType),
			"network_ids": types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("net-001"),
				types.StringValue("net-002"),
			}),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Network Rule"),
			Action:              types.StringValue("ALLOW"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "NETWORK", policy.Source.MatchingTarget)
		assert.ElementsMatch(t, []string{"net-001", "net-002"}, policy.Source.IPs)
	})

	t.Run("with match opposite ports and IPs", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("SPECIFIC"),
			"port":                 types.Int64Value(443),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolValue(true),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolValue(true),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Match Opposite"),
			Action:              types.StringValue("ALLOW"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("tcp"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.True(t, policy.Source.MatchOppositePorts)
		assert.False(t, policy.Source.MatchOppositeIPs)
		assert.False(t, policy.Destination.MatchOppositePorts)
		assert.True(t, policy.Destination.MatchOppositeIPs)
	})

	t.Run("with port group ID and match opposite ports", func(t *testing.T) {
		srcObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-src"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringNull(),
			"match_opposite_ports": types.BoolNull(),
			"match_opposite_ips":   types.BoolNull(),
		})
		dstObj := types.ObjectValueMust(endpointAttrTypes, map[string]attr.Value{
			"zone_id":              types.StringValue("zone-dst"),
			"ips":                  types.SetNull(types.StringType),
			"mac_addresses":        types.SetNull(types.StringType),
			"network_ids":          types.SetNull(types.StringType),
			"device_ids":           types.SetNull(types.StringType),
			"port_matching_type":   types.StringValue("ANY"),
			"port":                 types.Int64Null(),
			"ports":                types.SetNull(types.StringType),
			"port_group_id":        types.StringValue("pg-001"),
			"match_opposite_ports": types.BoolValue(true),
			"match_opposite_ips":   types.BoolNull(),
		})

		model := &firewallPolicyResourceModel{
			Name:                types.StringValue("Port Group Rule"),
			Action:              types.StringValue("BLOCK"),
			Enabled:             types.BoolValue(true),
			IPVersion:           types.StringValue("BOTH"),
			Protocol:            types.StringValue("all"),
			ConnectionStateType: types.StringValue("ALL"),
			ConnectionStates:    types.SetNull(types.StringType),
			Description:         types.StringNull(),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              srcObj,
			Destination:         dstObj,
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		policy := r.modelToAPI(ctx, model)

		assert.Equal(t, "pg-001", policy.Destination.PortGroupID)
		assert.True(t, policy.Destination.MatchOppositePorts)
	})
}

func TestFirewallPolicyAPIToModel(t *testing.T) {
	r := &firewallPolicyResource{}

	t.Run("minimal policy", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:      "pol-001",
			Name:    "Block IoT",
			Action:  "BLOCK",
			Enabled: true,
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "ANY",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.Equal(t, "pol-001", model.ID.ValueString())
		assert.Equal(t, "default", model.Site.ValueString())
		assert.Equal(t, "Block IoT", model.Name.ValueString())
		assert.Equal(t, "BLOCK", model.Action.ValueString())
		assert.True(t, model.Enabled.ValueBool())
		assert.True(t, model.Description.IsNull())
		assert.True(t, model.Schedule.IsNull())
	})

	t.Run("full policy", func(t *testing.T) {
		idx := int64(5)
		port := int64(443)
		policy := &unifi.FirewallPolicy{
			ID:                  "pol-002",
			Name:                "Allow HTTPS",
			Description:         "HTTPS traffic",
			Action:              "ALLOW",
			Enabled:             true,
			IPVersion:           "IPV4",
			Protocol:            "tcp",
			ConnectionStateType: "RESPOND_ONLY",
			ConnectionStates:    []string{"NEW", "ESTABLISHED"},
			Logging:             true,
			Index:               &idx,
			Source: &unifi.FirewallPolicySource{
				ZoneID:           "zone-src",
				MatchingTarget:   "IP",
				IPs:              []string{"10.0.0.1"},
				PortMatchingType: "SPECIFIC",
				Port:             &port,
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "mysite")

		assert.Equal(t, "pol-002", model.ID.ValueString())
		assert.Equal(t, "mysite", model.Site.ValueString())
		assert.Equal(t, "Allow HTTPS", model.Name.ValueString())
		assert.Equal(t, "HTTPS traffic", model.Description.ValueString())
		assert.Equal(t, "ALLOW", model.Action.ValueString())
		assert.Equal(t, "IPV4", model.IPVersion.ValueString())
		assert.Equal(t, "tcp", model.Protocol.ValueString())
		assert.Equal(t, "RESPOND_ONLY", model.ConnectionStateType.ValueString())
		assert.True(t, model.Logging.ValueBool())
		assert.Equal(t, int64(5), model.Index.ValueInt64())
		assert.False(t, model.Source.IsNull())
		assert.False(t, model.Destination.IsNull())

		// Verify the source IPs are in the "ips" typed field.
		var srcModel firewallPolicyEndpointModel
		model.Source.As(context.Background(), &srcModel, basetypes.ObjectAsOptions{})
		assert.False(t, srcModel.IPs.IsNull())
		assert.True(t, srcModel.MACAddresses.IsNull())
		assert.True(t, srcModel.NetworkIDs.IsNull())
		assert.True(t, srcModel.DeviceIDs.IsNull())
	})

	t.Run("false booleans are false", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:      "pol-003",
			Name:    "Test",
			Action:  "BLOCK",
			Enabled: false,
			Source: &unifi.FirewallPolicySource{
				ZoneID: "zone-src",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID: "zone-dst",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.False(t, model.Enabled.ValueBool())
		assert.Equal(t, types.BoolValue(false), model.Logging)
		assert.Equal(t, types.BoolValue(false), model.MatchIPSec)
		assert.Equal(t, types.BoolValue(false), model.CreateAllowRespond)
	})

	t.Run("nil index", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-004",
			Name:   "No Index",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID: "zone-src",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID: "zone-dst",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.True(t, model.Index.IsNull())
	})

	t.Run("empty description is null", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:          "pol-005",
			Name:        "No Desc",
			Description: "",
			Action:      "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID: "zone-src",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID: "zone-dst",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.True(t, model.Description.IsNull())
	})

	t.Run("defaults for empty enum fields", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-006",
			Name:   "Defaults",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID: "zone-src",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID: "zone-dst",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.Equal(t, "BOTH", model.IPVersion.ValueString())
		assert.Equal(t, "all", model.Protocol.ValueString())
		assert.Equal(t, "ALL", model.ConnectionStateType.ValueString())
	})

	t.Run("ALL connection state type discards stale states from API", func(t *testing.T) {
		// API may return connection_states even when type is ALL (stale from prior CUSTOM config).
		// Provider must discard them to avoid spurious diffs.
		policy := &unifi.FirewallPolicy{
			ID:                  "pol-019",
			Name:                "Block All States",
			Action:              "BLOCK",
			Enabled:             true,
			ConnectionStateType: "ALL",
			ConnectionStates:    []string{"INVALID"}, // stale, should be discarded
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "ANY",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.Equal(t, "ALL", model.ConnectionStateType.ValueString())
		assert.True(t, model.ConnectionStates.IsNull())
	})

	t.Run("CUSTOM connection state type round-trip", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:                  "pol-020",
			Name:                "Block Invalid Traffic",
			Action:              "BLOCK",
			Enabled:             true,
			ConnectionStateType: "CUSTOM",
			ConnectionStates:    []string{"INVALID"},
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "ANY",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.Equal(t, "CUSTOM", model.ConnectionStateType.ValueString())
		assert.False(t, model.ConnectionStates.IsNull())
		var states []string
		model.ConnectionStates.ElementsAs(context.Background(), &states, false)
		assert.ElementsMatch(t, []string{"INVALID"}, states)
	})

	t.Run("icmpv6 protocol round-trip", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:        "pol-021",
			Name:      "Allow Neighbor Solicitations",
			Action:    "ALLOW",
			Enabled:   true,
			IPVersion: "IPV6",
			Protocol:  "icmpv6",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "ANY",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.Equal(t, "icmpv6", model.Protocol.ValueString())
		assert.Equal(t, "IPV6", model.IPVersion.ValueString())
	})

	t.Run("icmp protocol round-trip", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:       "pol-022",
			Name:     "ICMP Rule",
			Action:   "ALLOW",
			Enabled:  true,
			Protocol: "icmp",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "ANY",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		assert.Equal(t, "icmp", model.Protocol.ValueString())
	})

	t.Run("with schedule", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-007",
			Name:   "Scheduled",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID: "zone-src",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID: "zone-dst",
			},
			Schedule: &unifi.FirewallPolicySchedule{
				Mode:           "EVERY_WEEK",
				TimeRangeStart: "08:00",
				TimeRangeEnd:   "17:00",
				RepeatOnDays:   []string{"mon", "fri"},
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{
			FirewallPolicy: policy,
			RawSchedule: &unifi.FirewallPolicyScheduleRequest{
				Mode:           "EVERY_WEEK",
				TimeRangeStart: "08:00",
				TimeRangeEnd:   "17:00",
				RepeatOnDays:   []string{"mon", "fri"},
			},
		}, &model, "default")

		assert.False(t, model.Schedule.IsNull())
	})

	t.Run("ONE_TIME_ONLY schedule mode round-trip", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-oto",
			Name:   "One Time Only",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID: "zone-src",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID: "zone-dst",
			},
			Schedule: &unifi.FirewallPolicySchedule{
				Mode:           "ONE_TIME_ONLY",
				Date:           "2030-01-01",
				TimeRangeStart: "09:00",
				TimeRangeEnd:   "12:00",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{
			FirewallPolicy: policy,
			RawSchedule: &unifi.FirewallPolicyScheduleRequest{
				Mode:           "ONE_TIME_ONLY",
				Date:           "2030-01-01",
				TimeRangeStart: "09:00",
				TimeRangeEnd:   "12:00",
			},
		}, &model, "default")

		assert.False(t, model.Schedule.IsNull())
		var sched firewallPolicyScheduleModel
		model.Schedule.As(context.Background(), &sched, basetypes.ObjectAsOptions{})
		assert.Equal(t, "ONE_TIME_ONLY", sched.Mode.ValueString())
		assert.Equal(t, "2030-01-01", sched.Date.ValueString())
		assert.Equal(t, "09:00", sched.TimeRangeStart.ValueString())
		assert.Equal(t, "12:00", sched.TimeRangeEnd.ValueString())
	})

	t.Run("CUSTOM schedule mode round-trip", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-custom",
			Name:   "Custom Schedule",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID: "zone-src",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID: "zone-dst",
			},
			Schedule: &unifi.FirewallPolicySchedule{
				Mode:           "CUSTOM",
				TimeRangeStart: "09:00",
				TimeRangeEnd:   "12:00",
				RepeatOnDays:   []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"},
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{
			FirewallPolicy: policy,
			RawSchedule: &unifi.FirewallPolicyScheduleRequest{
				Mode:           "CUSTOM",
				TimeRangeStart: "09:00",
				TimeRangeEnd:   "12:00",
				RepeatOnDays:   []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"},
				DateStart:      "2030-01-01",
				DateEnd:        "2030-12-31",
			},
		}, &model, "default")

		assert.False(t, model.Schedule.IsNull())
		var sched firewallPolicyScheduleModel
		model.Schedule.As(context.Background(), &sched, basetypes.ObjectAsOptions{})
		assert.Equal(t, "CUSTOM", sched.Mode.ValueString())
		assert.Equal(t, "09:00", sched.TimeRangeStart.ValueString())
		assert.Equal(t, "12:00", sched.TimeRangeEnd.ValueString())
		assert.Equal(t, 7, len(sched.RepeatOnDays.Elements()))
		assert.Equal(t, "2030-01-01", sched.DateStart.ValueString())
		assert.Equal(t, "2030-12-31", sched.DateEnd.ValueString())
	})

	t.Run("MAC matching target populates mac_addresses", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-008",
			Name:   "MAC Rule",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "MAC",
				IPs:            []string{"aa:bb:cc:dd:ee:ff"},
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		var srcModel firewallPolicyEndpointModel
		model.Source.As(context.Background(), &srcModel, basetypes.ObjectAsOptions{})
		assert.True(t, srcModel.IPs.IsNull())
		assert.False(t, srcModel.MACAddresses.IsNull())
		assert.True(t, srcModel.NetworkIDs.IsNull())
		assert.True(t, srcModel.DeviceIDs.IsNull())

		var macs []string
		srcModel.MACAddresses.ElementsAs(context.Background(), &macs, false)
		assert.ElementsMatch(t, []string{"aa:bb:cc:dd:ee:ff"}, macs)
	})

	t.Run("IID matching target also populates mac_addresses", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-008b",
			Name:   "IID MAC Rule",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "IID",
				IPs:            []string{"aa:bb:cc:dd:ee:ff"},
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		var srcModel firewallPolicyEndpointModel
		model.Source.As(context.Background(), &srcModel, basetypes.ObjectAsOptions{})
		assert.True(t, srcModel.IPs.IsNull())
		assert.False(t, srcModel.MACAddresses.IsNull())

		var macs []string
		srcModel.MACAddresses.ElementsAs(context.Background(), &macs, false)
		assert.ElementsMatch(t, []string{"aa:bb:cc:dd:ee:ff"}, macs)
	})

	t.Run("NETWORK matching target populates network_ids", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-009",
			Name:   "Network Rule",
			Action: "ALLOW",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "NETWORK",
				IPs:            []string{"net-001"},
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		var srcModel firewallPolicyEndpointModel
		model.Source.As(context.Background(), &srcModel, basetypes.ObjectAsOptions{})
		assert.True(t, srcModel.IPs.IsNull())
		assert.True(t, srcModel.MACAddresses.IsNull())
		assert.False(t, srcModel.NetworkIDs.IsNull())
		assert.True(t, srcModel.DeviceIDs.IsNull())

		var networks []string
		srcModel.NetworkIDs.ElementsAs(context.Background(), &networks, false)
		assert.ElementsMatch(t, []string{"net-001"}, networks)
	})

	t.Run("CLIENT matching target populates device_ids", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-010",
			Name:   "Device Rule",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "CLIENT",
				IPs:            []string{"02:aa:bb:cc:dd:01"},
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		var srcModel firewallPolicyEndpointModel
		model.Source.As(context.Background(), &srcModel, basetypes.ObjectAsOptions{})
		assert.True(t, srcModel.IPs.IsNull())
		assert.True(t, srcModel.MACAddresses.IsNull())
		assert.True(t, srcModel.NetworkIDs.IsNull())
		assert.False(t, srcModel.DeviceIDs.IsNull())

		var devices []string
		srcModel.DeviceIDs.ElementsAs(context.Background(), &devices, false)
		assert.ElementsMatch(t, []string{"02:aa:bb:cc:dd:01"}, devices)
	})

	t.Run("match_opposite_ports and match_opposite_ips populated", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-011",
			Name:   "Opposite Rule",
			Action: "ALLOW",
			Source: &unifi.FirewallPolicySource{
				ZoneID:             "zone-src",
				MatchingTarget:     "ANY",
				MatchOppositePorts: true,
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:           "zone-dst",
				MatchingTarget:   "ANY",
				MatchOppositeIPs: true,
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		var srcModel firewallPolicyEndpointModel
		model.Source.As(context.Background(), &srcModel, basetypes.ObjectAsOptions{})
		assert.True(t, srcModel.MatchOppositePorts.ValueBool())
		assert.True(t, srcModel.MatchOppositeIPs.IsNull())

		var dstModel firewallPolicyEndpointModel
		model.Destination.As(context.Background(), &dstModel, basetypes.ObjectAsOptions{})
		assert.True(t, dstModel.MatchOppositePorts.IsNull())
		assert.True(t, dstModel.MatchOppositeIPs.ValueBool())
	})

	t.Run("match_opposite booleans null when false", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-012",
			Name:   "No Opposite",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "ANY",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:         "zone-dst",
				MatchingTarget: "ANY",
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		var srcModel firewallPolicyEndpointModel
		model.Source.As(context.Background(), &srcModel, basetypes.ObjectAsOptions{})
		assert.True(t, srcModel.MatchOppositePorts.IsNull())
		assert.True(t, srcModel.MatchOppositeIPs.IsNull())

		var dstModel firewallPolicyEndpointModel
		model.Destination.As(context.Background(), &dstModel, basetypes.ObjectAsOptions{})
		assert.True(t, dstModel.MatchOppositePorts.IsNull())
		assert.True(t, dstModel.MatchOppositeIPs.IsNull())
	})

	t.Run("port_group_id and OBJECT port_matching_type round-trip", func(t *testing.T) {
		policy := &unifi.FirewallPolicy{
			ID:     "pol-013",
			Name:   "Port Group Rule",
			Action: "BLOCK",
			Source: &unifi.FirewallPolicySource{
				ZoneID:         "zone-src",
				MatchingTarget: "ANY",
			},
			Destination: &unifi.FirewallPolicyDestination{
				ZoneID:             "zone-dst",
				MatchingTarget:     "ANY",
				PortMatchingType:   "OBJECT",
				PortGroupID:        "pg-001",
				MatchOppositePorts: true,
			},
		}

		var model firewallPolicyResourceModel
		r.apiToModel(&unifi.FirewallPolicyFull{FirewallPolicy: policy}, &model, "default")

		var dstModel firewallPolicyEndpointModel
		model.Destination.As(context.Background(), &dstModel, basetypes.ObjectAsOptions{})
		assert.Equal(t, "OBJECT", dstModel.PortMatchingType.ValueString())
		assert.Equal(t, "pg-001", dstModel.PortGroupID.ValueString())
		assert.True(t, dstModel.MatchOppositePorts.ValueBool())
		assert.True(t, dstModel.Port.IsNull())
	})
}

func TestFirewallPolicyApplyPlanToState(t *testing.T) {
	r := &firewallPolicyResource{}

	t.Run("updates all non-null fields", func(t *testing.T) {
		state := &firewallPolicyResourceModel{
			Name:   types.StringValue("Old Name"),
			Action: types.StringValue("BLOCK"),
		}

		plan := &firewallPolicyResourceModel{
			Name:                types.StringValue("New Name"),
			Action:              types.StringValue("ALLOW"),
			Description:         types.StringValue("Updated desc"),
			Enabled:             types.BoolValue(false),
			IPVersion:           types.StringValue("IPV4"),
			Protocol:            types.StringValue("tcp"),
			ConnectionStateType: types.StringValue("RESPOND_ONLY"),
			ConnectionStates:    types.SetNull(types.StringType),
			MatchIPSec:          types.BoolNull(),
			Logging:             types.BoolNull(),
			CreateAllowRespond:  types.BoolNull(),
			Index:               types.Int64Null(),
			Source:              types.ObjectNull(endpointAttrTypes),
			Destination:         types.ObjectNull(endpointAttrTypes),
			Schedule:            types.ObjectNull(scheduleAttrTypes),
		}

		r.applyPlanToState(plan, state)

		assert.Equal(t, "New Name", state.Name.ValueString())
		assert.Equal(t, "ALLOW", state.Action.ValueString())
		assert.Equal(t, "Updated desc", state.Description.ValueString())
		assert.False(t, state.Enabled.ValueBool())
		assert.Equal(t, "IPV4", state.IPVersion.ValueString())
		assert.Equal(t, "tcp", state.Protocol.ValueString())
	})

	t.Run("null schedule in plan clears state schedule", func(t *testing.T) {
		schedObj := types.ObjectValueMust(scheduleAttrTypes, map[string]attr.Value{
			"mode":             types.StringValue("ALWAYS"),
			"date":             types.StringValue("2025-07-02"),
			"time_all_day":     types.BoolNull(),
			"time_range_start": types.StringValue("09:00"),
			"time_range_end":   types.StringValue("12:00"),
			"repeat_on_days":   types.SetNull(types.StringType),
			"date_start":       types.StringNull(),
			"date_end":         types.StringNull(),
		})
		state := &firewallPolicyResourceModel{
			Name:     types.StringValue("Scheduled Policy"),
			Action:   types.StringValue("BLOCK"),
			Schedule: schedObj,
		}

		plan := &firewallPolicyResourceModel{
			Name:     types.StringValue("Scheduled Policy"),
			Action:   types.StringValue("BLOCK"),
			Schedule: types.ObjectNull(scheduleAttrTypes),
		}

		r.applyPlanToState(plan, state)

		assert.True(t, state.Schedule.IsNull(), "schedule should be cleared when removed from plan")
	})

	t.Run("cleared optional fields in plan propagate to state", func(t *testing.T) {
		state := &firewallPolicyResourceModel{
			Name:               types.StringValue("My Policy"),
			Action:             types.StringValue("ALLOW"),
			Description:        types.StringValue("old description"),
			Logging:            types.BoolValue(true),
			MatchIPSec:         types.BoolValue(true),
			CreateAllowRespond: types.BoolValue(true),
		}

		plan := &firewallPolicyResourceModel{
			Name:               types.StringValue("My Policy"),
			Action:             types.StringValue("ALLOW"),
			Description:        types.StringNull(),
			Logging:            types.BoolValue(false),
			MatchIPSec:         types.BoolValue(false),
			CreateAllowRespond: types.BoolValue(false),
			Schedule:           types.ObjectNull(scheduleAttrTypes),
		}

		r.applyPlanToState(plan, state)

		assert.True(t, state.Description.IsNull(), "description should be cleared")
		assert.Equal(t, types.BoolValue(false), state.Logging, "logging should be cleared")
		assert.Equal(t, types.BoolValue(false), state.MatchIPSec, "match_ipsec should be cleared")
		assert.Equal(t, types.BoolValue(false), state.CreateAllowRespond, "create_allow_respond should be cleared")
	})
}

func TestScheduleCustomRequiresDatesValidator(t *testing.T) {
	v := scheduleCustomRequiresDatesValidator{}
	ctx := context.Background()

	makeScheduleObj := func(mode, dateStart, dateEnd string) types.Object {
		attrs := map[string]attr.Value{
			"mode":             types.StringValue(mode),
			"date":             types.StringNull(),
			"time_all_day":     types.BoolNull(),
			"time_range_start": types.StringValue("09:00"),
			"time_range_end":   types.StringValue("17:00"),
			"repeat_on_days":   types.SetNull(types.StringType),
			"date_start":       types.StringNull(),
			"date_end":         types.StringNull(),
		}
		if dateStart != "" {
			attrs["date_start"] = types.StringValue(dateStart)
		}
		if dateEnd != "" {
			attrs["date_end"] = types.StringValue(dateEnd)
		}
		return types.ObjectValueMust(scheduleAttrTypes, attrs)
	}

	t.Run("CUSTOM with both dates passes", func(t *testing.T) {
		req := validator.ObjectRequest{ConfigValue: makeScheduleObj("CUSTOM", "2030-01-01", "2030-12-31")}
		var resp validator.ObjectResponse
		v.ValidateObject(ctx, req, &resp)
		assert.False(t, resp.Diagnostics.HasError())
	})

	t.Run("CUSTOM missing date_start fails", func(t *testing.T) {
		req := validator.ObjectRequest{ConfigValue: makeScheduleObj("CUSTOM", "", "2030-12-31")}
		var resp validator.ObjectResponse
		v.ValidateObject(ctx, req, &resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Missing Required Attribute")
	})

	t.Run("CUSTOM missing date_end fails", func(t *testing.T) {
		req := validator.ObjectRequest{ConfigValue: makeScheduleObj("CUSTOM", "2030-01-01", "")}
		var resp validator.ObjectResponse
		v.ValidateObject(ctx, req, &resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Missing Required Attribute")
	})

	t.Run("EVERY_WEEK without dates passes", func(t *testing.T) {
		req := validator.ObjectRequest{ConfigValue: makeScheduleObj("EVERY_WEEK", "", "")}
		var resp validator.ObjectResponse
		v.ValidateObject(ctx, req, &resp)
		assert.False(t, resp.Diagnostics.HasError())
	})

	t.Run("null schedule object is skipped", func(t *testing.T) {
		req := validator.ObjectRequest{ConfigValue: types.ObjectNull(scheduleAttrTypes)}
		var resp validator.ObjectResponse
		v.ValidateObject(ctx, req, &resp)
		assert.False(t, resp.Diagnostics.HasError())
	})
}

func TestBuildEndpointRequest(t *testing.T) {
	t.Run("MAC matching sends values in macs field", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "MAC", []string{"aa:bb:cc:dd:ee:ff"}, "ANY", nil, "", false, false)
		assert.Equal(t, "MAC", ep.MatchingTarget)
		assert.Equal(t, []string{"aa:bb:cc:dd:ee:ff"}, ep.MACs)
		assert.Nil(t, ep.IPs)
	})

	t.Run("CLIENT matching sends values in client_macs field", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "CLIENT", []string{"02:aa:bb:cc:dd:01", "02:aa:bb:cc:dd:02"}, "ANY", nil, "", false, false)
		assert.Equal(t, "CLIENT", ep.MatchingTarget)
		assert.Equal(t, []string{"02:aa:bb:cc:dd:01", "02:aa:bb:cc:dd:02"}, ep.ClientMACs)
		assert.Nil(t, ep.IPs)
		assert.Nil(t, ep.MACs)
	})

	t.Run("IP matching sends values in ips field", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "IP", []string{"10.0.0.1"}, "ANY", nil, "", false, false)
		assert.Equal(t, "IP", ep.MatchingTarget)
		assert.Equal(t, []string{"10.0.0.1"}, ep.IPs)
		assert.Nil(t, ep.MACs)
	})

	t.Run("NETWORK matching sends values in network_ids field", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "NETWORK", []string{"net-001", "net-002"}, "ANY", nil, "", false, false)
		assert.Equal(t, "NETWORK", ep.MatchingTarget)
		assert.Equal(t, []string{"net-001", "net-002"}, ep.NetworkIDs)
		assert.Nil(t, ep.IPs)
		assert.Nil(t, ep.MACs)
		assert.Nil(t, ep.ClientMACs)
	})

	t.Run("NETWORK match_opposite uses match_opposite_networks", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "NETWORK", []string{"net-001"}, "ANY", nil, "", false, true)
		assert.Nil(t, ep.MatchOppositeIPs)
		require.NotNil(t, ep.MatchOppositeNetworks)
		assert.True(t, *ep.MatchOppositeNetworks)
	})

	t.Run("NETWORK request JSON uses network_ids, not ips", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "NETWORK", []string{"net-001"}, "ANY", nil, "", false, true)
		b, err := json.Marshal(ep)
		require.NoError(t, err)
		var m map[string]any
		require.NoError(t, json.Unmarshal(b, &m))
		assert.Equal(t, []any{"net-001"}, m["network_ids"])
		assert.NotContains(t, m, "ips")
		assert.Equal(t, true, m["match_opposite_networks"])
		assert.NotContains(t, m, "match_opposite_ips")
	})

	t.Run("match_opposite_ports set when true", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "ANY", nil, "SPECIFIC", nil, "", true, false)
		assert.NotNil(t, ep.MatchOppositePorts)
		assert.True(t, *ep.MatchOppositePorts)
		assert.Nil(t, ep.MatchOppositeIPs)
	})

	t.Run("match_opposite_ips set when true", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "IP", []string{"10.0.0.1"}, "ANY", nil, "", false, true)
		assert.Nil(t, ep.MatchOppositePorts)
		assert.NotNil(t, ep.MatchOppositeIPs)
		assert.True(t, *ep.MatchOppositeIPs)
	})

	t.Run("match_opposite fields nil when false", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "ANY", nil, "ANY", nil, "", false, false)
		assert.Nil(t, ep.MatchOppositePorts)
		assert.Nil(t, ep.MatchOppositeIPs)
	})

	t.Run("port_group_id sets port_matching_type to OBJECT", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "ANY", nil, "ANY", nil, "pg-001", true, false)
		assert.Equal(t, "OBJECT", ep.PortMatchingType)
		assert.Equal(t, "pg-001", ep.PortGroupID)
		assert.NotNil(t, ep.MatchOppositePorts)
		assert.True(t, *ep.MatchOppositePorts)
	})

	t.Run("port sets port_matching_type to SPECIFIC", func(t *testing.T) {
		port := int64(443)
		ep := unifi.BuildEndpointRequest("zone1", "ANY", nil, "ANY", &port, "", false, false)
		assert.Equal(t, "SPECIFIC", ep.PortMatchingType)
		assert.Equal(t, int64(443), *ep.Port)
	})

	t.Run("port_matching_type preserved when no port or port_group_id", func(t *testing.T) {
		ep := unifi.BuildEndpointRequest("zone1", "ANY", nil, "ANY", nil, "", false, false)
		assert.Equal(t, "ANY", ep.PortMatchingType)
	})
}

func TestResolvePortMatchingType(t *testing.T) {
	t.Run("port_group_id takes precedence", func(t *testing.T) {
		port := int64(443)
		result := unifi.ResolvePortMatchingType("ANY", &port, "pg-001")
		assert.Equal(t, "OBJECT", result)
	})

	t.Run("port sets SPECIFIC", func(t *testing.T) {
		port := int64(80)
		result := unifi.ResolvePortMatchingType("ANY", &port, "")
		assert.Equal(t, "SPECIFIC", result)
	})

	t.Run("neither falls through", func(t *testing.T) {
		result := unifi.ResolvePortMatchingType("ANY", nil, "")
		assert.Equal(t, "ANY", result)
	})

	t.Run("explicit OBJECT preserved", func(t *testing.T) {
		result := unifi.ResolvePortMatchingType("OBJECT", nil, "pg-001")
		assert.Equal(t, "OBJECT", result)
	})
}

func TestResolveIPs(t *testing.T) {
	t.Run("MAC matching returns macs", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "MAC",
			MACs:           []string{"aa:bb:cc:dd:ee:ff"},
		}
		assert.Equal(t, []string{"aa:bb:cc:dd:ee:ff"}, ep.ResolveIPs())
	})

	t.Run("IID matching also returns macs", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "MAC",
			MACs:           []string{"aa:bb:cc:dd:ee:ff"},
		}
		assert.Equal(t, []string{"aa:bb:cc:dd:ee:ff"}, ep.ResolveIPs())
	})

	t.Run("CLIENT matching returns client_macs", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "CLIENT",
			ClientMACs:     []string{"02:aa:bb:cc:dd:01", "02:aa:bb:cc:dd:02"},
		}
		assert.Equal(t, []string{"02:aa:bb:cc:dd:01", "02:aa:bb:cc:dd:02"}, ep.ResolveIPs())
	})

	t.Run("IP matching returns ips", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "IP",
			IPs:            []string{"10.0.0.1"},
		}
		assert.Equal(t, []string{"10.0.0.1"}, ep.ResolveIPs())
	})

	t.Run("NETWORK matching returns network_ids", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "NETWORK",
			NetworkIDs:     []string{"net-001"},
		}
		assert.Equal(t, []string{"net-001"}, ep.ResolveIPs())
	})

	t.Run("NETWORK matching falls back to ips when network_ids is empty", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "NETWORK",
			IPs:            []string{"net-001"},
		}
		assert.Equal(t, []string{"net-001"}, ep.ResolveIPs())
	})

	t.Run("ANY matching returns ips", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "ANY",
		}
		assert.Nil(t, ep.ResolveIPs())
	})

	t.Run("CLIENT matching falls back to ips when client_macs empty", func(t *testing.T) {
		ep := &unifi.FirewallPolicyEndpointResponse{
			MatchingTarget: "CLIENT",
			IPs:            []string{"02:aa:bb:cc:dd:01"},
		}
		assert.Equal(t, []string{"02:aa:bb:cc:dd:01"}, ep.ResolveIPs())
	})
}

// ---------------------------------------------------------------------------
// Acceptance tests
// ---------------------------------------------------------------------------

func TestAccFirewallPolicy_basic(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "name", policyName),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "BLOCK"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "enabled", "true"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "ip_version", "BOTH"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "protocol", "all"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_state_type", "ALL"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "site", "default"),
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "id"),
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "source.zone_id"),
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "destination.zone_id"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_allow(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-a-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-a-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-allow-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "ALLOW"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
    ips     = ["10.0.0.0/24"]
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "ALLOW"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.ips.#", "1"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_macAddressSource(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-mac-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-mac-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-mac-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id       = terrifi_firewall_zone.zone1.id
    mac_addresses = ["aa:bb:cc:dd:ee:ff"]
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "BLOCK"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.mac_addresses.#", "1"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.mac_addresses.0", "aa:bb:cc:dd:ee:ff"),
				),
			},
		},
	})
}

// NOTE: No acceptance test for mac_addresses in the destination endpoint.
// The UniFi v2 API uses different enum classes for source and destination
// matching_target. The source enum includes "MAC" but the destination enum
// does not (it lists IID instead, which causes HTTP 500). This is a firmware
// bug (#69). mac_addresses works correctly in source.

func TestAccFirewallPolicy_deviceIDs(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-dev-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-dev-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-dev-%s", randomSuffix())
	mac := randomMAC()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_client_device" "test" {
  mac  = %q
  name = "tfacc-pol-device"
}

resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id    = terrifi_firewall_zone.zone1.id
    device_ids = [terrifi_client_device.test.mac]
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, mac, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "BLOCK"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.device_ids.#", "1"),
					resource.TestCheckResourceAttrPair(
						"terrifi_firewall_policy.test", "source.device_ids.0",
						"terrifi_client_device.test", "mac",
					),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_updateAction(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-ua-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-ua-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-upact-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "BLOCK"),
				),
			},
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "ALLOW"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "ALLOW"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_updateZones(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-uz-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-uz-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-upz-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("terrifi_firewall_policy.test", "source.zone_id", "terrifi_firewall_zone.zone1", "id"),
					resource.TestCheckResourceAttrPair("terrifi_firewall_policy.test", "destination.zone_id", "terrifi_firewall_zone.zone2", "id"),
				),
			},
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone2.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone1.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("terrifi_firewall_policy.test", "source.zone_id", "terrifi_firewall_zone.zone2", "id"),
					resource.TestCheckResourceAttrPair("terrifi_firewall_policy.test", "destination.zone_id", "terrifi_firewall_zone.zone1", "id"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_protocol(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pr-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pr-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-proto-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "ALLOW"
  protocol = "tcp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id          = terrifi_firewall_zone.zone2.id
    port_matching_type = "SPECIFIC"
    port             = 80
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "protocol", "tcp"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port_matching_type", "SPECIFIC"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port", "80"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_schedule(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-sc-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-sc-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-sched-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)
	baseConfig := func(extra string) string {
		return zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
%s}
`, policyName, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: baseConfig(`
  schedule {
    mode             = "EVERY_WEEK"
    time_range_start = "08:00"
    time_range_end   = "17:00"
    repeat_on_days   = ["mon", "tue", "wed", "thu", "fri"]
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.mode", "EVERY_WEEK"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_start", "08:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_end", "17:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.repeat_on_days.#", "5"),
				),
			},
			// Remove the schedule block — verifies the "was absent, but now present" bug is fixed.
			{
				Config: baseConfig(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "schedule.mode"),
				),
			},
			// Re-add schedule with mode=ALWAYS plus extra fields (matches the exact
			// scenario reported in issue #130 where isDefaultSchedule was not triggered).
			{
				Config: baseConfig(`
  schedule {
    mode             = "ALWAYS"
    date             = "2025-07-02"
    time_range_start = "09:00"
    time_range_end   = "12:00"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.mode", "ALWAYS"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date", "2025-07-02"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_start", "09:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_end", "12:00"),
				),
			},
			// Remove ALWAYS+extra-fields schedule — the other variant of the bug.
			{
				Config: baseConfig(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "schedule.mode"),
				),
			},
			// ONE_TIME_ONLY mode — verified working scenario from issue report.
			// CUSTOM mode is returned by the API for some UI-created schedules but
			// cannot be set via the API (returns 400 "Missing date range"); use
			// ONE_TIME_ONLY instead when a date-bounded schedule is needed.
			{
				Config: baseConfig(`
  schedule {
    mode             = "ONE_TIME_ONLY"
    date             = "2030-01-01"
    time_range_start = "09:00"
    time_range_end   = "12:00"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.mode", "ONE_TIME_ONLY"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date", "2030-01-01"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_start", "09:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_end", "12:00"),
				),
			},
		},
	})
}

// TestAccFirewallPolicy_oneTimeOnly covers the ONE_TIME_ONLY schedule mode full
// lifecycle: create, update, import, and removal. ONE_TIME_ONLY is the correct
// mode to use for date-bounded schedules; CUSTOM is returned by the API for
// certain UI-created schedules but cannot be set via the API directly.
func TestAccFirewallPolicy_oneTimeOnly(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-oto-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-oto-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-oto-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)
	baseConfig := func(extra string) string {
		return zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
%s}
`, policyName, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with ONE_TIME_ONLY mode, date, and time range.
			{
				Config: baseConfig(`
  schedule {
    mode             = "ONE_TIME_ONLY"
    date             = "2030-01-01"
    time_range_start = "09:00"
    time_range_end   = "12:00"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.mode", "ONE_TIME_ONLY"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date", "2030-01-01"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_start", "09:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_end", "12:00"),
				),
			},
			// Update date and time range.
			{
				Config: baseConfig(`
  schedule {
    mode             = "ONE_TIME_ONLY"
    date             = "2030-06-15"
    time_range_start = "08:00"
    time_range_end   = "18:00"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.mode", "ONE_TIME_ONLY"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date", "2030-06-15"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_start", "08:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_end", "18:00"),
				),
			},
			// Import with ONE_TIME_ONLY schedule intact.
			{
				ResourceName:      "terrifi_firewall_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Remove the schedule.
			{
				Config: baseConfig(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "schedule.mode"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_customSchedule(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-csc-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-csc-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-csc-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)
	baseConfig := func(extra string) string {
		return zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
%s}
`, policyName, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// All 7 days with date range.
			{
				Config: baseConfig(`
  schedule {
    mode             = "CUSTOM"
    time_range_start = "09:00"
    time_range_end   = "12:00"
    repeat_on_days   = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"]
    date_start       = "2030-01-01"
    date_end         = "2030-12-31"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.mode", "CUSTOM"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_start", "09:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_end", "12:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.repeat_on_days.#", "7"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date_start", "2030-01-01"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date_end", "2030-12-31"),
				),
			},
			// Subset of days with updated date range.
			{
				Config: baseConfig(`
  schedule {
    mode             = "CUSTOM"
    time_range_start = "08:00"
    time_range_end   = "18:00"
    repeat_on_days   = ["mon", "wed", "fri"]
    date_start       = "2030-03-01"
    date_end         = "2030-06-30"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.mode", "CUSTOM"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_start", "08:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.time_range_end", "18:00"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.repeat_on_days.#", "3"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date_start", "2030-03-01"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "schedule.date_end", "2030-06-30"),
				),
			},
			{
				ResourceName:      "terrifi_firewall_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: baseConfig(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "schedule.mode"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_disabled(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-dis-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-dis-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-disabled-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name    = %q
  action  = "BLOCK"
  enabled = false

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "enabled", "false"),
				),
			},
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name    = %q
  action  = "BLOCK"
  enabled = true

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "enabled", "true"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_logging(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-log-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-log-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-logging-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name    = %q
  action  = "BLOCK"
  logging = true

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "logging", "true"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_import(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-imp-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-imp-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-import-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
			},
			{
				ResourceName:      "terrifi_firewall_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccFirewallPolicy_importSiteID(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-imps-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-imps-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-impsid-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
			},
			{
				ResourceName:      "terrifi_firewall_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources["terrifi_firewall_policy.test"]
					if rs == nil {
						return "", fmt.Errorf("resource not found in state")
					}
					return fmt.Sprintf("%s:%s", rs.Primary.Attributes["site"], rs.Primary.Attributes["id"]), nil
				},
			},
		},
	})
}

func TestAccFirewallPolicy_description(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-desc-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-desc-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-desc-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name        = %q
  action      = "BLOCK"
  description = "Initial description"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "description", "Initial description"),
				),
			},
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name        = %q
  action      = "BLOCK"
  description = "Updated description"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "description", "Updated description"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_multiple(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-mul-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-mul-z2-%s", randomSuffix())
	pol1Name := fmt.Sprintf("tfacc-pol-multi1-%s", randomSuffix())
	pol2Name := fmt.Sprintf("tfacc-pol-multi2-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "pol1" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}

resource "terrifi_firewall_policy" "pol2" {
  name   = %q
  action = "ALLOW"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, pol1Name, pol2Name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.pol1", "name", pol1Name),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.pol1", "action", "BLOCK"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.pol2", "name", pol2Name),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.pol2", "action", "ALLOW"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_idempotent(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-id-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-id-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-idem-%s", randomSuffix())

	config := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "name", policyName),
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_indexComputed(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-idx-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-idx-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-idx-%s", randomSuffix())

	config := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "name", policyName),
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "index"),
				),
			},
			// Verify the controller-assigned index is stable (no drift).
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_createAllowRespond(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-car-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-car-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-car-%s", randomSuffix())

	config := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name                 = %q
  action               = "ALLOW"
  create_allow_respond = true

  source {
    zone_id = terrifi_firewall_zone.zone1.id
    ips     = ["192.168.1.100"]
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "name", policyName),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "ALLOW"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "create_allow_respond", "true"),
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "index"),
				),
			},
			// Verify no drift after refresh — this was the exact scenario
			// from issue #70 that triggered the "inconsistent result" error.
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_matchOppositePorts(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-mop-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-mop-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-mop-%s", randomSuffix())

	config := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "ALLOW"
  protocol = "tcp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id              = terrifi_firewall_zone.zone2.id
    port_matching_type   = "SPECIFIC"
    port                 = 443
    match_opposite_ports = true
  }
}
`, policyName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ports", "true"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port", "443"),
				),
			},
			// Verify no drift on second apply.
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_matchOppositeIPs(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-moi-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-moi-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-moi-%s", randomSuffix())

	config := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id            = terrifi_firewall_zone.zone1.id
    ips                = ["10.0.0.0/24"]
    match_opposite_ips = true
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ips", "true"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.ips.#", "1"),
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_matchOppositeUpdate(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-mou-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-mou-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-mou-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create without match_opposite.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "ALLOW"
  protocol = "tcp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id            = terrifi_firewall_zone.zone2.id
    port_matching_type = "SPECIFIC"
    port               = 80
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port", "80"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ports"),
				),
			},
			// Step 2: Enable match_opposite_ports.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "ALLOW"
  protocol = "tcp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id              = terrifi_firewall_zone.zone2.id
    port_matching_type   = "SPECIFIC"
    port                 = 80
    match_opposite_ports = true
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ports", "true"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_portGroupID(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pg-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pg-z2-%s", randomSuffix())
	groupName := fmt.Sprintf("tfacc-pol-pg-grp-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-pg-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create policy with port_group_id on destination.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = "udp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id            = terrifi_firewall_zone.zone2.id
    port_matching_type = "OBJECT"
    port_group_id      = terrifi_firewall_group.test_ports.id
  }
}
`, groupName, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "destination.port_group_id"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port_matching_type", "OBJECT"),
				),
			},
			// Step 2: No drift on re-apply.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = "udp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id            = terrifi_firewall_zone.zone2.id
    port_matching_type = "OBJECT"
    port_group_id      = terrifi_firewall_group.test_ports.id
  }
}
`, groupName, policyName),
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_portGroupIDWithMatchOpposite(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pgmo-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pgmo-z2-%s", randomSuffix())
	groupName := fmt.Sprintf("tfacc-pol-pgmo-grp-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-pgmo-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with port_group_id + match_opposite_ports (the issue #84 scenario).
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = "udp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id              = terrifi_firewall_zone.zone2.id
    port_matching_type   = "OBJECT"
    port_group_id        = terrifi_firewall_group.test_ports.id
    match_opposite_ports = true
  }
}
`, groupName, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "destination.port_group_id"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port_matching_type", "OBJECT"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ports", "true"),
				),
			},
			// Step 2: No drift on re-apply.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = "udp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id              = terrifi_firewall_zone.zone2.id
    port_matching_type   = "OBJECT"
    port_group_id        = terrifi_firewall_group.test_ports.id
    match_opposite_ports = true
  }
}
`, groupName, policyName),
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_portGroupIDUpdate(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pgu-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pgu-z2-%s", randomSuffix())
	groupName := fmt.Sprintf("tfacc-pol-pgu-grp-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-pgu-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with specific port.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = "udp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id            = terrifi_firewall_zone.zone2.id
    port_matching_type = "SPECIFIC"
    port               = 123
  }
}
`, groupName, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port", "123"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port_matching_type", "SPECIFIC"),
				),
			},
			// Step 2: Update to use port group instead.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = "udp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id              = terrifi_firewall_zone.zone2.id
    port_matching_type   = "OBJECT"
    port_group_id        = terrifi_firewall_group.test_ports.id
    match_opposite_ports = true
  }
}
`, groupName, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "destination.port_group_id"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.port_matching_type", "OBJECT"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ports", "true"),
				),
			},
			// Step 3: No drift on re-apply.
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "BLOCK"
  protocol = "udp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id              = terrifi_firewall_zone.zone2.id
    port_matching_type   = "OBJECT"
    port_group_id        = terrifi_firewall_group.test_ports.id
    match_opposite_ports = true
  }
}
`, groupName, policyName),
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_portGroupIDOnSource(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-pgs-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-pgs-z2-%s", randomSuffix())
	groupName := fmt.Sprintf("tfacc-pol-pgs-grp-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-pgs-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["80", "443"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "ALLOW"
  protocol = "tcp"

  source {
    zone_id              = terrifi_firewall_zone.zone1.id
    port_matching_type   = "OBJECT"
    port_group_id        = terrifi_firewall_group.test_ports.id
    match_opposite_ports = true
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, groupName, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("terrifi_firewall_policy.test", "source.port_group_id"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.port_matching_type", "OBJECT"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ports", "true"),
				),
			},
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_group" "test_ports" {
  name    = %q
  type    = "port-group"
  members = ["80", "443"]
}

resource "terrifi_firewall_policy" "test" {
  name     = %q
  action   = "ALLOW"
  protocol = "tcp"

  source {
    zone_id              = terrifi_firewall_zone.zone1.id
    port_matching_type   = "OBJECT"
    port_group_id        = terrifi_firewall_group.test_ports.id
    match_opposite_ports = true
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, groupName, policyName),
				PlanOnly: true,
			},
		},
	})
}

func TestAccFirewallPolicy_customConnectionStateType(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-cst-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-cst-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-custom-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name                  = %q
  action                = "BLOCK"
  connection_state_type = "CUSTOM"
  connection_states     = ["INVALID"]

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_state_type", "CUSTOM"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_states.#", "1"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "connection_states.*", "INVALID"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_customConnectionStateTypeMultiple(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-csm-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-csm-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-custm-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name                  = %q
  action                = "ALLOW"
  connection_state_type = "CUSTOM"
  connection_states     = ["NEW", "ESTABLISHED", "RELATED"]

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_state_type", "CUSTOM"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_states.#", "3"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "connection_states.*", "NEW"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "connection_states.*", "ESTABLISHED"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "connection_states.*", "RELATED"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_icmpv6Protocol(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-icmp6-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-icmp6-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-icmpv6-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name       = %q
  action     = "ALLOW"
  ip_version = "IPV6"
  protocol   = "icmpv6"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "protocol", "icmpv6"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "ip_version", "IPV6"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_icmpProtocol(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-icmp-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-icmp-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-icmp-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name       = %q
  action     = "ALLOW"
  ip_version = "IPV4"
  protocol   = "icmp"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "protocol", "icmp"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "ip_version", "IPV4"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_updateConnectionStateType(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-ucst-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-ucst-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-ucst-%s", randomSuffix())

	zonesConfig := testAccFirewallPolicyZonesConfig(zone1Name, zone2Name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_state_type", "ALL"),
				),
			},
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name                  = %q
  action                = "BLOCK"
  connection_state_type = "CUSTOM"
  connection_states     = ["INVALID"]

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_state_type", "CUSTOM"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_states.#", "1"),
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "connection_states.*", "INVALID"),
				),
			},
			{
				Config: zonesConfig + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "connection_state_type", "ALL"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_createAllowRespondExternalZone(t *testing.T) {
	// The external zone is predefined on real controllers only. Guard TF_ACC
	// first so the framework's own skip fires when running as unit tests, then
	// validate env vars and hardware requirement before the API lookup.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' set")
	}
	preCheck(t)

	externalZoneID := getExternalZoneID(t)
	srcZoneName := fmt.Sprintf("tfacc-pol-car-src-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-car-ext-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// create_allow_respond = true + external zone destination → plan-time error.
				Config: fmt.Sprintf(`
resource "terrifi_firewall_zone" "source" {
  name = %q
}

resource "terrifi_firewall_policy" "test" {
  name                 = %q
  action               = "ALLOW"
  create_allow_respond = true

  source {
    zone_id = terrifi_firewall_zone.source.id
  }

  destination {
    zone_id = %q
  }
}
`, srcZoneName, policyName, externalZoneID),
				ExpectError: regexp.MustCompile(`create_allow_respond is not supported`),
			},
			{
				// Same config without create_allow_respond succeeds.
				Config: fmt.Sprintf(`
resource "terrifi_firewall_zone" "source" {
  name = %q
}

resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "ALLOW"

  source {
    zone_id = terrifi_firewall_zone.source.id
  }

  destination {
    zone_id = %q
  }
}
`, srcZoneName, policyName, externalZoneID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "action", "ALLOW"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "create_allow_respond", "false"),
				),
			},
		},
	})
}

func TestAccFirewallPolicy_createAllowRespondNonExternal(t *testing.T) {
	zone1Name := fmt.Sprintf("tfacc-pol-car-z1-%s", randomSuffix())
	zone2Name := fmt.Sprintf("tfacc-pol-car-z2-%s", randomSuffix())
	policyName := fmt.Sprintf("tfacc-pol-car-%s", randomSuffix())

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// create_allow_respond = true + non-external destination → no error.
				Config: testAccFirewallPolicyZonesConfig(zone1Name, zone2Name) + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name                 = %q
  action               = "ALLOW"
  create_allow_respond = true

  source {
    zone_id = terrifi_firewall_zone.zone1.id
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
  }
}
`, policyName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "create_allow_respond", "true"),
				),
			},
		},
	})
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// getExternalZoneID returns the ID of the predefined external (WAN) zone on the
// connected controller. Fails the test if no such zone exists.
func getExternalZoneID(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	cfg := ClientConfigFromEnv()
	client, err := NewClient(ctx, cfg)
	if err != nil {
		t.Fatalf("failed to create test client: %s", err)
	}

	var zones []unifi.FirewallZone
	if err := client.Do(ctx, http.MethodGet,
		fmt.Sprintf("%s%s/v2/api/site/%s/firewall/zone", client.BaseURL, client.APIPath, client.Site),
		struct{}{}, &zones,
	); err != nil {
		t.Fatalf("failed to list firewall zones: %s", err)
	}

	for _, z := range zones {
		if z.ZoneKey == "external" {
			return z.ID
		}
	}
	t.Fatal("no external zone found on this controller — is zone-based firewall enabled?")
	return ""
}

func testAccFirewallPolicyZonesConfig(zone1Name, zone2Name string) string {
	return fmt.Sprintf(`
resource "terrifi_firewall_zone" "zone1" {
  name = %q
}

resource "terrifi_firewall_zone" "zone2" {
  name = %q
}
`, zone1Name, zone2Name)
}

// TestFirewallPolicyEndpointResponseNetwork parses an endpoint as returned by
// the controller (UniFi Network 10.x, captured from a UDR) for a policy whose
// source matches a network. The network IDs are in "network_ids" and the
// invert flag in "match_opposite_networks"; "ips" is absent.
func TestFirewallPolicyEndpointResponseNetwork(t *testing.T) {
	const raw = `{
		"match_mac": false,
		"match_opposite_networks": false,
		"match_opposite_ports": false,
		"matching_target": "NETWORK",
		"network_ids": ["6668efccfacfe044d39f0001"],
		"port_matching_type": "ANY",
		"zone_id": "68b3467cfbb09922b51f0001"
	}`

	t.Run("network_ids are read back", func(t *testing.T) {
		var ep unifi.FirewallPolicyEndpointResponse
		require.NoError(t, json.Unmarshal([]byte(raw), &ep))
		src := ep.ToSource()
		assert.Equal(t, "NETWORK", src.MatchingTarget)
		assert.Equal(t, []string{"6668efccfacfe044d39f0001"}, src.IPs)
		assert.False(t, src.MatchOppositeIPs)

		dst := ep.ToDestination()
		assert.Equal(t, []string{"6668efccfacfe044d39f0001"}, dst.IPs)
	})

	t.Run("match_opposite_networks maps to match_opposite_ips", func(t *testing.T) {
		var ep unifi.FirewallPolicyEndpointResponse
		require.NoError(t, json.Unmarshal([]byte(raw), &ep))
		ep.MatchOppositeNetworks = true
		assert.True(t, ep.ToSource().MatchOppositeIPs)
		assert.True(t, ep.ToDestination().MatchOppositeIPs)
	})

	t.Run("stale match_opposite_ips is ignored for NETWORK", func(t *testing.T) {
		var ep unifi.FirewallPolicyEndpointResponse
		require.NoError(t, json.Unmarshal([]byte(raw), &ep))
		ep.MatchOppositeIPs = true
		assert.False(t, ep.ToSource().MatchOppositeIPs)
	})

	t.Run("IP target ignores network fields", func(t *testing.T) {
		ep := unifi.FirewallPolicyEndpointResponse{
			MatchingTarget:        "IP",
			IPs:                   []string{"192.168.1.10"},
			MatchOppositeIPs:      true,
			MatchOppositeNetworks: false,
		}
		src := ep.ToSource()
		assert.Equal(t, []string{"192.168.1.10"}, src.IPs)
		assert.True(t, src.MatchOppositeIPs)
	})
}

// TestAccFirewallPolicy_networkIDs covers network-based matching end to end:
// the API stores network targets in "network_ids" (with their own
// "match_opposite_networks" flag). Refresh, import, clearing inversion, and
// transitions between network, IP and ANY matching must preserve both endpoints.
func TestAccFirewallPolicy_networkIDs(t *testing.T) {
	sfx := randomSuffix()
	// Consecutive VLANs: three independent randomVLAN() calls could collide.
	vlanA := randomVLAN()
	vlanB, vlanC := vlanA+1, vlanA+2
	base := testAccFirewallPolicyNetworksConfig(sfx, vlanA, vlanB, vlanC)
	policyName := fmt.Sprintf("tfacc-pol-net-%s", sfx)

	policy := func(source, destination string) string {
		return base + fmt.Sprintf(`
resource "terrifi_firewall_policy" "test" {
  name   = %q
  action = "ALLOW"

  source {
    zone_id = terrifi_firewall_zone.zone1.id
%s
  }

  destination {
    zone_id = terrifi_firewall_zone.zone2.id
%s
  }
}
`, policyName, source, destination)
	}
	sourceNetwork := `    network_ids = [terrifi_network.b.id]`
	destinationNetwork := `    network_ids = [terrifi_network.c.id]`
	invertedSource := `    network_ids = [terrifi_network.a.id, terrifi_network.b.id]
    match_opposite_ips = true`
	invertedDestination := destinationNetwork + "\n    match_opposite_ips = true"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Network on both ends; the post-apply refresh must not drift.
			{
				Config: policy(`    network_ids = [terrifi_network.a.id]`, destinationNetwork),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.network_ids.#", "1"),
					resource.TestCheckResourceAttrPair("terrifi_firewall_policy.test", "source.network_ids.0", "terrifi_network.a", "id"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.network_ids.#", "1"),
					resource.TestCheckResourceAttrPair("terrifi_firewall_policy.test", "destination.network_ids.0", "terrifi_network.c", "id"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.ips.#"),
				),
			},
			// Import reads network_ids back from the API.
			{
				ResourceName:            "terrifi_firewall_policy.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"index"},
			},
			// Two networks, inverted (match_opposite_networks in the API).
			{
				Config: policy(invertedSource, destinationNetwork),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.network_ids.#", "2"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ips", "true"),
				),
			},
			// Import must retain inversion as well as both network IDs.
			{
				ResourceName:            "terrifi_firewall_policy.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"index"},
			},
			// Clear inversion without changing the target or the network IDs.
			{
				Config: policy(`    network_ids = [terrifi_network.a.id, terrifi_network.b.id]`, destinationNetwork),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.network_ids.#", "2"),
					resource.TestCheckTypeSetElemAttrPair("terrifi_firewall_policy.test", "source.network_ids.*", "terrifi_network.a", "id"),
					resource.TestCheckTypeSetElemAttrPair("terrifi_firewall_policy.test", "source.network_ids.*", "terrifi_network.b", "id"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ips"),
				),
			},
			// Restore inversion before switching to IP to exercise stale flags.
			{
				Config: policy(invertedSource, destinationNetwork),
				Check:  resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ips", "true"),
			},
			// Network -> IP.
			{
				Config: policy(fmt.Sprintf(`    ips = ["10.%d.%d.5"]`, vlanA/256, vlanA%256), destinationNetwork),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.ips.#", "1"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.network_ids.#"),
					// false is stored as null
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ips"),
				),
			},
			// IP -> network.
			{
				Config: policy(sourceNetwork, destinationNetwork),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.network_ids.#", "1"),
					resource.TestCheckResourceAttrPair("terrifi_firewall_policy.test", "source.network_ids.0", "terrifi_network.b", "id"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.ips.#"),
				),
			},
			// Destination inversion has its own API field, just like source.
			{
				Config: policy(sourceNetwork, invertedDestination),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ips", "true"),
					resource.TestCheckTypeSetElemAttrPair("terrifi_firewall_policy.test", "destination.network_ids.*", "terrifi_network.c", "id"),
				),
			},
			{
				ResourceName:            "terrifi_firewall_policy.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"index"},
			},
			// Clear destination inversion while retaining the same network.
			{
				Config: policy(sourceNetwork, destinationNetwork),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ips"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.network_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair("terrifi_firewall_policy.test", "destination.network_ids.*", "terrifi_network.c", "id"),
				),
			},
			// Exercise destination NETWORK -> IP -> NETWORK too.
			{
				Config: policy(sourceNetwork, fmt.Sprintf(`    ips = ["10.%d.%d.5"]`, vlanC/256, vlanC%256)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemAttr("terrifi_firewall_policy.test", "destination.ips.*", fmt.Sprintf("10.%d.%d.5", vlanC/256, vlanC%256)),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.network_ids.#"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ips"),
				),
			},
			{
				Config: policy(sourceNetwork, invertedDestination),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.network_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair("terrifi_firewall_policy.test", "destination.network_ids.*", "terrifi_network.c", "id"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.ips.#"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ips", "true"),
				),
			},
			// Remove both filters, including an inverted destination filter.
			{
				Config: policy("", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.network_ids.#"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.network_ids.#"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.ips.#"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.ips.#"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ips"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ips"),
				),
			},
			// ANY -> NETWORK must restore only the requested filters.
			{
				Config: policy(sourceNetwork, destinationNetwork),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "source.network_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair("terrifi_firewall_policy.test", "source.network_ids.*", "terrifi_network.b", "id"),
					resource.TestCheckResourceAttr("terrifi_firewall_policy.test", "destination.network_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair("terrifi_firewall_policy.test", "destination.network_ids.*", "terrifi_network.c", "id"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "source.match_opposite_ips"),
					resource.TestCheckNoResourceAttr("terrifi_firewall_policy.test", "destination.match_opposite_ips"),
				),
			},
		},
	})
}

// testAccFirewallPolicyNetworksConfig returns three networks and two zones:
// zone1 holds networks a and b, zone2 holds network c. Network matches must
// reference networks of the endpoint's zone.
func testAccFirewallPolicyNetworksConfig(sfx string, vlanA, vlanB, vlanC int) string {
	network := func(key string, vlan int) string {
		return fmt.Sprintf(`
resource "terrifi_network" %q {
  name    = "tfacc-pol-net-%s-%s"
  purpose = "corporate"
  vlan_id = %d
  subnet  = "10.%d.%d.1/24"
}
`, key, key, sfx, vlan, vlan/256, vlan%256)
	}
	return network("a", vlanA) + network("b", vlanB) + network("c", vlanC) + fmt.Sprintf(`
resource "terrifi_firewall_zone" "zone1" {
  name        = "tfacc-pol-net-z1-%s"
  network_ids = [terrifi_network.a.id, terrifi_network.b.id]
}

resource "terrifi_firewall_zone" "zone2" {
  name        = "tfacc-pol-net-z2-%s"
  network_ids = [terrifi_network.c.id]
}
`, sfx, sfx)
}
