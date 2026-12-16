package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestAccNetwork_guestProbe is a temporary diagnostic: it asks the controller to
// create guest networks with several payload variants and logs the purpose the
// controller stores for each one.
func TestAccNetwork_guestProbe(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	preCheck(t)

	ctx := context.Background()
	client := testAccGetClientNoT()
	site := client.SiteOrDefault(types.StringNull())
	suffix := fmt.Sprintf("%d", time.Now().Unix()%100000)
	subnetPrefix := fmt.Sprintf("10.99.%d", time.Now().Unix()%200)

	base := func(name string) map[string]any {
		return map[string]any{
			"name":                    name,
			"purpose":                 "guest",
			"vlan":                    4000,
			"vlan_enabled":            true,
			"ip_subnet":               subnetPrefix + ".1/24",
			"dhcpd_enabled":           true,
			"dhcpd_start":             subnetPrefix + ".6",
			"dhcpd_stop":              subnetPrefix + ".254",
			"setting_preference":      "manual",
			"internet_access_enabled": true,
		}
	}

	with := func(m map[string]any, kv map[string]any) map[string]any {
		for k, v := range kv {
			m[k] = v
		}
		return m
	}

	variants := []struct {
		name string
		body map[string]any
	}{
		{"A-current", base("tfacc-probe-a-" + suffix)},
		{"B-networkgroup-LAN", with(base("tfacc-probe-b-"+suffix), map[string]any{"networkgroup": "LAN"})},
		{"C-networkgroup-guest", with(base("tfacc-probe-c-"+suffix), map[string]any{"networkgroup": "guest"})},
		{"D-minimal", map[string]any{
			"name":         "tfacc-probe-d-" + suffix,
			"purpose":      "guest",
			"vlan":         4003,
			"vlan_enabled": true,
		}},
		{"E-no-setting-preference", func() map[string]any {
			m := base("tfacc-probe-e-" + suffix)
			delete(m, "setting_preference")
			return m
		}()},
	}

	for _, v := range variants {
		var raw json.RawMessage
		err := client.Do(ctx, http.MethodPost, client.NetworkURL(site, ""), v.body, &raw)
		t.Logf("PROBE %s POST err=%v", v.name, err)
		if err != nil {
			t.Logf("PROBE %s body=%s", v.name, truncateForLog(raw))
			continue
		}

		var envelope struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil || len(envelope.Data) != 1 {
			t.Logf("PROBE %s unexpected envelope (err=%v) body=%s", v.name, err, truncateForLog(raw))
			continue
		}
		created := envelope.Data[0]
		id, _ := created["_id"].(string)
		t.Logf("PROBE %s response purpose=%v networkgroup=%v id=%v", v.name, created["purpose"], created["networkgroup"], id)

		if id == "" {
			continue
		}

		var stored struct {
			Data []map[string]any `json:"data"`
		}
		if err := client.Do(ctx, http.MethodGet, client.NetworkURL(site, id), nil, &stored); err != nil {
			t.Logf("PROBE %s GET err=%v", v.name, err)
		} else if len(stored.Data) == 1 {
			t.Logf("PROBE %s stored purpose=%v networkgroup=%v ip_subnet=%v", v.name,
				stored.Data[0]["purpose"], stored.Data[0]["networkgroup"], stored.Data[0]["ip_subnet"])
		}

		var del struct {
			Meta json.RawMessage `json:"meta"`
		}
		if err := client.Do(ctx, http.MethodDelete, client.NetworkURL(site, id), nil, &del); err != nil {
			t.Logf("PROBE %s DELETE err=%v", v.name, err)
		}
	}

	// F: the v2 endpoint, which the newer Network app uses directly.
	v2URL := fmt.Sprintf("%s%s/v2/api/site/%s/network", client.BaseURL, client.APIPath, site)
	v2Body := map[string]any{
		"name":                    "tfacc-probe-f-" + suffix,
		"purpose":                 "guest",
		"vlan":                    4005,
		"vlanEnabled":             true,
		"enabled":                 true,
		"ipSubnet":                subnetPrefix + ".1/24",
		"dhcpdEnabled":            true,
		"dhcpdStart":              subnetPrefix + ".6",
		"dhcpdStop":               subnetPrefix + ".254",
		"settingPreference":       "manual",
		"internetAccessEnabled":   true,
		"networkgroup":            "LAN",
		"gatewayType":             "default",
		"ipv4DhcpDns1":            "",
		"dhcpdGatewayEnabled":     true,
		"dhcpGuardEnabled":        false,
		"ipv6EnabledForGuest":     false,
		"igmpSnoopingEnabled":     true,
		"mdnsEnabled":             true,
		"upnpLanEnabled":          false,
		"dhcpdTimeOffsetEnabled":  false,
		"dhcpdDnsEnabled":         false,
		"dhcpRelayEnabled":        false,
		"ipv6RaEnabled":           false,
		"ipv6SettingPreference":   "auto",
		"lteLanEnabled":           false,
		"ipv6InterfaceType":       "none",
		"dhcpdWpadUrlEnabled":     false,
		"dhcpdBootEnabled":        false,
		"dhcpdNtpEnabled":         false,
		"dhcpdTftpServerEnabled":  false,
		"autoScaleEnabled":        false,
		"vlanEnabledForGuestOnly": false,
	}
	var raw2 json.RawMessage
	err2 := client.Do(ctx, http.MethodPost, v2URL, v2Body, &raw2)
	t.Logf("PROBE F-v2 POST err=%v body=%s", err2, truncateForLog(raw2))
}

func truncateForLog(raw json.RawMessage) string {
	s := string(raw)
	if len(s) > 1200 {
		return s[:1200] + "..."
	}
	return s
}
