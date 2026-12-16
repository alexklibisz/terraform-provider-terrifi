---
page_title: "terrifi_firewall_policy Resource - Terrifi"
subcategory: ""
description: |-
  Manages a firewall policy on the UniFi controller.
---

# terrifi_firewall_policy (Resource)

Manages a firewall policy on the UniFi controller. Firewall policies define traffic rules between firewall zones (e.g., block traffic from an IoT zone to a Trusted zone).

~> **Prerequisite:** Zone-based firewall must be enabled on your controller before using this resource. See `terrifi_firewall_zone` for setup instructions.

## Example Usage

### Block traffic between zones

```terraform
resource "terrifi_firewall_zone" "iot" {
  name = "IoT"
}

resource "terrifi_firewall_zone" "trusted" {
  name = "Trusted"
}

resource "terrifi_firewall_policy" "block_iot_to_trusted" {
  name   = "Block IoT to Trusted"
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.iot.id
  }

  destination {
    zone_id = terrifi_firewall_zone.trusted.id
  }
}
```

### Allow specific IPs and port

```terraform
resource "terrifi_firewall_policy" "allow_https" {
  name      = "Allow HTTPS from management"
  action    = "ALLOW"
  protocol  = "tcp"

  source {
    zone_id = terrifi_firewall_zone.management.id
    ips     = ["10.0.0.0/24"]
  }

  destination {
    zone_id            = terrifi_firewall_zone.servers.id
    port_matching_type = "SPECIFIC"
    port               = 443
  }
}
```

### Allow a port list and range

```terraform
resource "terrifi_firewall_policy" "allow_web" {
  name     = "Allow web and media"
  action   = "ALLOW"
  protocol = "tcp"

  source {
    zone_id = terrifi_firewall_zone.trusted.id
  }

  destination {
    zone_id            = terrifi_firewall_zone.servers.id
    port_matching_type = "SPECIFIC"
    ports              = ["80", "443", "8000-8100"]
  }
}
```

### Allow ping

```terraform
resource "terrifi_firewall_policy" "allow_ping" {
  name          = "Allow ping"
  action        = "ALLOW"
  ip_version    = "IPV4"
  protocol      = "icmp"
  icmp_typename = "ECHO_REQUEST"

  source {
    zone_id = terrifi_firewall_zone.trusted.id
  }

  destination {
    zone_id = terrifi_firewall_zone.servers.id
  }
}
```

### Block with port group exception

```terraform
resource "terrifi_firewall_group" "ntp_ports" {
  name    = "NTP Ports"
  type    = "port-group"
  members = ["123"]
}

resource "terrifi_firewall_policy" "block_except_ntp" {
  name   = "Block except NTP"
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.iot.id
  }

  destination {
    zone_id              = terrifi_firewall_zone.external.id
    port_matching_type   = "OBJECT"
    port_group_id        = terrifi_firewall_group.ntp_ports.id
    match_opposite_ports = true
  }
}
```

### Block by MAC address

```terraform
resource "terrifi_firewall_policy" "block_mac" {
  name   = "Block specific device"
  action = "BLOCK"

  source {
    zone_id       = terrifi_firewall_zone.iot.id
    mac_addresses = ["aa:bb:cc:dd:ee:ff"]
  }

  destination {
    zone_id = terrifi_firewall_zone.trusted.id
  }
}
```

### Weekly schedule

```terraform
resource "terrifi_firewall_policy" "weekday_block" {
  name   = "Block during work hours"
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.guest.id
  }

  destination {
    zone_id = terrifi_firewall_zone.internal.id
  }

  schedule {
    mode             = "EVERY_WEEK"
    time_range_start = "08:00"
    time_range_end   = "17:00"
    repeat_on_days   = ["mon", "tue", "wed", "thu", "fri"]
  }
}
```

### Custom schedule (date range with selected days)

Use `CUSTOM` mode to restrict a policy to specific days within a date range. Both `date_start` and `date_end` are required.

```terraform
resource "terrifi_firewall_policy" "holiday_block" {
  name   = "Block during holiday hours"
  action = "BLOCK"

  source {
    zone_id = terrifi_firewall_zone.guest.id
  }

  destination {
    zone_id = terrifi_firewall_zone.internal.id
  }

  schedule {
    mode             = "CUSTOM"
    date_start       = "2030-12-20"
    date_end         = "2031-01-05"
    time_range_start = "09:00"
    time_range_end   = "17:00"
    repeat_on_days   = ["mon", "wed", "fri"]
  }
}
```

