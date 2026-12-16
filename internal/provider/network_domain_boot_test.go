package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

// corporateNetworkModel returns a corporate model with every domain and boot
// attribute null, so subtests set only what they exercise.
func corporateNetworkModel() *networkResourceModel {
	return &networkResourceModel{
		Purpose:          types.StringValue("corporate"),
		Name:             types.StringValue("n"),
		DomainName:       types.StringNull(),
		DHCPBootEnabled:  types.BoolNull(),
		DHCPBootServer:   types.StringNull(),
		DHCPBootFilename: types.StringNull(),
	}
}

func TestNetworkDomainAndBootModelToAPI(t *testing.T) {
	r := &networkResource{}
	ctx := context.Background()

	t.Run("set values are sent", func(t *testing.T) {
		m := corporateNetworkModel()
		m.DomainName = types.StringValue("lan.example")
		m.DHCPBootEnabled = types.BoolValue(true)
		m.DHCPBootServer = types.StringValue("192.0.2.10")
		m.DHCPBootFilename = types.StringValue("netboot.xyz.kpxe")

		net := r.modelToAPI(ctx, m)
		require.NotNil(t, net.DomainName)
		assert.Equal(t, "lan.example", *net.DomainName)
		require.NotNil(t, net.DHCPDBootEnabled)
		assert.True(t, *net.DHCPDBootEnabled)
		require.NotNil(t, net.DHCPDBootServer)
		assert.Equal(t, "192.0.2.10", *net.DHCPDBootServer)
		require.NotNil(t, net.DHCPDBootFilename)
		assert.Equal(t, "netboot.xyz.kpxe", *net.DHCPDBootFilename)
	})

	t.Run("explicit empty domain_name is sent as empty string", func(t *testing.T) {
		m := corporateNetworkModel()
		m.DomainName = types.StringValue("")
		net := r.modelToAPI(ctx, m)
		require.NotNil(t, net.DomainName)
		assert.Equal(t, "", *net.DomainName)
	})

	t.Run("null and unknown values are left out", func(t *testing.T) {
		m := corporateNetworkModel()
		m.DomainName = types.StringUnknown()
		m.DHCPBootEnabled = types.BoolUnknown()
		m.DHCPBootServer = types.StringUnknown()
		m.DHCPBootFilename = types.StringUnknown()
		net := r.modelToAPI(ctx, m)
		assert.Nil(t, net.DomainName)
		assert.Nil(t, net.DHCPDBootEnabled)
		assert.Nil(t, net.DHCPDBootServer)
		assert.Nil(t, net.DHCPDBootFilename)
	})

	t.Run("vlan-only never sends domain or boot fields", func(t *testing.T) {
		m := corporateNetworkModel()
		m.Purpose = types.StringValue("vlan-only")
		m.DomainName = types.StringValue("lan.example")
		m.DHCPBootEnabled = types.BoolValue(true)
		net := r.modelToAPI(ctx, m)
		assert.Nil(t, net.DomainName)
		assert.Nil(t, net.DHCPDBootEnabled)
	})
}

func TestNetworkDomainAndBootManagedFields(t *testing.T) {
	r := &networkResource{}
	ctx := context.Background()

	t.Run("set values are written", func(t *testing.T) {
		m := corporateNetworkModel()
		m.DomainName = types.StringValue("lan.example")
		m.DHCPBootEnabled = types.BoolValue(false)
		m.DHCPBootServer = types.StringValue("192.0.2.10")
		m.DHCPBootFilename = types.StringValue("netboot.xyz.kpxe")
		f := r.managedFields(ctx, m)
		assert.Equal(t, "lan.example", f["domain_name"])
		assert.Equal(t, false, f["dhcpd_boot_enabled"])
		assert.Equal(t, "192.0.2.10", f["dhcpd_boot_server"])
		assert.Equal(t, "netboot.xyz.kpxe", f["dhcpd_boot_filename"])
	})

	t.Run("explicit empty domain_name clears it", func(t *testing.T) {
		m := corporateNetworkModel()
		m.DomainName = types.StringValue("")
		f := r.managedFields(ctx, m)
		require.Contains(t, f, "domain_name")
		assert.Equal(t, "", f["domain_name"])
	})

	t.Run("null attributes keep the stored value", func(t *testing.T) {
		f := r.managedFields(ctx, corporateNetworkModel())
		for _, k := range []string{"domain_name", "dhcpd_boot_enabled", "dhcpd_boot_server", "dhcpd_boot_filename"} {
			assert.NotContains(t, f, k)
		}
	})

	t.Run("vlan-only leaves them out", func(t *testing.T) {
		m := corporateNetworkModel()
		m.Purpose = types.StringValue("vlan-only")
		m.DomainName = types.StringValue("lan.example")
		m.DHCPBootServer = types.StringValue("192.0.2.10")
		f := r.managedFields(ctx, m)
		assert.NotContains(t, f, "domain_name")
		assert.NotContains(t, f, "dhcpd_boot_server")
	})
}

