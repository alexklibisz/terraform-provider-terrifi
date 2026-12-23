---
page_title: "terrifi_network Resource - Terrifi"
subcategory: ""
description: |-
  Manages a network on the UniFi controller.
---

# terrifi_network (Resource)

Manages a network on the UniFi controller. Supports `corporate` networks with VLAN configuration and DHCP settings, and `vlan-only` networks that carry no IP configuration.

## Example Usage

### Corporate network with VLAN and DHCP

```terraform
resource "terrifi_network" "iot" {
  name                     = "IoT"
  purpose                  = "corporate"
  vlan_id                  = 33
  subnet                   = "192.168.33.0/24"
  network_group            = "LAN"
  dhcp_enabled             = true
  dhcp_start               = "192.168.33.10"
  dhcp_stop                = "192.168.33.250"
  dhcp_lease               = 86400
  dhcp_dns                 = ["8.8.8.8", "8.8.4.4"]
  domain_name              = "iot.example"
  internet_access_enabled  = true
}
```

### Network boot (PXE)

```terraform
resource "terrifi_network" "lab" {
  name               = "Lab"
  purpose            = "corporate"
  vlan_id            = 40
  subnet             = "192.168.40.1/24"
  dhcp_enabled       = true
  dhcp_boot_enabled  = true
  dhcp_boot_server   = "192.168.40.5"
  dhcp_boot_filename = "netboot.xyz.kpxe"
}
```

### VLAN-only network

```terraform
resource "terrifi_network" "cameras" {
  name    = "Cameras"
  purpose = "vlan-only"
  vlan_id = 20
}
```

## Update behavior

Updates preserve controller settings this resource does not manage, including mDNS, IGMP snooping, DHCP relay, IPv6 configuration, and whether the network is enabled.
Corporate network updates select manual settings mode so the controller does not recompute managed DHCP settings.
Attributes with schema defaults, such as `dhcp_enabled`, continue to use those defaults when omitted.

Shortening `dhcp_dns` clears the removed entries.
Setting `dhcp_dns = []` clears all custom DNS servers and retains an empty list in Terraform state through refresh.
Omitting `dhcp_dns` leaves it computed from the controller; omission does not clear an existing list.

Setting `domain_name = ""` clears the domain name.
Omitting `domain_name` keeps the controller value.

The controller cannot clear the network boot server or file name, even when network boot is disabled.
`dhcp_boot_server` and `dhcp_boot_filename` therefore reject `""`, and removing either attribute from the configuration keeps the controller value in place.
Setting `dhcp_boot_enabled = false` turns network boot off and keeps the server and file name, so it can be turned back on in one step.
Setting `dhcp_boot_enabled = true` requires both `dhcp_boot_server` and `dhcp_boot_filename` in the configuration.
Omitting `dhcp_boot_enabled` keeps the controller value.

`domain_name` and the `dhcp_boot_*` attributes apply only to `corporate` networks.

## Schema

### Required

- `name` (String) — The name of the network.
- `purpose` (String) — The purpose of the network. One of: `corporate`, `vlan-only`.

### Optional

- `vlan_id` (Number) — The VLAN ID for the network. Must be between 2 and 4095.
- `subnet` (String) — The subnet for the network in CIDR notation (e.g., `192.168.33.0/24`).
- `network_group` (String) — The network group. Defaults to `LAN`.
- `dhcp_enabled` (Boolean) — Whether DHCP is enabled on this network. Defaults to `false`.
- `dhcp_start` (String) — The starting IP address for the DHCP pool. Computed by the API if not specified.
- `dhcp_stop` (String) — The ending IP address for the DHCP pool. Computed by the API if not specified.
- `dhcp_lease` (Number) — The DHCP lease time in seconds. Defaults to `86400` (24 hours).
- `dhcp_dns` (List of String) — List of DNS servers for DHCP clients. Maximum 4 servers. Set `dhcp_dns = []` to clear all custom DNS servers. If omitted, the controller value is retained.
- `internet_access_enabled` (Boolean) — Whether internet access is enabled on this network. Defaults to `true`.
- `domain_name` (String) — The domain name handed to DHCP clients. Set `domain_name = ""` to clear it. If omitted, the controller value is retained. Only valid for `corporate` networks.
- `dhcp_boot_enabled` (Boolean) — Whether DHCP network boot (PXE) is enabled. Setting `true` requires `dhcp_boot_server` and `dhcp_boot_filename`. Setting `false` keeps the boot server and file name on the controller. If omitted, the controller value is retained. Only valid for `corporate` networks.
- `dhcp_boot_server` (String) — The network boot server (`next-server`) handed to DHCP clients. Cannot be set to `""`, because the controller cannot clear it. If omitted, the controller value is retained. Only valid for `corporate` networks.
- `dhcp_boot_filename` (String) — The network boot file name handed to DHCP clients. Cannot be set to `""`, because the controller cannot clear it. If omitted, the controller value is retained. Only valid for `corporate` networks.
- `site` (String) — The site to associate the network with. Defaults to the provider site. Changing this forces a new resource.