## Schema

### Required

- `name` (String) — The name of the firewall policy.
- `action` (String) — The action to take. Valid values: `ALLOW`, `BLOCK`, `REJECT`.
- `source` (Block) — Source endpoint configuration. See [Source/Destination](#sourcedestination) below.
- `destination` (Block) — Destination endpoint configuration. See [Source/Destination](#sourcedestination) below.

### Optional

- `description` (String) — A description of the firewall policy.
- `enabled` (Boolean) — Whether the policy is enabled. Default: `true`.
- `ip_version` (String) — IP version to match. Valid values: `BOTH`, `IPV4`, `IPV6`. Default: `BOTH`.
- `protocol` (String) — Protocol to match. Valid values: `all`, `tcp`, `udp`, `tcp_udp`, `icmp`, `icmpv6`. Default: `all`.
- `icmp_typename` (String) — ICMP type to match, as the controller names it, e.g. `ANY` or `ECHO_REQUEST`. When omitted, the controller's value is kept, or chosen by the controller when the policy is created or its `protocol` changes. To match every ICMP type again, set it to `ANY`. The provider checks only the form of the name, an upper-case identifier, and the controller rejects names it does not know.
- `icmp_v6_typename` (String) — ICMPv6 type to match, with the same naming and behavior as `icmp_typename`.
- `connection_state_type` (String) — Connection state type. Valid values: `ALL`, `RESPOND_ONLY`, `CUSTOM`. When set to `CUSTOM`, specify individual states via `connection_states`. Default: `ALL`.
- `connection_states` (Set of String) — Connection states to match (e.g. `NEW`, `ESTABLISHED`, `RELATED`, `INVALID`).
- `match_ipsec` (Boolean) — Whether to match IPsec traffic. Default: `false`.
- `logging` (Boolean) — Whether to enable syslog logging for matched traffic. Default: `false`.
- `create_allow_respond` (Boolean) — Whether to create a corresponding allow-respond rule. Not supported when the destination zone is the external zone — UniFi handles WAN return traffic at the stateful firewall level automatically. Setting this to `true` with an external zone destination will produce an error at plan time. Default: `false`.
- `schedule` (Block) — Schedule configuration. See [Schedule](#schedule) below.
- `site` (String) — The site. Defaults to the provider site. Changing this forces a new resource.

Omitting `match_ipsec`, `logging`, or `create_allow_respond` is the same as setting it to `false`, and state always records `true` or `false`.
If an older provider recorded a disabled setting as `null`, the next refresh changes it to `false` in state without changing the controller.
Check any expressions that test these attributes for `null`.

### Read-Only

- `id` (String) — The ID of the firewall policy.
- `index` (Number) — The ordering index of the policy, assigned by the controller.

### Source/Destination

- `zone_id` (String, Required) — The firewall zone ID.
- `ips` (Set of String) — IP addresses or CIDR ranges to match.
- `mac_addresses` (Set of String) — MAC addresses to match. **Note:** Currently only supported in the `source` block. The UniFi v2 API uses different enum types for source vs. destination matching targets, and the destination enum does not include `MAC` (see [#69](https://github.com/alexklibisz/terraform-provider-terrifi/issues/69)).
- `network_ids` (Set of String) — Network IDs to match.
- `device_ids` (Set of String) — Client device MAC addresses to match. Use the `mac` attribute from `terrifi_client_device` resources.
- `port_matching_type` (String) — Port matching type. Valid values: `ANY`, `SPECIFIC`, `OBJECT`. Default: `ANY`. Automatically derived when `port` or `port_group_id` is set. Set it to `SPECIFIC` when `ports` is set.
- `port` (Number) — Specific port number (when `port_matching_type` is `SPECIFIC`).
- `ports` (Set of String) — Port list or range (when `port_matching_type` is `SPECIFIC`), e.g. `["80", "443", "8000-8100"]`. Each entry is a port number from 1 to 65535 or a range such as `8000-8100`. A single port number belongs in `port`, so a set with one entry must be a range. Set `port_matching_type` to `SPECIFIC` alongside it. Conflicts with `port` and `port_group_id`.
- `port_group_id` (String) — Port group ID (when `port_matching_type` is `OBJECT`).
- `match_opposite_ports` (Boolean) — Inverts the port matching. When `true` and action is `ALLOW`, all ports _except_ the specified ones are allowed. When `true` and action is `BLOCK`, all ports _except_ the specified ones are blocked.
- `match_opposite_ips` (Boolean) — Inverts the match on `ips` or `network_ids`. When `true` and action is `ALLOW`, everything _except_ the specified IPs or networks is allowed. When `true` and action is `BLOCK`, everything _except_ the specified IPs or networks is blocked.

At most one of `ips`, `mac_addresses`, `network_ids`, or `device_ids` may be set. When none is set, the endpoint matches any target.

`device_ids` is supported only in `source`. To match a client in `destination`, use `ips` with its IP address or `network_ids` to match its network.

### Schedule

- `mode` (String, Required) — Schedule mode. Valid values: `ALWAYS`, `EVERY_DAY`, `EVERY_WEEK`, `ONE_TIME_ONLY`, `CUSTOM`.
- `date` (String) — Date for one-time schedules (e.g. `2030-01-01`). Used with `ONE_TIME_ONLY` mode.
- `date_start` (String) — Start date of the schedule range (e.g. `2030-01-01`). Required when `mode` is `CUSTOM`.
- `date_end` (String) — End date of the schedule range (e.g. `2030-12-31`). Required when `mode` is `CUSTOM`.
- `time_all_day` (Boolean) — Whether the schedule applies all day.
- `time_range_start` (String) — Start time (e.g. `08:00`).
- `time_range_end` (String) — End time (e.g. `17:00`).
- `repeat_on_days` (Set of String) — Days of the week. Valid values: `mon`, `tue`, `wed`, `thu`, `fri`, `sat`, `sun`.

## Validation coverage

✅ Covered · ❌ Not covered · ◻️ Unavailable on this target · ⚠️ Conditional. See [validation coverage](../guides/validation-coverage.md) for definitions and limitations.

| Setting | Usage | Simulated | Hardware-in-the-loop |
| --- | --- | :---: | :---: |
| `name` | Create a named policy | ✅ | ✅ |
| `description` | Change the description | ✅ | ✅ |
| `action` | Set to `BLOCK` | ✅ | ✅ |
| `action` | Set to `ALLOW` | ✅ | ✅ |
| `action` | Set to `REJECT` | ❌ | ❌ |
| `enabled` | Set to `false` | ✅ | ✅ |
| `enabled` | Set to `true` | ✅ | ✅ |
| `ip_version` | Omit to use `BOTH` | ✅ | ✅ |
| `ip_version` | Set to `IPV4` | ✅ | ✅ |
| `ip_version` | Set to `IPV6` | ✅ | ✅ |
| `protocol` | Omit to use `all` | ✅ | ✅ |
| `protocol` | Set to `tcp` | ✅ | ✅ |
| `protocol` | Set to `udp` | ✅ | ✅ |
| `protocol` | Set to `icmp` | ✅ | ✅ |
| `protocol` | Set to `icmpv6` | ✅ | ✅ |
| `protocol` | Set to `tcp_udp` | ❌ | ❌ |
| `icmp_typename` | Set to `ECHO_REQUEST` | ✅ | ✅ |
| `icmp_typename` | Omit on an unrelated update to keep the type | ✅ | ✅ |
| `icmp_typename` | Change the type | ✅ | ✅ |
| `icmp_typename` | Set to `ANY` | ✅ | ✅ |
| `icmp_v6_typename` | Set to `ECHO_REQUEST` | ✅ | ✅ |
| `connection_state_type` | Set to `CUSTOM` | ✅ | ✅ |
| `connection_state_type` | Remove to restore `ALL` | ✅ | ✅ |
| `connection_state_type` | Set to `RESPOND_ONLY` | ❌ | ❌ |
| `connection_states` | Match `INVALID` | ✅ | ✅ |
| `connection_states` | Match a set of connection states | ✅ | ✅ |
| `match_ipsec` | Set to `true` | ❌ | ❌ |
| `match_ipsec` | Set to `false` | ✅ | ✅ |
| `match_ipsec` | Omit to use `false` | ✅ | ✅ |
| `logging` | Set to `true` | ✅ | ✅ |
| `logging` | Set to `false` | ✅ | ✅ |
| `logging` | Remove to restore `false` | ✅ | ✅ |
| `create_allow_respond` | Enable for a non-external destination | ✅ | ✅ |
| `create_allow_respond` | Set to `false` | ✅ | ✅ |
| `create_allow_respond` | Remove to restore `false` | ✅ | ✅ |
| `source.zone_id` | Assign a source zone | ✅ | ✅ |
| `destination.zone_id` | Assign a destination zone | ✅ | ✅ |
| `source.ips` | Match an IPv4 subnet | ✅ | ✅ |
| `source.mac_addresses` | Match a client MAC address | ✅ | ✅ |
| `source.device_ids` | Match a managed client | ✅ | ✅ |
| `destination.device_ids` | [Reject at plan time](https://github.com/alexklibisz/terraform-provider-terrifi/blob/main/internal/provider/firewall_policy_destination_test.go) | ✅ | ✅ |
| `source.network_ids` | Match source networks | ✅ | ✅ |
| `destination.network_ids` | Match destination networks | ✅ | ✅ |
| `destination.port` | Match a specific port | ✅ | ✅ |
| `destination.ports` | Match a port list | ✅ | ✅ |
| `destination.ports` | Mix a range into a port list | ✅ | ✅ |
| `destination.ports` | Replace with a single `port` and back | ✅ | ✅ |
| `source.ports` | Match a source port range | ✅ | ✅ |
| `destination.port_matching_type` | Set to `SPECIFIC` | ✅ | ✅ |
| `destination.port_matching_type` | Set to `OBJECT` | ✅ | ✅ |
| `source.port_group_id` | Match a source port group | ✅ | ✅ |
| `destination.port_group_id` | Match a destination port group | ✅ | ✅ |
| `source.match_opposite_ports` | Invert source port-group matching | ✅ | ✅ |
| `destination.match_opposite_ports` | Invert destination port matching | ✅ | ✅ |
| `source.match_opposite_ips` | Invert source IP matching | ✅ | ✅ |
| `destination.match_opposite_ips` | Invert destination network matching | ✅ | ✅ |
| `schedule.mode` | Set to `ALWAYS` | ✅ | ✅ |
| `schedule.mode` | Set to `EVERY_WEEK` | ✅ | ✅ |
| `schedule.mode` | Set to `ONE_TIME_ONLY` | ✅ | ✅ |
| `schedule.mode` | Set to `CUSTOM` | ✅ | ✅ |
| `schedule.date` | Set a one-time date | ✅ | ✅ |
| `schedule.date_start` | Set a custom range start | ✅ | ✅ |
| `schedule.date_end` | Set a custom range end | ✅ | ✅ |
| `schedule.repeat_on_days` | Select weekdays | ✅ | ✅ |
| `schedule.time_range_start` | Set a start time | ✅ | ✅ |
| `schedule.time_range_end` | Set an end time | ✅ | ✅ |

Configuration acceptance tests run on both targets. Rows marked ❌ on both targets have no dedicated acceptance test for that usage.

Evidence: [firewall_policy_resource_test.go](https://github.com/alexklibisz/terraform-provider-terrifi/blob/main/internal/provider/firewall_policy_resource_test.go), [firewall_policy_bool_test.go](https://github.com/alexklibisz/terraform-provider-terrifi/blob/main/internal/provider/firewall_policy_bool_test.go), and [firewall_policy_icmp_ports_test.go](https://github.com/alexklibisz/terraform-provider-terrifi/blob/main/internal/provider/firewall_policy_icmp_ports_test.go).

## Import

Firewall policies can be imported using the policy ID:

```shell
terraform import terrifi_firewall_policy.example <id>
```

If `match_ipsec`, `logging`, or `create_allow_respond` is enabled on the imported policy, set it to `true` in your configuration to keep it enabled.

To import from a non-default site, use the `site:id` format:

```shell
terraform import terrifi_firewall_policy.example <site>:<id>
```

You can also use the [Terrifi CLI](../index.md#cli) to generate import blocks for all firewall policies automatically:

```shell
terrifi generate-imports terrifi_firewall_policy
```