func TestNetworkDomainAndBootAPIToModel(t *testing.T) {
	r := &networkResource{}
	ctx := context.Background()

	t.Run("stored values are read", func(t *testing.T) {
		var m networkResourceModel
		r.apiToModel(ctx, &unifi.Network{
			Purpose:           "corporate",
			DomainName:        strPtr("lan.example"),
			DHCPDBootEnabled:  boolPtr(false),
			DHCPDBootServer:   strPtr("192.0.2.10"),
			DHCPDBootFilename: strPtr("netboot.xyz.kpxe"),
		}, &m, "default")
		assert.Equal(t, types.StringValue("lan.example"), m.DomainName)
		assert.Equal(t, types.BoolValue(false), m.DHCPBootEnabled)
		assert.Equal(t, types.StringValue("192.0.2.10"), m.DHCPBootServer)
		assert.Equal(t, types.StringValue("netboot.xyz.kpxe"), m.DHCPBootFilename)
	})

	t.Run("absent values read as empty domain, boot disabled, no server or filename", func(t *testing.T) {
		for _, net := range []*unifi.Network{
			{Purpose: "corporate"},
			{Purpose: "corporate", DomainName: strPtr(""), DHCPDBootServer: strPtr(""), DHCPDBootFilename: strPtr("")},
		} {
			var m networkResourceModel
			r.apiToModel(ctx, net, &m, "default")
			assert.Equal(t, types.StringValue(""), m.DomainName, "domain_name = \"\" must survive refresh")
			assert.Equal(t, types.BoolValue(false), m.DHCPBootEnabled)
			assert.True(t, m.DHCPBootServer.IsNull())
			assert.True(t, m.DHCPBootFilename.IsNull())
		}
	})

	t.Run("vlan-only reads them as null", func(t *testing.T) {
		var m networkResourceModel
		r.apiToModel(ctx, &unifi.Network{Purpose: "vlan-only", DomainName: strPtr("lan.example"), DHCPDBootEnabled: boolPtr(true)}, &m, "default")
		assert.True(t, m.DomainName.IsNull())
		assert.True(t, m.DHCPBootEnabled.IsNull())
		assert.True(t, m.DHCPBootServer.IsNull())
		assert.True(t, m.DHCPBootFilename.IsNull())
	})
}

