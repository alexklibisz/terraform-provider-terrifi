package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
)

const (
	testDefaultLAN = "000000000000000000000b00"
	testVLANNet    = "000000000000000000000b02"
)

// fakePortsController serves one device's stat/device, rest/device, and
// rest/networkconf. With ignoreEmpty it behaves like UniFi Network 11: a PUT
// of port_overrides:[] returns ok but changes nothing, and an auto-only entry
// is stored expanded to the port's default record. autoKeepsName models a
// broken reset for checking verification.
type fakePortsController struct {
	t             *testing.T
	stored        string
	ignoreEmpty   bool
	autoKeepsName bool
	puts          []string
	networkReads  int
}

func (f *fakePortsController) serve() *httptest.Server {
	const mac = "00:00:5e:00:53:02"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/stat/device/"+mac):
			_, _ = io.WriteString(w, `{"meta":{"rc":"ok"},"data":[{"_id":"000000000000000000000c02","mac":"`+mac+
				`","model":"USMINI","port_overrides":`+f.stored+`,"port_table":[{"port_idx":1,"is_uplink":true},{"port_idx":4},{"port_idx":5}]}]}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/rest/networkconf"):
			f.networkReads++
			_, _ = io.WriteString(w, `{"meta":{"rc":"ok"},"data":[{"_id":"`+testVLANNet+`","purpose":"corporate","vlan_enabled":true},{"_id":"`+testDefaultLAN+`","purpose":"corporate"},{"_id":"wan","purpose":"wan"}]}`)
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/rest/device/000000000000000000000c02"):
			var body struct {
				Overrides []map[string]any `json:"port_overrides"`
			}
			b, _ := io.ReadAll(r.Body)
			require.NoError(f.t, json.Unmarshal(b, &body))
			sent, _ := json.Marshal(body.Overrides)
			f.puts = append(f.puts, string(sent))
			if len(body.Overrides) > 0 || !f.ignoreEmpty {
				var prior []map[string]any
				require.NoError(f.t, json.Unmarshal([]byte(f.stored), &prior))
				for _, e := range body.Overrides {
					if len(e) == 2 && e["setting_preference"] == "auto" {
						e["forward"], e["native_networkconf_id"] = "all", testDefaultLAN
						for _, p := range prior {
							if f.autoKeepsName && p["port_idx"] == e["port_idx"] && p["name"] != nil {
								e["name"] = p["name"]
							}
						}
					}
				}
				stored, _ := json.Marshal(body.Overrides)
				f.stored = string(stored)
			}
			_, _ = io.WriteString(w, `{"meta":{"rc":"ok"},"data":[]}`)
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	f.t.Cleanup(srv.Close)
	return srv
}

const testManagedPorts = `[{"port_idx":4,"name":"tfacc-inline","native_networkconf_id":"` + testVLANNet +
	`","tagged_vlan_mgmt":"block_all","forward":"native","excluded_networkconf_ids":[],"setting_preference":"manual"},{"port_idx":5,"name":"tfacc-second"}]`

// Network 11 ignores an empty port_overrides array, so removing the last
// managed overrides must fall back to an auto reset of one removed port.
func TestDevicePortsWrite_Network11IgnoresEmptyOverrides(t *testing.T) {
	f := &fakePortsController{t: t, stored: testManagedPorts, ignoreEmpty: true}
	r := &devicePortsResource{client: newTestClient(t, f.serve().URL, false)}
	_, err := r.write(t.Context(), "default", "00:00:5e:00:53:02", map[int64]*portWant{4: nil, 5: nil})
	require.NoError(t, err)
	require.Len(t, f.puts, 2)
	assert.JSONEq(t, `[]`, f.puts[0])
	assert.JSONEq(t, `[{"port_idx":4,"setting_preference":"auto"}]`, f.puts[1])
	assert.JSONEq(t, `[{"port_idx":4,"setting_preference":"auto","forward":"all","native_networkconf_id":"`+testDefaultLAN+`"}]`, f.stored)
}

// A controller that honours the empty array must never receive an auto write.
func TestDevicePortsWrite_EmptyOverridesClearedNoFallback(t *testing.T) {
	f := &fakePortsController{t: t, stored: testManagedPorts}
	r := &devicePortsResource{client: newTestClient(t, f.serve().URL, false)}
	_, err := r.write(t.Context(), "default", "00:00:5e:00:53:02", map[int64]*portWant{4: nil, 5: nil})
	require.NoError(t, err)
	assert.Equal(t, []string{`[]`}, f.puts)
	assert.JSONEq(t, `[]`, f.stored)
	assert.Zero(t, f.networkReads)
}

// The fallback is verified: a reset that keeps the old name is an error.
func TestDevicePortsWrite_Network11FallbackVerified(t *testing.T) {
	f := &fakePortsController{t: t, stored: testManagedPorts, ignoreEmpty: true, autoKeepsName: true}
	r := &devicePortsResource{client: newTestClient(t, f.serve().URL, false)}
	_, err := r.write(t.Context(), "default", "00:00:5e:00:53:02", map[int64]*portWant{4: nil, 5: nil})
	assert.ErrorContains(t, err, "port 4")
}

func TestResetRemovedPortOverrides(t *testing.T) {
	d := testPortsDevice(t, `[{"port_idx":1,"name":"uplink"},{"port_idx":4,"name":"a"},{"port_idx":5,"name":"b"}]`)
	removed := map[int64]*portWant{1: nil, 4: nil, 5: nil}
	got, err := resetRemovedPortOverrides(d, removed)
	require.NoError(t, err)
	b, _ := json.Marshal(got)
	assert.JSONEq(t, `[{"port_idx":4,"setting_preference":"auto"}]`, string(b), "lowest non-uplink removed port; uplink untouched")

	// An entry written concurrently by someone else keeps the array non-empty:
	// removed ports are just dropped and nothing is reset to auto.
	d = testPortsDevice(t, `[{"port_idx":4,"name":"a"},{"port_idx":7,"name":"other","poe_mode":"off"}]`)
	got, err = resetRemovedPortOverrides(d, removed)
	require.NoError(t, err)
	b, _ = json.Marshal(got)
	assert.JSONEq(t, `[{"port_idx":7,"name":"other","poe_mode":"off"}]`, string(b))

	// Only an uplink is left: refuse rather than write to it.
	d = testPortsDevice(t, `[{"port_idx":1,"name":"uplink"}]`)
	_, err = resetRemovedPortOverrides(d, map[int64]*portWant{1: nil})
	assert.ErrorContains(t, err, "uplink")
}

func TestIsDefaultPortOverride(t *testing.T) {
	for entry, want := range map[string]bool{
		`{"port_idx":4,"setting_preference":"auto","forward":"all","native_networkconf_id":"` + testDefaultLAN + `"}`:            true,
		`{"port_idx":4,"setting_preference":"auto"}`:                                                                             true,
		`{"port_idx":4,"setting_preference":"auto","forward":"all","native_networkconf_id":"` + testVLANNet + `"}`:               false,
		`{"port_idx":4,"setting_preference":"auto","forward":"all","native_networkconf_id":"` + testDefaultLAN + `","name":"x"}`: false,
		`{"port_idx":4,"setting_preference":"manual","forward":"all","native_networkconf_id":"` + testDefaultLAN + `"}`:          false,
		`{"port_idx":4,"setting_preference":"auto","forward":"native","native_networkconf_id":"` + testDefaultLAN + `"}`:         false,
		`{"port_idx":4,"setting_preference":"auto","portconf_id":"p"}`:                                                           false,
		`{"port_idx":4}`: false,
	} {
		assert.Equal(t, want, isDefaultPortOverride(overridesJSON(t, "["+entry+"]")[0], testDefaultLAN), entry)
	}
}

func testPortsDevice(t *testing.T, overrides string) *unifi.DevicePorts {
	t.Helper()
	d := &unifi.DevicePorts{PortOverrides: overridesJSON(t, overrides)}
	for _, idx := range []int64{1, 4, 5, 7} {
		d.PortTable = append(d.PortTable, unifi.DevicePort{PortIdx: idx, IsUplink: idx == 1})
	}
	return d
}
