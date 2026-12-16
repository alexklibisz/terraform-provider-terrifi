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

// TestAccNetwork_guestProbe is a temporary diagnostic: it lists the networks the
// controller already stores, then tries the endpoint variants that could create a
// guest network, logging what each one does.
func TestAccNetwork_guestProbe(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	preCheck(t)

	ctx := context.Background()
	client := testAccGetClientNoT()
	site := client.SiteOrDefault(types.StringNull())
	suffix := fmt.Sprintf("%d", time.Now().Unix()%100000)
	prefix := fmt.Sprintf("10.98.%d", time.Now().Unix()%200)

	// 1: what is already stored, and do any guest networks exist?
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := client.Do(ctx, http.MethodGet, client.NetworkURL(site, ""), nil, &list); err != nil {
		t.Logf("PROBE list err=%v", err)
	} else {
		for _, n := range list.Data {
			t.Logf("PROBE existing name=%v purpose=%v networkgroup=%v", n["name"], n["purpose"], n["networkgroup"])
		}
	}

	guest := map[string]any{
		"name":                    "tfacc-probe-g-" + suffix,
		"purpose":                 "guest",
		"vlan":                    4100,
		"vlan_enabled":            true,
		"ip_subnet":               prefix + ".1/24",
		"dhcpd_enabled":           true,
		"dhcpd_start":             prefix + ".6",
		"dhcpd_stop":              prefix + ".254",
		"setting_preference":      "manual",
		"internet_access_enabled": true,
	}

	// 2: alternate endpoints that might accept a guest purpose.
	for _, path := range []string{
		fmt.Sprintf("%s%s/v2/api/site/%s/networkconf", client.BaseURL, client.APIPath, site),
		fmt.Sprintf("%s%s/v2/api/site/%s/network", client.BaseURL, client.APIPath, site),
	} {
		var raw json.RawMessage
		err := client.Do(ctx, http.MethodPost, path, guest, &raw)
		t.Logf("PROBE POST %s err=%v body=%s", path, err, truncateForLog(raw))

		var envelope struct {
			Data []map[string]any `json:"data"`
		}
		if err == nil && json.Unmarshal(raw, &envelope) == nil && len(envelope.Data) == 1 {
			id, _ := envelope.Data[0]["_id"].(string)
			t.Logf("PROBE POST %s stored purpose=%v id=%v", path, envelope.Data[0]["purpose"], id)
			if id != "" {
				var del struct {
					Meta json.RawMessage `json:"meta"`
				}
				if err := client.Do(ctx, http.MethodDelete, client.NetworkURL(site, id), nil, &del); err != nil {
					t.Logf("PROBE cleanup %s err=%v", id, err)
				}
			}
		}
	}
}

func truncateForLog(raw json.RawMessage) string {
	s := string(raw)
	if len(s) > 1200 {
		return s[:1200] + "..."
	}
	return s
}