func TestValidateNetworkModel(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mutate  func(m *networkResourceModel)
		wantErr string
	}{
		{"nothing set", func(m *networkResourceModel) {}, ""},
		{"clear domain_name", func(m *networkResourceModel) { m.DomainName = types.StringValue("") }, ""},
		{"enable with server and filename", func(m *networkResourceModel) {
			m.DHCPBootEnabled = types.BoolValue(true)
			m.DHCPBootServer = types.StringValue("192.0.2.10")
			m.DHCPBootFilename = types.StringValue("pxelinux.0")
		}, ""},
		{"enable with unknown server and filename", func(m *networkResourceModel) {
			m.DHCPBootEnabled = types.BoolValue(true)
			m.DHCPBootServer = types.StringUnknown()
			m.DHCPBootFilename = types.StringUnknown()
		}, ""},
		{"disable without server or filename", func(m *networkResourceModel) { m.DHCPBootEnabled = types.BoolValue(false) }, ""},
		{"enable without filename", func(m *networkResourceModel) {
			m.DHCPBootEnabled = types.BoolValue(true)
			m.DHCPBootServer = types.StringValue("192.0.2.10")
		}, "dhcp_boot_filename"},
		{"enable without server", func(m *networkResourceModel) {
			m.DHCPBootEnabled = types.BoolValue(true)
			m.DHCPBootFilename = types.StringValue("pxelinux.0")
		}, "dhcp_boot_server"},
		{"empty server", func(m *networkResourceModel) { m.DHCPBootServer = types.StringValue("") }, "cannot be cleared"},
		{"empty filename", func(m *networkResourceModel) { m.DHCPBootFilename = types.StringValue("") }, "cannot be cleared"},
		{"vlan-only with domain_name", func(m *networkResourceModel) {
			m.Purpose = types.StringValue("vlan-only")
			m.DomainName = types.StringValue("lan.example")
		}, "corporate"},
		{"vlan-only with boot", func(m *networkResourceModel) {
			m.Purpose = types.StringValue("vlan-only")
			m.DHCPBootEnabled = types.BoolValue(false)
		}, "corporate"},
		// An unknown value can still resolve to null, so validation must defer
		// instead of rejecting the configuration: Terraform validates
		// configurations that read variables or resource attributes whose
		// values it does not know yet.
		{"vlan-only with unknown domain_name", func(m *networkResourceModel) {
			m.Purpose = types.StringValue("vlan-only")
			m.DomainName = types.StringUnknown()
		}, ""},
		{"vlan-only with unknown boot", func(m *networkResourceModel) {
			m.Purpose = types.StringValue("vlan-only")
			m.DHCPBootEnabled = types.BoolUnknown()
			m.DHCPBootServer = types.StringUnknown()
			m.DHCPBootFilename = types.StringUnknown()
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := corporateNetworkModel()
			tc.mutate(m)
			diags := validateNetworkModel(m)
			if tc.wantErr == "" {
				assert.False(t, diags.HasError(), "%v", diags)
				return
			}
			require.True(t, diags.HasError())
			var all string
			for _, d := range diags.Errors() {
				all += d.Summary() + " " + d.Detail() + "\n"
			}
			assert.Contains(t, all, tc.wantErr)
		})
	}
}

