package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/alexklibisz/terraform-provider-terrifi/unifi"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wlanAdvancedSettingKeys maps each advanced WLAN attribute to its wlanconf key.
var wlanAdvancedSettingKeys = map[string]string{
	"l2_isolation":      "l2_isolation",
	"multicast_enhance": "mcastenhance_enabled",
	"proxy_arp":         "proxy_arp",
	"bss_transition":    "bss_transition",
	"uapsd":             "uapsd_enabled",
	"fast_roaming":      "fast_roaming_enabled",
}

func wlanSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp fwresource.SchemaResponse
	(&wlanResource{}).Schema(t.Context(), fwresource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func TestWLANSchemaAdvancedSettings(t *testing.T) {
	s := wlanSchema(t)
	require.False(t, s.ValidateImplementation(t.Context()).HasError())
	for name := range wlanAdvancedSettingKeys {
		t.Run(name, func(t *testing.T) {
			a, ok := s.Attributes[name].(schema.BoolAttribute)
			require.True(t, ok, "%s must be a bool attribute", name)
			assert.True(t, a.Optional)
			assert.True(t, a.Computed)
			assert.Nil(t, a.Default, "the controller chooses the value when omitted")
			assert.Len(t, a.PlanModifiers, 1, "omitting the attribute keeps the prior value")
			assert.NotEmpty(t, a.MarkdownDescription)
		})
	}
}

func TestWLANAdvancedSettingsModelToAPI(t *testing.T) {
	r := &wlanResource{}

	t.Run("unknown and null settings are not sent", func(t *testing.T) {
		m := wlanResourceModel{
			Name:             types.StringValue("w"),
			L2Isolation:      types.BoolUnknown(),
			MulticastEnhance: types.BoolNull(),
			ProxyARP:         types.BoolUnknown(),
			BSSTransition:    types.BoolNull(),
			UAPSD:            types.BoolUnknown(),
			FastRoaming:      types.BoolNull(),
		}
		w := r.modelToAPI(&m)
		assert.Nil(t, w.L2Isolation)
		assert.Nil(t, w.MulticastEnhanceEnabled)
		assert.Nil(t, w.ProxyArp)
		assert.Nil(t, w.BssTransition)
		assert.Nil(t, w.UapsdEnabled)
		assert.Nil(t, w.FastRoamingEnabled)
	})

	t.Run("known settings are sent, including false", func(t *testing.T) {
		m := wlanResourceModel{
			Name:             types.StringValue("w"),
			L2Isolation:      types.BoolValue(true),
			MulticastEnhance: types.BoolValue(false),
			ProxyARP:         types.BoolValue(true),
			BSSTransition:    types.BoolValue(false),
			UAPSD:            types.BoolValue(true),
			FastRoaming:      types.BoolValue(false),
		}
		w := r.modelToAPI(&m)
		assert.Equal(t, unifi.BoolPtr(true), w.L2Isolation)
		assert.Equal(t, unifi.BoolPtr(false), w.MulticastEnhanceEnabled)
		assert.Equal(t, unifi.BoolPtr(true), w.ProxyArp)
		assert.Equal(t, unifi.BoolPtr(false), w.BssTransition)
		assert.Equal(t, unifi.BoolPtr(true), w.UapsdEnabled)
		assert.Equal(t, unifi.BoolPtr(false), w.FastRoamingEnabled)
	})
}

func TestWLANAdvancedSettingsAPIToModel(t *testing.T) {
	r := &wlanResource{}

	t.Run("controller values", func(t *testing.T) {
		var m wlanResourceModel
		r.apiToModel(&unifi.WLAN{
			L2Isolation:             unifi.BoolPtr(true),
			MulticastEnhanceEnabled: unifi.BoolPtr(false),
			ProxyArp:                unifi.BoolPtr(true),
			BssTransition:           unifi.BoolPtr(false),
			UapsdEnabled:            unifi.BoolPtr(true),
			FastRoamingEnabled:      unifi.BoolPtr(false),
		}, &m, "default")
		assert.Equal(t, types.BoolValue(true), m.L2Isolation)
		assert.Equal(t, types.BoolValue(false), m.MulticastEnhance)
		assert.Equal(t, types.BoolValue(true), m.ProxyARP)
		assert.Equal(t, types.BoolValue(false), m.BSSTransition)
		assert.Equal(t, types.BoolValue(true), m.UAPSD)
		assert.Equal(t, types.BoolValue(false), m.FastRoaming)
	})

	t.Run("settings the controller does not return read as false", func(t *testing.T) {
		var m wlanResourceModel
		r.apiToModel(&unifi.WLAN{}, &m, "default")
		assert.Equal(t, types.BoolValue(false), m.L2Isolation)
		assert.Equal(t, types.BoolValue(false), m.MulticastEnhance)
		assert.Equal(t, types.BoolValue(false), m.ProxyARP)
		assert.Equal(t, types.BoolValue(false), m.BSSTransition)
		assert.Equal(t, types.BoolValue(false), m.UAPSD)
		assert.Equal(t, types.BoolValue(false), m.FastRoaming)
	})
}

func TestWLANAdvancedSettingsApplyPlanToState(t *testing.T) {
	r := &wlanResource{}
	state := wlanResourceModel{
		L2Isolation:      types.BoolValue(false),
		MulticastEnhance: types.BoolValue(true),
		ProxyARP:         types.BoolValue(false),
		BSSTransition:    types.BoolValue(true),
		UAPSD:            types.BoolValue(false),
		FastRoaming:      types.BoolValue(true),
	}
	plan := wlanResourceModel{
		L2Isolation:      types.BoolValue(true),
		MulticastEnhance: types.BoolUnknown(),
		ProxyARP:         types.BoolValue(true),
		BSSTransition:    types.BoolNull(),
		UAPSD:            types.BoolValue(true),
		FastRoaming:      types.BoolValue(false),
	}
	r.applyPlanToState(&plan, &state)
	assert.Equal(t, types.BoolValue(true), state.L2Isolation)
	assert.Equal(t, types.BoolValue(true), state.MulticastEnhance, "unknown keeps state")
	assert.Equal(t, types.BoolValue(true), state.ProxyARP)
	assert.Equal(t, types.BoolValue(true), state.BSSTransition, "null keeps state")
	assert.Equal(t, types.BoolValue(true), state.UAPSD)
	assert.Equal(t, types.BoolValue(false), state.FastRoaming)
}

// ---------------------------------------------------------------------------
// Resource lifecycle against a fake controller
// ---------------------------------------------------------------------------

// fakeWLANController is a minimal in-memory wlanconf endpoint with the group
// lookups that WLAN creation needs. Like the real controller, PUT merges into
// the stored object. The values it fills in for omitted settings are arbitrary
// test values, not a claim about real controller defaults.
type fakeWLANController struct {
	mu       sync.Mutex
	wlans    map[string]map[string]any
	defaults map[string]any
	nextID   int
	requests []fakeRequest
}

func newFakeWLANController(t *testing.T, defaults map[string]any) (*fakeWLANController, *wlanResource) {
	t.Helper()
	f := &fakeWLANController{wlans: map[string]map[string]any{}, defaults: defaults}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	// A bare import id carries no site, so the client's default site is used,
	// as it is in the provider.
	client := newTestClient(t, srv.URL, false)
	client.Site = "default"
	return f, &wlanResource{client: client}
}

func (f *fakeWLANController) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	reply := func(data ...any) {
		if data == nil {
			data = []any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": data})
	}

	switch r.URL.Path {
	case "/proxy/network/api/s/default/rest/wlangroup":
		reply(map[string]any{"_id": "wlangroup-1", "name": "Default"})
		return
	case "/proxy/network/api/s/default/rest/usergroup":
		reply(map[string]any{"_id": "usergroup-1", "name": "Default"})
		return
	case "/proxy/network/v2/api/site/default/apgroups":
		_ = json.NewEncoder(w).Encode([]any{map[string]any{"_id": "apgroup-1", "name": "All APs"}})
		return
	}

	const prefix = "/proxy/network/api/s/default/rest/wlanconf"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	id := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, prefix), "/")

	var body, recorded map[string]any
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		_ = json.Unmarshal(b, &body)
		_ = json.Unmarshal(b, &recorded)
	}
	f.requests = append(f.requests, fakeRequest{Method: r.Method, Path: r.URL.Path, Body: recorded})

	switch {
	case r.Method == http.MethodPost && id == "":
		f.nextID++
		newID := fmt.Sprintf("%024d", f.nextID)
		body["_id"] = newID
		for k, v := range f.defaults {
			if _, ok := body[k]; !ok {
				body[k] = v
			}
		}
		body["controller_future_setting"] = "keep"
		f.wlans[newID] = body
		reply(body)
	case r.Method == http.MethodGet && id != "":
		wlan, ok := f.wlans[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		reply(wlan)
	case r.Method == http.MethodPut && id != "":
		if _, ok := f.wlans[id]; !ok {
			http.NotFound(w, r)
			return
		}
		for k, v := range body {
			f.wlans[id][k] = v
		}
		reply(f.wlans[id])
	default:
		http.Error(w, "unexpected request", http.StatusBadRequest)
	}
}

