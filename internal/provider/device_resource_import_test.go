package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/alexklibisz/terrifi/internal/generate"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// The first Read after ImportState must report the controller's settings, so a
// plan with the generate-imports configuration is empty and a real change shows
// the prior value instead of an addition (#265). Later Reads keep omitted
// optional settings null. Exercise the real ImportState and Read methods.
func TestDeviceImportReadsControllerSettings(t *testing.T) {
	const mac = "00:00:5e:00:53:10"
	brightness, volume := int64(80), int64(40)
	ht := int64(40)
	controller := unifi.Device{
		ID: "dev1", MAC: mac, Adopted: true, State: 1,
		Name: "Office AP", Model: "U6-LR", Type: "uap", IP: "192.0.2.10",
		LedOverride: "on", LedOverrideColor: "#0000ff", LedOverrideColorBrightness: &brightness,
		OutdoorModeOverride: "default", Locked: true,
		SnmpContact: "ops", SnmpLocation: "closet", Volume: &volume,
		// The controller keeps stale addressing after switching to DHCP.
		ConfigNetwork: &unifi.DeviceConfigNetwork{Type: "dhcp", IP: "192.0.2.10", Netmask: "255.255.255.0", Gateway: "192.0.2.1", DNS1: "192.0.2.53"},
		RadioTable:    []unifi.DeviceRadioTable{{Radio: "ng", Channel: "auto", TxPowerMode: "auto", Ht: &ht}},
	}
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			writes++
			http.Error(w, "unexpected write", http.StatusInternalServerError)
			return
		}
		if !strings.HasPrefix(req.URL.Path, "/proxy/network/api/s/default/stat/device") {
			http.NotFound(w, req)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]string{"rc": "ok"}, "data": []unifi.Device{controller}})
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, false)
	client.Site = "default"
	r := &deviceResource{client: client}
	var schemaResp resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)
	nullState := func() tfsdk.State {
		return tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), nil)}
	}
	read := func(t *testing.T, state tfsdk.State) deviceResourceModel {
		t.Helper()
		resp := resource.ReadResponse{State: state}
		r.Read(t.Context(), resource.ReadRequest{State: state}, &resp)
		require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
		var m deviceResourceModel
		require.False(t, resp.State.Get(t.Context(), &m).HasError())
		return m
	}
	stateOf := func(t *testing.T, m deviceResourceModel) tfsdk.State {
		t.Helper()
		state := tfsdk.State{Schema: schemaResp.Schema}
		require.False(t, state.Set(t.Context(), &m).HasError())
		return state
	}
	importAndRead := func(t *testing.T, id string) deviceResourceModel {
		t.Helper()
		importResp := resource.ImportStateResponse{State: nullState()}
		r.ImportState(t.Context(), resource.ImportStateRequest{ID: id}, &importResp)
		require.False(t, importResp.Diagnostics.HasError(), importResp.Diagnostics)
		return read(t, importResp.State)
	}
	// The configurable attributes generate-imports writes must be exactly the
	// non-null configurable attributes of the imported state.
	generatedKeys := func() []string {
		blocks := generate.DeviceBlocks([]unifi.Device{controller})
		require.Len(t, blocks, 1)
		var keys []string
		for _, a := range blocks[0].Attributes {
			keys = append(keys, a.Key)
		}
		slices.Sort(keys)
		return keys
	}
	assertImported := func(t *testing.T, m deviceResourceModel) {
		t.Helper()
		require.Equal(t, "dev1", m.ID.ValueString())
		require.Equal(t, "default", m.Site.ValueString())
		require.Equal(t, mac, m.MAC.ValueString())
		require.Equal(t, types.StringValue("Office AP"), m.Name)
		require.Equal(t, types.BoolValue(true), m.LedEnabled)
		require.Equal(t, types.StringValue("#0000ff"), m.LedColor)
		require.Equal(t, types.Int64Value(80), m.LedBrightness)
		require.Equal(t, types.StringValue("default"), m.OutdoorModeOverride)
		require.Equal(t, types.BoolValue(true), m.Locked)
		require.Equal(t, types.BoolValue(false), m.Disabled)
		require.Equal(t, types.StringValue("ops"), m.SnmpContact)
		require.Equal(t, types.StringValue("closet"), m.SnmpLocation)
		require.Equal(t, types.Int64Value(40), m.Volume)
		// DHCP renders as type only; stale addressing must not be imported.
		require.Equal(t, &deviceConfigNetworkModel{
			Type: types.StringValue("dhcp"), IP: types.StringNull(), Netmask: types.StringNull(),
			Gateway: types.StringNull(), DNS1: types.StringNull(), DNS2: types.StringNull(),
		}, m.ConfigNetwork)
		// generate-imports does not render radio blocks, so they stay unmanaged.
		require.Nil(t, m.Radio24)
		require.Nil(t, m.Radio5)
		require.Nil(t, m.Radio6)
		require.Equal(t, types.StringValue("uap"), m.Type)

		var stateKeys []string
		for key, set := range map[string]bool{
			"mac": true, "name": !m.Name.IsNull(), "led_enabled": !m.LedEnabled.IsNull(),
			"led_color": !m.LedColor.IsNull(), "led_brightness": !m.LedBrightness.IsNull(),
			"outdoor_mode_override": !m.OutdoorModeOverride.IsNull(),
			"locked":                m.Locked.ValueBool(), "disabled": m.Disabled.ValueBool(),
			"snmp_contact": !m.SnmpContact.IsNull(), "snmp_location": !m.SnmpLocation.IsNull(),
			"volume": !m.Volume.IsNull(), "config_network": m.ConfigNetwork != nil,
		} {
			if set {
				stateKeys = append(stateKeys, key)
			}
		}
		slices.Sort(stateKeys)
		require.Equal(t, generatedKeys(), stateKeys)
	}

	t.Run("first read after MAC import reports controller settings", func(t *testing.T) {
		assertImported(t, importAndRead(t, mac))
	})

	t.Run("first read after site-qualified import reports controller settings", func(t *testing.T) {
		assertImported(t, importAndRead(t, "default:"+strings.ToUpper(mac)))
	})

	t.Run("a refresh after import keeps the imported settings", func(t *testing.T) {
		m := importAndRead(t, mac)
		assertImported(t, read(t, stateOf(t, m)))
	})

	t.Run("an ordinary refresh keeps omitted settings null", func(t *testing.T) {
		// State after applying a MAC-only configuration.
		m := importAndRead(t, mac)
		m.Name, m.LedEnabled, m.LedColor, m.LedBrightness = types.StringNull(), types.BoolNull(), types.StringNull(), types.Int64Null()
		m.OutdoorModeOverride, m.SnmpContact, m.SnmpLocation, m.Volume = types.StringNull(), types.StringNull(), types.StringNull(), types.Int64Null()
		m.ConfigNetwork = nil
		refreshed := read(t, stateOf(t, m))
		require.Equal(t, m, refreshed)
	})

	t.Run("an ordinary refresh keeps configured radio settings", func(t *testing.T) {
		m := importAndRead(t, mac)
		m.Radio24 = &deviceRadioSettingsModel{
			Channel: types.StringValue("6"), ChannelWidth: types.Int64Null(), TransmitPower: types.StringNull(),
			TransmitPowerMode: types.StringNull(), MinRssiEnabled: types.BoolNull(), MinRssi: types.Int64Null(),
		}
		refreshed := read(t, stateOf(t, m))
		require.Equal(t, types.StringValue("auto"), refreshed.Radio24.Channel, "configured radio fields report drift")
		require.True(t, refreshed.Radio24.ChannelWidth.IsNull(), "omitted radio fields stay null")
	})

	require.Zero(t, writes, "import and read must not write to the controller")
}