// A vlan-only network can reference a computed attribute that is unknown at
// plan time and only resolves to null later. ModifyPlan must keep those
// unknown values, because Terraform rejects a plan that replaces an unknown
// configuration value with a known one. Values whose configuration is null
// still lose the schema default or state placeholder.
func TestNetworkModifyPlanVLANOnlyUnknownValues(t *testing.T) {
	ctx := t.Context()
	r := &networkResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	for _, tc := range []struct {
		name   string
		config func(m *networkResourceModel)
		plan   func(m *networkResourceModel)
		check  func(t *testing.T, m networkResourceModel)
	}{
		{
			name: "unknown config is preserved",
			config: func(m *networkResourceModel) {
				m.Subnet = types.StringUnknown()
				m.DHCPEnabled = types.BoolUnknown()
				m.DHCPStart = types.StringUnknown()
				m.DHCPStop = types.StringUnknown()
				m.DHCPLease = types.Int64Unknown()
				m.DHCPDns = types.ListUnknown(types.StringType)
				m.DomainName = types.StringUnknown()
				m.DHCPBootEnabled = types.BoolUnknown()
				m.DHCPBootServer = types.StringUnknown()
				m.DHCPBootFilename = types.StringUnknown()
			},
			plan: func(m *networkResourceModel) {
				m.Subnet = types.StringUnknown()
				m.DHCPEnabled = types.BoolUnknown()
				m.DHCPStart = types.StringUnknown()
				m.DHCPStop = types.StringUnknown()
				m.DHCPLease = types.Int64Unknown()
				m.DHCPDns = types.ListUnknown(types.StringType)
				m.DomainName = types.StringUnknown()
				m.DHCPBootEnabled = types.BoolUnknown()
				m.DHCPBootServer = types.StringUnknown()
				m.DHCPBootFilename = types.StringUnknown()
			},
			check: func(t *testing.T, m networkResourceModel) {
				assert.True(t, m.Subnet.IsUnknown())
				assert.True(t, m.DHCPEnabled.IsUnknown())
				assert.True(t, m.DHCPStart.IsUnknown())
				assert.True(t, m.DHCPStop.IsUnknown())
				assert.True(t, m.DHCPLease.IsUnknown())
				assert.True(t, m.DHCPDns.IsUnknown())
				assert.True(t, m.DomainName.IsUnknown())
				assert.True(t, m.DHCPBootEnabled.IsUnknown())
				assert.True(t, m.DHCPBootServer.IsUnknown())
				assert.True(t, m.DHCPBootFilename.IsUnknown())
			},
		},
		{
			name:   "null config is cleared",
			config: func(m *networkResourceModel) {},
			plan: func(m *networkResourceModel) {
				m.Subnet = types.StringValue("192.0.2.0/24")
				m.DHCPEnabled = types.BoolValue(true)
				m.DHCPStart = types.StringValue("192.0.2.10")
				m.DHCPStop = types.StringValue("192.0.2.20")
				m.DHCPLease = types.Int64Value(86400)
				m.DHCPDns = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.53")})
				m.DomainName = types.StringValue("lan.example")
				m.DHCPBootEnabled = types.BoolValue(true)
				m.DHCPBootServer = types.StringValue("192.0.2.10")
				m.DHCPBootFilename = types.StringValue("pxelinux.0")
			},
			check: func(t *testing.T, m networkResourceModel) {
				assert.True(t, m.Subnet.IsNull())
				assert.Equal(t, types.BoolValue(false), m.DHCPEnabled)
				assert.True(t, m.DHCPStart.IsNull())
				assert.True(t, m.DHCPStop.IsNull())
				assert.True(t, m.DHCPLease.IsNull())
				assert.True(t, m.DHCPDns.IsNull())
				assert.True(t, m.DomainName.IsNull())
				assert.True(t, m.DHCPBootEnabled.IsNull())
				assert.True(t, m.DHCPBootServer.IsNull())
				assert.True(t, m.DHCPBootFilename.IsNull())
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			planModel := &networkResourceModel{
				ID:                    types.StringUnknown(),
				Site:                  types.StringValue("default"),
				Name:                  types.StringValue("n"),
				Purpose:               types.StringValue("vlan-only"),
				VLANId:                types.Int64Value(10),
				Subnet:                types.StringNull(),
				NetworkGroup:          types.StringValue("LAN"),
				DHCPEnabled:           types.BoolValue(false),
				DHCPStart:             types.StringNull(),
				DHCPStop:              types.StringNull(),
				DHCPLease:             types.Int64Value(86400),
				DHCPDns:               types.ListNull(types.StringType),
				InternetAccessEnabled: types.BoolValue(true),
				DomainName:            types.StringNull(),
				DHCPBootEnabled:       types.BoolNull(),
				DHCPBootServer:        types.StringNull(),
				DHCPBootFilename:      types.StringNull(),
			}
			tc.plan(planModel)
			plan := tfsdk.Plan{Schema: schemaResp.Schema}
			require.False(t, plan.Set(ctx, planModel).HasError())

			configModel := &networkResourceModel{
				ID:                    types.StringNull(),
				Site:                  types.StringNull(),
				Name:                  types.StringValue("n"),
				Purpose:               types.StringValue("vlan-only"),
				VLANId:                types.Int64Value(10),
				Subnet:                types.StringNull(),
				NetworkGroup:          types.StringNull(),
				DHCPEnabled:           types.BoolNull(),
				DHCPStart:             types.StringNull(),
				DHCPStop:              types.StringNull(),
				DHCPLease:             types.Int64Null(),
				DHCPDns:               types.ListNull(types.StringType),
				InternetAccessEnabled: types.BoolNull(),
				DomainName:            types.StringNull(),
				DHCPBootEnabled:       types.BoolNull(),
				DHCPBootServer:        types.StringNull(),
				DHCPBootFilename:      types.StringNull(),
			}
			tc.config(configModel)
			configState := tfsdk.State{Schema: schemaResp.Schema}
			require.False(t, configState.Set(ctx, configModel).HasError())
			config := tfsdk.Config{Schema: schemaResp.Schema, Raw: configState.Raw}

			resp := resource.ModifyPlanResponse{Plan: plan}
			r.ModifyPlan(ctx, resource.ModifyPlanRequest{Config: config, Plan: plan}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got networkResourceModel
			require.False(t, resp.Plan.Get(ctx, &got).HasError())
			tc.check(t, got)
		})
	}
}

// fakeNetworkController stores one network as raw JSON. A PUT merges its body
// into the stored network, like the controller, and rejects an empty boot
// server or filename with the controller's errors.
type fakeNetworkController struct {
	mu     sync.Mutex
	stored map[string]any
	puts   []map[string]any
}

func (f *fakeNetworkController) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasSuffix(req.URL.Path, "/rest/networkconf/"+f.stored["_id"].(string)) {
		http.NotFound(w, req)
		return
	}
	if req.Method == http.MethodPut {
		b, _ := io.ReadAll(req.Body)
		var body map[string]any
		if err := json.Unmarshal(b, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.puts = append(f.puts, body)
		for k, code := range map[string]string{"dhcpd_boot_server": "api.err.BootServerInvalid", "dhcpd_boot_filename": "api.err.InvalidPayload"} {
			if v, ok := body[k]; ok && v == "" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "error", "msg": code}, "data": []any{}})
				return
			}
		}
		for k, v := range body {
			f.stored[k] = v
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": []any{f.stored}})
}