func (f *fakeWLANController) lastRequest(t *testing.T, method string) fakeRequest {
	t.Helper()
	for i := len(f.requests) - 1; i >= 0; i-- {
		if f.requests[i].Method == method {
			return f.requests[i]
		}
	}
	t.Fatalf("no %s request recorded", method)
	return fakeRequest{}
}

// wlanPlanModel returns a WLAN plan as Terraform would build it from a minimal
// configuration: attributes with static defaults are set, and computed
// attributes without one are unknown.
func wlanPlanModel(name string) wlanResourceModel {
	return wlanResourceModel{
		ID:                      types.StringUnknown(),
		Site:                    types.StringValue("default"),
		Name:                    types.StringValue(name),
		Enabled:                 types.BoolValue(true),
		Passphrase:              types.StringValue("testpassword123"),
		NetworkID:               types.StringValue("net-1"),
		WifiBand:                types.StringValue("both"),
		Security:                types.StringValue("wpapsk"),
		HideSSID:                types.BoolValue(false),
		WPAMode:                 types.StringValue("wpa2"),
		WPA3Support:             types.BoolValue(false),
		WPA3Transition:          types.BoolValue(false),
		Application:             types.StringValue("standard"),
		OptimizeIoTConnectivity: types.BoolValue(false),
		L2Isolation:             types.BoolUnknown(),
		MulticastEnhance:        types.BoolUnknown(),
		ProxyARP:                types.BoolUnknown(),
		BSSTransition:           types.BoolUnknown(),
		UAPSD:                   types.BoolUnknown(),
		FastRoaming:             types.BoolUnknown(),
	}
}