### Read-Only

- `id` (String) — The ID of the network.

## Validation coverage

✅ Covered · ❌ Not covered · ◻️ Unavailable on this target · ⚠️ Conditional. See [validation coverage](../guides/validation-coverage.md) for definitions and limitations.

| Setting | Usage | Simulated | Hardware-in-the-loop |
| --- | --- | :---: | :---: |
| `name` | Create a named network | ✅ | ✅ |
| `purpose` | Set to `corporate` | ✅ | ✅ |
| `purpose` | Set to `vlan-only` | ✅ | ✅ |
| `vlan_id` | Assign a VLAN ID | ✅ | ✅ |
| `subnet` | Assign an IPv4 subnet | ✅ | ✅ |
| `network_group` | Set to `LAN` | ✅ | ✅ |
| `dhcp_enabled` | Set to `true` | ✅ | ✅ |
| `dhcp_enabled` | Set to `false` | ✅ | ✅ |
| `dhcp_start` | Set the pool start address | ✅ | ✅ |
| `dhcp_start` | Change the pool start address | ✅ | ✅ |
| `dhcp_stop` | Set the pool end address | ✅ | ✅ |
| `dhcp_stop` | Change the pool end address | ✅ | ✅ |
| `dhcp_lease` | Change the lease duration | ✅ | ✅ |
| `dhcp_dns` | Set the DNS server list | ✅ | ✅ |
| `dhcp_dns` | Replace the DNS server list | ✅ | ✅ |
| `dhcp_dns` | Shorten the list and clear removed servers | ✅ | ✅ |
| `dhcp_dns` | Clear all servers, refresh, and restore servers | ✅ | ✅ |
| `dhcp_dns` | Create with an explicitly empty list | ✅ | ✅ |
| `dhcp_dns` | Import with an explicitly empty list, apply, and refresh without replacement or drift | ✅ | ✅ |
| `domain_name` | Set, change, and import | ✅ | ✅ |
| `domain_name` | Omit and retain the controller value without drift | ✅ | ✅ |
| `domain_name` | Clear with `""`, refresh, import, and set again | ✅ | ✅ |
| `domain_name` | Create with `""` | ✅ | ✅ |
| `dhcp_boot_enabled` | Enable with a server and file name, and import | ✅ | ✅ |
| `dhcp_boot_server`, `dhcp_boot_filename` | Change while enabled | ✅ | ✅ |
| `dhcp_boot_enabled` | Disable and keep the server and file name, configured or omitted, with refresh and import | ✅ | ✅ |
| `dhcp_boot_enabled` | Enable again with the retained server and file name | ✅ | ✅ |
| `dhcp_boot_*` | Reject enabling without both values, empty values, and use on `vlan-only` networks at plan time | ✅ | ✅ |
| Unmanaged settings | Preserve mDNS, IGMP snooping, UPnP, and IPv6 RA preferred lifetime during updates | ✅ | ✅ |
| Unmanaged settings | Preserve a disabled network during updates | ❌ | ❌ |
| Unmanaged settings | Preserve IPv6 prefix delegation during updates | ◻️ | ❌ |
| `internet_access_enabled` | Set to `true` | ✅ | ✅ |
| `internet_access_enabled` | Set to `false` | ✅ | ✅ |

Network and DHCP configuration acceptance tests run against both controller targets.
Coverage includes toggling internet access off, on, and off again with controller readback; preserving unmanaged settings during DHCP changes; and shortening, clearing, and restoring DNS server lists.
Creating or importing a network with `dhcp_dns = []`, applying the configuration, and retaining a clean plan after refresh are also covered.
Domain name and network boot steps compare Terraform state with the values stored on the controller after each apply.
Disabled networks, UI edits between consecutive updates, and IPv6 prefix delegation have unit or HTTP-test coverage only.
The simulated controller rejects IPv6 prefix delegation configuration, so its preservation requires validation on suitable hardware.

Evidence: [network_resource_test.go](https://github.com/alexklibisz/terraform-provider-terrifi/blob/main/internal/provider/network_resource_test.go) and [network_domain_boot_test.go](https://github.com/alexklibisz/terraform-provider-terrifi/blob/main/internal/provider/network_domain_boot_test.go).

## Import

Networks can be imported using the network ID:

```shell
terraform import terrifi_network.iot <id>
```

To import a network from a non-default site, use the `site:id` format:

```shell
terraform import terrifi_network.iot <site>:<id>
```

You can also use the [Terrifi CLI](../index.md#cli) to generate import blocks for all networks automatically:

```shell
terrifi generate-imports terrifi_network
```