// runNetworkUpdate runs terrifi_network's Update from state to plan against
// the fake controller and returns the resulting state.
func runNetworkUpdate(t *testing.T, fake *fakeNetworkController, state, plan networkResourceModel) networkResourceModel {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	r := &networkResource{client: newTestClient(t, srv.URL, false)}
	var schemaResp resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(t.Context(), &state).HasError())
	pl := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, pl.Set(t.Context(), &plan).HasError())
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(t.Context(), resource.UpdateRequest{
		State: st,
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: pl.Raw},
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got networkResourceModel
	require.False(t, resp.State.Get(t.Context(), &got).HasError())
	return got
}

func netbootNetworkState() networkResourceModel {
	return networkResourceModel{
		ID:                    types.StringValue("net-1"),
		Site:                  types.StringValue("default"),
		Name:                  types.StringValue("core"),
		Purpose:               types.StringValue("corporate"),
		NetworkGroup:          types.StringValue("LAN"),
		DHCPEnabled:           types.BoolValue(true),
		DHCPDns:               types.ListNull(types.StringType),
		InternetAccessEnabled: types.BoolValue(true),
		DomainName:            types.StringValue("lan.example"),
		DHCPBootEnabled:       types.BoolValue(true),
		DHCPBootServer:        types.StringValue("192.0.2.10"),
		DHCPBootFilename:      types.StringValue("netboot.xyz.kpxe"),
	}
}

func netbootStoredNetwork() map[string]any {
	return map[string]any{
		"_id": "net-1", "name": "core", "purpose": "corporate", "networkgroup": "LAN",
		"dhcpd_enabled": true, "internet_access_enabled": true, "mdns_enabled": true,
		"domain_name": "lan.example", "dhcpd_boot_enabled": true,
		"dhcpd_boot_server": "192.0.2.10", "dhcpd_boot_filename": "netboot.xyz.kpxe",
	}
}

