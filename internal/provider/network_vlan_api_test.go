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
		{"createOmitted", nil}, {"createDisabled", map[string]any{"vlan_enabled": false}},
		{"falseKeep", map[string]any{"vlan_enabled": false, "vlan": "same"}},
		{"falseOne", map[string]any{"vlan_enabled": false, "vlan": 1}},
		{"falseEmpty", map[string]any{"vlan_enabled": false, "vlan": ""}},
		{"onlyNull", map[string]any{"vlan": nil}}, {"onlyZero", map[string]any{"vlan": 0}}, {"onlyOne", map[string]any{"vlan": 1}},
		{"onlyEmpty", map[string]any{"vlan": ""}}, {"bothNull", map[string]any{"vlan": nil, "vlan_enabled": nil}},
		{"partialFalse", map[string]any{"vlan_enabled": false}},
		{"control", map[string]any{"vlan_enabled": true, "vlan": "new"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "tfacc-net-" + randomSuffix()
			v := int64(randomVLAN())
			sub := fmt.Sprintf("10.%d.%d.1/24", v/256, v%256)
			creating := tc.name[:6] == "create"
			body := map[string]any{"name": name, "purpose": "corporate", "enabled": true, "networkgroup": "LAN", "ip_subnet": sub, "setting_preference": "manual"}
			if creating {
				for k, val := range tc.fields {
					body[k] = val
				}
			} else {
				body["vlan_enabled"] = true
				body["vlan"] = v
			}
			var created struct {
				Data []struct {
					ID   string `json:"_id"`
					Name string `json:"name"`
				}
			}
			if err := c.Do(ctx, "POST", c.NetworkURL(c.Site, ""), body, &created); err != nil {
				var he *unifi.HTTPError
				if creating && errors.As(err, &he) && he.StatusCode == 400 {
					t.Logf("VLANRESULT %s HTTP400", tc.name)
					return
				}
				t.Fatal("create failed")
			}
			if len(created.Data) != 1 {
				t.Fatal("no record")
			}
			n := created.Data[0]
			if n.ID == "" || n.Name != name {
				t.Fatal("identity mismatch")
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
			status := "accepted"
			next := int64(randomVLAN())
			for next == v {
				next = int64(randomVLAN())
			}
			if !creating {
				m := read()
				if fmt.Sprint(m["vlan"]) != fmt.Sprint(v) || m["vlan_enabled"] != true {
					t.Fatal("not tagged")
				}
				delete(m, "vlan")
				delete(m, "vlan_enabled")
				if tc.name == "partialFalse" {
					m = map[string]any{}
				}
				for k, val := range tc.fields {
					if val == "same" {
						val = v
					}
					if val == "new" {
						val = next
					}
					m[k] = val
				}
				var resp struct{ Meta json.RawMessage }

				if err := c.Do(ctx, "PUT", url, m, &resp); err != nil {
					var he *unifi.HTTPError
					if !errors.As(err, &he) {
						t.Fatal("transport error")
					}
					status = fmt.Sprintf("HTTP%d", he.StatusCode)
				} else if unifi.CheckV1Meta(resp.Meta) != nil {
					status = "rejected"
				}
			}
			got := read()
			tag := "other"
			switch fmt.Sprint(got["vlan"]) {
			case fmt.Sprint(next):
				tag = "new"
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
