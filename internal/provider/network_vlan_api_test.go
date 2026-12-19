package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
)

func TestAccNetwork_VLANWire(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" || os.Getenv("TERRIFI_ACC_TARGET") != "hardware" {
		t.Skip()
	}
	preCheck(t)
	ctx := context.Background()
	c := testAccRawClient(t)
	for _, tc := range []struct {
		name   string
		fields map[string]any
	}{
		{"omit", nil}, {"disabled", map[string]any{"vlan_enabled": false}}, {"null", map[string]any{"vlan_enabled": false, "vlan": nil}}, {"zero", map[string]any{"vlan_enabled": false, "vlan": 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "tfacc-net-" + randomSuffix()
			v := int64(randomVLAN())
			sub := fmt.Sprintf("10.%d.%d.1/24", v/256, v%256)
			manual, group := "manual", "LAN"
			n, err := c.CreateNetwork(ctx, c.Site, &unifi.Network{Name: &name, Purpose: "corporate", VLANEnabled: true, VLAN: &v, Enabled: true, NetworkGroup: &group, IPSubnet: &sub, SettingPreference: &manual})
			if err != nil || n == nil || n.ID == "" || n.Name == nil || *n.Name != name {
				t.Fatal("create failed")
			}
			defer func() {
				if c.DeleteNetwork(ctx, c.Site, n.ID, name) != nil {
					t.Error("delete failed")
				}
			}()
			url := c.NetworkURL(c.Site, n.ID)
			read := func() map[string]any {
				var r struct{ Data []map[string]any }
				if testAccRawClient(t).Do(ctx, "GET", url, nil, &r) != nil || len(r.Data) != 1 || r.Data[0]["name"] != name || r.Data[0]["_id"] != n.ID {
					t.Fatal("read failed")
				}
				return r.Data[0]
			}
			m := read()
			if fmt.Sprint(m["vlan"]) != fmt.Sprint(v) || m["vlan_enabled"] != true {
				t.Fatal("not tagged")
			}
			delete(m, "vlan")
			delete(m, "vlan_enabled")
			for k, val := range tc.fields {
				m[k] = val
			}
			var resp struct{ Meta json.RawMessage }
			status := "accepted"
			if err := c.Do(ctx, "PUT", url, m, &resp); err != nil {
				var he *unifi.HTTPError
				if !errors.As(err, &he) {
					t.Fatal("transport error")
				}
				status = fmt.Sprintf("HTTP%d", he.StatusCode)
			} else if unifi.CheckV1Meta(resp.Meta) != nil {
				status = "rejected"
			}
			got := read()
			tag := "other"
			switch fmt.Sprint(got["vlan"]) {
			case fmt.Sprint(v):
				tag = "original"
			case "0":
				tag = "zero"
			case "<nil>":
				tag = "absent"
			case "1":
				tag = "one"
			}
			enabled, _ := got["vlan_enabled"].(bool)
			_, present := got["vlan_enabled"]
			t.Logf("VLANRESULT %s %s present=%t enabled=%t tag=%s", tc.name, status, present, enabled, tag)
		})
	}
}