// Clearing domain_name sends "" and reads back "", leaving boot and
// unmanaged settings alone.
func TestNetworkUpdate_clearDomainName(t *testing.T) {
	fake := &fakeNetworkController{stored: netbootStoredNetwork()}
	plan := netbootNetworkState()
	plan.DomainName = types.StringValue("")

	got := runNetworkUpdate(t, fake, netbootNetworkState(), plan)

	require.Len(t, fake.puts, 1)
	assert.Equal(t, "", fake.puts[0]["domain_name"])
	assert.Equal(t, "", fake.stored["domain_name"])
	assert.Equal(t, types.StringValue(""), got.DomainName)
	assert.Equal(t, types.BoolValue(true), got.DHCPBootEnabled)
	assert.Equal(t, true, fake.stored["mdns_enabled"])
}

// Disabling network boot while dropping the server and filename from the
// configuration keeps both on the controller rather than sending "" (which the
// controller rejects).
func TestNetworkUpdate_disableBootKeepsServerAndFilename(t *testing.T) {
	for name, omitted := range map[string]types.String{
		// UseStateForUnknown carries the prior value into the plan.
		"plan carries state":    types.StringValue("keep"),
		"plan is null":          types.StringNull(),
		"plan is still unknown": types.StringUnknown(),
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeNetworkController{stored: netbootStoredNetwork()}
			state := netbootNetworkState()
			plan := netbootNetworkState()
			plan.DHCPBootEnabled = types.BoolValue(false)
			if omitted.ValueString() != "keep" {
				plan.DHCPBootServer = omitted
				plan.DHCPBootFilename = omitted
			}

			got := runNetworkUpdate(t, fake, state, plan)

			require.Len(t, fake.puts, 1)
			assert.Equal(t, false, fake.puts[0]["dhcpd_boot_enabled"])
			assert.NotEqual(t, "", fake.puts[0]["dhcpd_boot_server"])
			assert.NotEqual(t, "", fake.puts[0]["dhcpd_boot_filename"])
			assert.Equal(t, types.BoolValue(false), got.DHCPBootEnabled)
			assert.Equal(t, types.StringValue("192.0.2.10"), got.DHCPBootServer)
			assert.Equal(t, types.StringValue("netboot.xyz.kpxe"), got.DHCPBootFilename)
			assert.Equal(t, types.StringValue("lan.example"), got.DomainName)
		})
	}
}

// Networks created before domain_name and network boot were managed have null
// values in state; an update that does not configure them keeps the stored
// values and records them.
func TestNetworkUpdate_upgradedStateKeepsDomainAndBoot(t *testing.T) {
	fake := &fakeNetworkController{stored: netbootStoredNetwork()}
	state := netbootNetworkState()
	state.DomainName = types.StringNull()
	state.DHCPBootEnabled = types.BoolNull()
	state.DHCPBootServer = types.StringNull()
	state.DHCPBootFilename = types.StringNull()
	plan := state
	plan.Name = types.StringValue("core-renamed")
	plan.DomainName = types.StringUnknown()
	plan.DHCPBootEnabled = types.BoolUnknown()
	plan.DHCPBootServer = types.StringUnknown()
	plan.DHCPBootFilename = types.StringUnknown()

	got := runNetworkUpdate(t, fake, state, plan)

	require.Len(t, fake.puts, 1)
	assert.Equal(t, "lan.example", fake.stored["domain_name"])
	assert.Equal(t, true, fake.stored["dhcpd_boot_enabled"])
	assert.Equal(t, types.StringValue("lan.example"), got.DomainName)
	assert.Equal(t, types.BoolValue(true), got.DHCPBootEnabled)
	assert.Equal(t, types.StringValue("192.0.2.10"), got.DHCPBootServer)
	assert.Equal(t, types.StringValue("netboot.xyz.kpxe"), got.DHCPBootFilename)
}

// ---------------------------------------------------------------------------
// Acceptance tests
// ---------------------------------------------------------------------------

// testAccNetworkCheckRaw compares stored controller fields. An absent string
// field counts as "" and an absent boolean as false.
func testAccNetworkCheckRaw(addr string, want map[string]any) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, _, _, n, err := testAccRawNetwork(s, addr)
		if err != nil {
			return err
		}
		for k, w := range want {
			got, ok := n[k]
			if !ok {
				switch w.(type) {
				case string:
					got = ""
				case bool:
					got = false
				}
			}
			if got != w {
				return fmt.Errorf("controller %s = %#v, want %#v", k, got, w)
			}
		}
		return nil
	}
}

