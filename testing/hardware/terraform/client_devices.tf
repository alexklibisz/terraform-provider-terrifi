import {
  to = terrifi_client_device.proxmox
  id = "69a3d685ab7d119515e69f73"
}

resource "terrifi_client_device" "proxmox" {
  mac  = "7c:83:34:b8:ae:be"
  name = "terrifi-proxmox"
  note = "Proxmox host for the HIL virtual machines"
}

import {
  to = terrifi_client_device.unifi_os_server
  id = "69a3d685ab7d119515e69f74"
}

resource "terrifi_client_device" "unifi_os_server" {
  mac        = "bc:24:11:e5:77:9f"
  name       = "unifi-os-server"
  note       = "UniFi OS Server VM that runs the HIL controller"
  fixed_ip   = "192.168.1.3"
  network_id = terrifi_network.default.id
}

import {
  to = terrifi_client_device.gh_runner
  id = "6acbbda49b1a52571042cafb"
}

resource "terrifi_client_device" "gh_runner" {
  mac        = "bc:24:11:70:ec:fe"
  name       = "terrifi-gh-runner"
  note       = "Self-hosted GitHub Actions runner VM for HIL CI"
  fixed_ip   = "192.168.1.5"
  network_id = terrifi_network.default.id
}

resource "terrifi_client_device" "logs" {
  mac        = "bc:24:11:69:be:92"
  name       = "terrifi-logs"
  note       = "VictoriaLogs VM that collects the HIL lab's logs"
  fixed_ip   = "192.168.1.10"
  network_id = terrifi_network.default.id
}