func runWLANCreate(t *testing.T, r *wlanResource, plan wlanResourceModel) wlanResourceModel {
	t.Helper()
	s := wlanSchema(t)
	raw := tfsdk.State{Schema: s}
	require.False(t, raw.Set(t.Context(), &plan).HasError())
	resp := fwresource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(t.Context(), fwresource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raw.Raw}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got wlanResourceModel
	require.False(t, resp.State.Get(t.Context(), &got).HasError())
	return got
}

func runWLANUpdate(t *testing.T, r *wlanResource, prior, plan wlanResourceModel) wlanResourceModel {
	t.Helper()
	s := wlanSchema(t)
	priorRaw := tfsdk.State{Schema: s}
	require.False(t, priorRaw.Set(t.Context(), &prior).HasError())
	planRaw := tfsdk.State{Schema: s}
	require.False(t, planRaw.Set(t.Context(), &plan).HasError())
	resp := fwresource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: priorRaw.Raw}}
	r.Update(t.Context(), fwresource.UpdateRequest{
		State: priorRaw,
		Plan:  tfsdk.Plan{Schema: s, Raw: planRaw.Raw},
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got wlanResourceModel
	require.False(t, resp.State.Get(t.Context(), &got).HasError())
	return got
}

// runWLANImport imports the WLAN by ID and refreshes it, as terraform import does.
func runWLANImport(t *testing.T, r *wlanResource, importID string) wlanResourceModel {
	t.Helper()
	s := wlanSchema(t)
	empty := tfsdk.State{Schema: s}
	require.False(t, empty.Set(t.Context(), &wlanResourceModel{}).HasError())
	importResp := fwresource.ImportStateResponse{State: empty}
	r.ImportState(t.Context(), fwresource.ImportStateRequest{ID: importID}, &importResp)
	require.False(t, importResp.Diagnostics.HasError(), "%v", importResp.Diagnostics)
	readResp := fwresource.ReadResponse{State: importResp.State}
	r.Read(t.Context(), fwresource.ReadRequest{State: importResp.State}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
	var got wlanResourceModel
	require.False(t, readResp.State.Get(t.Context(), &got).HasError(), "%v", readResp.Diagnostics)
	return got
}

func TestWLANResourceAdvancedSettings_OmittedUsesControllerValues(t *testing.T) {
	controllerValues := map[string]any{
		"l2_isolation": false, "mcastenhance_enabled": false, "proxy_arp": false,
		"bss_transition": true, "uapsd_enabled": false, "fast_roaming_enabled": false,
	}
	fake, r := newFakeWLANController(t, controllerValues)

	got := runWLANCreate(t, r, wlanPlanModel("omitted"))

	post := fake.lastRequest(t, http.MethodPost)
	for _, key := range wlanAdvancedSettingKeys {
		assert.NotContains(t, post.Body, key, "omitted settings are left to the controller")
	}
	assert.Equal(t, types.BoolValue(false), got.L2Isolation)
	assert.Equal(t, types.BoolValue(false), got.MulticastEnhance)
	assert.Equal(t, types.BoolValue(false), got.ProxyARP)
	assert.Equal(t, types.BoolValue(true), got.BSSTransition)
	assert.Equal(t, types.BoolValue(false), got.UAPSD)
	assert.Equal(t, types.BoolValue(false), got.FastRoaming)
}

func TestWLANResourceAdvancedSettings_Lifecycle(t *testing.T) {
	fake, r := newFakeWLANController(t, map[string]any{})

	// Create with every setting enabled.
	plan := wlanPlanModel("lifecycle")
	plan.L2Isolation = types.BoolValue(true)
	plan.MulticastEnhance = types.BoolValue(true)
	plan.ProxyARP = types.BoolValue(true)
	plan.BSSTransition = types.BoolValue(true)
	plan.UAPSD = types.BoolValue(true)
	plan.FastRoaming = types.BoolValue(true)
	created := runWLANCreate(t, r, plan)

	post := fake.lastRequest(t, http.MethodPost)
	for attrName, key := range wlanAdvancedSettingKeys {
		assert.Equal(t, true, post.Body[key], attrName)
	}
	for _, v := range []types.Bool{created.L2Isolation, created.MulticastEnhance, created.ProxyARP, created.BSSTransition, created.UAPSD, created.FastRoaming} {
		assert.Equal(t, types.BoolValue(true), v)
	}

	// Disable every setting. Unmanaged controller settings survive the PUT.
	next := created
	next.L2Isolation = types.BoolValue(false)
	next.MulticastEnhance = types.BoolValue(false)
	next.ProxyARP = types.BoolValue(false)
	next.BSSTransition = types.BoolValue(false)
	next.UAPSD = types.BoolValue(false)
	next.FastRoaming = types.BoolValue(false)
	updated := runWLANUpdate(t, r, created, next)

	put := fake.lastRequest(t, http.MethodPut)
	for attrName, key := range wlanAdvancedSettingKeys {
		assert.Equal(t, false, put.Body[key], attrName)
	}
	assert.Equal(t, "keep", put.Body["controller_future_setting"])
	for _, v := range []types.Bool{updated.L2Isolation, updated.MulticastEnhance, updated.ProxyARP, updated.BSSTransition, updated.UAPSD, updated.FastRoaming} {
		assert.Equal(t, types.BoolValue(false), v)
	}

	// Change one setting; the others keep their values.
	one := updated
	one.ProxyARP = types.BoolValue(true)
	updated = runWLANUpdate(t, r, updated, one)
	assert.Equal(t, types.BoolValue(true), updated.ProxyARP)
	assert.Equal(t, types.BoolValue(false), updated.L2Isolation)
	assert.Equal(t, types.BoolValue(false), updated.FastRoaming)

	// Import reads the same settings back.
	for _, id := range []string{created.ID.ValueString(), "default:" + created.ID.ValueString()} {
		imported := runWLANImport(t, r, id)
		assert.Equal(t, created.ID, imported.ID)
		assert.Equal(t, types.BoolValue(false), imported.L2Isolation, id)
		assert.Equal(t, types.BoolValue(false), imported.MulticastEnhance, id)
		assert.Equal(t, types.BoolValue(true), imported.ProxyARP, id)
		assert.Equal(t, types.BoolValue(false), imported.BSSTransition, id)
		assert.Equal(t, types.BoolValue(false), imported.UAPSD, id)
		assert.Equal(t, types.BoolValue(false), imported.FastRoaming, id)
	}
}

// A controller that does not report a setting reads as false, which is what an
// absent key means, and keeps the plan stable after the first apply.
func TestWLANResourceAdvancedSettings_ImportWithoutControllerValues(t *testing.T) {
	_, r := newFakeWLANController(t, map[string]any{})
	created := runWLANCreate(t, r, wlanPlanModel("absent"))
	imported := runWLANImport(t, r, created.ID.ValueString())
	for name, v := range map[string]attr.Value{
		"l2_isolation": imported.L2Isolation, "multicast_enhance": imported.MulticastEnhance, "proxy_arp": imported.ProxyARP,
		"bss_transition": imported.BSSTransition, "uapsd": imported.UAPSD, "fast_roaming": imported.FastRoaming,
	} {
		assert.Equal(t, types.BoolValue(false), v, name)
	}
}