// testAccNetworkDomainBootConfig renders a corporate network with extra
// attribute lines.
func testAccNetworkDomainBootConfig(name string, vlan int, extra string) string {
	return fmt.Sprintf(`
resource "terrifi_network" "test" {
  name         = %q
  purpose      = "corporate"
  vlan_id      = %d
  subnet       = "10.%d.%d.1/24"
  dhcp_enabled = true
  dhcp_start   = "10.%d.%d.6"
  dhcp_stop    = "10.%d.%d.254"
%s
}
`, name, vlan, vlan/256, vlan%256, vlan/256, vlan%256, vlan/256, vlan%256, extra)
}

// TestAccNetwork_domainName sets, changes, omits, clears, and restores the DHCP
// domain name, with refresh, plan, and import checks along the way.
func TestAccNetwork_domainName(t *testing.T) {
	name := "tfacc-domain-" + randomSuffix()
	vlan := randomVLAN()
	config := func(extra string) string { return testAccNetworkDomainBootConfig(name, vlan, extra) }
	const addr = "terrifi_network.test"

	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: config(`  domain_name = "tfacc.example"`),
				Check: tfresource.ComposeTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "domain_name", "tfacc.example"),
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": "tfacc.example"}),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				Config: config(`  domain_name = "other.example"`),
				Check: tfresource.ComposeTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "domain_name", "other.example"),
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": "other.example"}),
				),
			},
			// Omitting domain_name keeps the controller value, without drift.
			{
				Config: config(""),
				Check: tfresource.ComposeTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "domain_name", "other.example"),
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": "other.example"}),
				),
			},
			{Config: config(""), PlanOnly: true},
			// An explicit empty string clears it.
			{
				Config: config(`  domain_name = ""`),
				Check: tfresource.ComposeTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "domain_name", ""),
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": ""}),
				),
			},
			{RefreshState: true, Check: tfresource.TestCheckResourceAttr(addr, "domain_name", "")},
			{Config: config(`  domain_name = ""`), PlanOnly: true},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				Config: config(`  domain_name = "tfacc.example"`),
				Check: tfresource.ComposeTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "domain_name", "tfacc.example"),
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": "tfacc.example"}),
				),
			},
		},
	})
}

// TestAccNetwork_domainNameEmptyOnCreate creates a network with an explicitly
// empty domain name and an unrelated update keeps it empty.
func TestAccNetwork_domainNameEmptyOnCreate(t *testing.T) {
	name := "tfacc-domain-empty-" + randomSuffix()
	vlan := randomVLAN()
	const addr = "terrifi_network.test"
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: testAccNetworkDomainBootConfig(name, vlan, `  domain_name = ""`),
				Check: tfresource.ComposeTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "domain_name", ""),
					tfresource.TestCheckResourceAttr(addr, "dhcp_boot_enabled", "false"),
					tfresource.TestCheckNoResourceAttr(addr, "dhcp_boot_server"),
					tfresource.TestCheckNoResourceAttr(addr, "dhcp_boot_filename"),
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": "", "dhcpd_boot_enabled": false}),
				),
			},
			{Config: testAccNetworkDomainBootConfig(name, vlan, `  domain_name = ""`), PlanOnly: true},
			{
				Config: testAccNetworkDomainBootConfig(name+"-renamed", vlan, `  domain_name = ""`),
				Check:  testAccNetworkCheckRaw(addr, map[string]any{"name": name + "-renamed", "domain_name": ""}),
			},
		},
	})
}

// TestAccNetwork_networkBoot enables network boot, changes the server and
// filename, disables it while keeping both (configured and then omitted),
// enables it again, and checks import and refresh along the way.
func TestAccNetwork_networkBoot(t *testing.T) {
	name := "tfacc-pxe-" + randomSuffix()
	vlan := randomVLAN()
	config := func(extra string) string { return testAccNetworkDomainBootConfig(name, vlan, extra) }
	boot := func(enabled bool, server, file string) string {
		return fmt.Sprintf("  dhcp_boot_enabled  = %t\n  dhcp_boot_server   = %q\n  dhcp_boot_filename = %q", enabled, server, file)
	}
	const addr = "terrifi_network.test"
	checkBoot := func(enabled bool, server, file string) tfresource.TestCheckFunc {
		return tfresource.ComposeTestCheckFunc(
			tfresource.TestCheckResourceAttr(addr, "dhcp_boot_enabled", fmt.Sprint(enabled)),
			tfresource.TestCheckResourceAttr(addr, "dhcp_boot_server", server),
			tfresource.TestCheckResourceAttr(addr, "dhcp_boot_filename", file),
			testAccNetworkCheckRaw(addr, map[string]any{
				"dhcpd_boot_enabled":  enabled,
				"dhcpd_boot_server":   server,
				"dhcpd_boot_filename": file,
			}),
		)
	}

	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: config(boot(true, "192.0.2.10", "netboot.xyz.kpxe") + "\n  domain_name = \"tfacc.example\""),
				Check: tfresource.ComposeTestCheckFunc(
					checkBoot(true, "192.0.2.10", "netboot.xyz.kpxe"),
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": "tfacc.example"}),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				Config: config(boot(true, "192.0.2.20", "pxelinux.0")),
				Check: tfresource.ComposeTestCheckFunc(
					checkBoot(true, "192.0.2.20", "pxelinux.0"),
					// domain_name was omitted, so the controller value is kept.
					testAccNetworkCheckRaw(addr, map[string]any{"domain_name": "tfacc.example"}),
				),
			},
			// Disable with server and filename still configured.
			{Config: config(boot(false, "192.0.2.20", "pxelinux.0")), Check: checkBoot(false, "192.0.2.20", "pxelinux.0")},
			// Disable with server and filename omitted: the controller keeps them.
			{Config: config("  dhcp_boot_enabled = false"), Check: checkBoot(false, "192.0.2.20", "pxelinux.0")},
			{RefreshState: true, Check: checkBoot(false, "192.0.2.20", "pxelinux.0")},
			{Config: config("  dhcp_boot_enabled = false"), PlanOnly: true},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			// Omitting every boot attribute keeps the controller values too.
			{Config: config(""), PlanOnly: true},
			{Config: config(""), Check: checkBoot(false, "192.0.2.20", "pxelinux.0")},
			// Enable again in one step.
			{Config: config(boot(true, "192.0.2.20", "pxelinux.0")), Check: checkBoot(true, "192.0.2.20", "pxelinux.0")},
			{Config: config(boot(true, "192.0.2.20", "pxelinux.0")), PlanOnly: true},
		},
	})
}

// TestAccNetwork_networkBootValidation rejects configurations the controller
// would refuse, at plan time.
func TestAccNetwork_networkBootValidation(t *testing.T) {
	name := "tfacc-pxe-invalid-" + randomSuffix()
	vlan := randomVLAN()
	config := func(extra string) string { return testAccNetworkDomainBootConfig(name, vlan, extra) }
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      config("  dhcp_boot_enabled = true\n  dhcp_boot_server = \"192.0.2.10\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("`dhcp_boot_filename` is required when `dhcp_boot_enabled` is true"),
			},
			{
				Config:      config("  dhcp_boot_enabled = true\n  dhcp_boot_filename = \"pxelinux.0\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("`dhcp_boot_server` is required when `dhcp_boot_enabled` is true"),
			},
			{
				Config:      config("  dhcp_boot_server = \"\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("`dhcp_boot_server` cannot be cleared"),
			},
			{
				Config:      config("  dhcp_boot_enabled = false\n  dhcp_boot_server = \"\"\n  dhcp_boot_filename = \"\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("`dhcp_boot_filename` cannot be cleared"),
			},
			{
				Config: fmt.Sprintf(`
resource "terrifi_network" "test" {
  name        = %q
  purpose     = "vlan-only"
  vlan_id     = %d
  domain_name = "tfacc.example"
}
`, name, vlan),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("`domain_name` is only valid for `corporate` networks"),
			},
		},
	})
}
