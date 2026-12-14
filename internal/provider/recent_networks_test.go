package provider

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeClock is a settable clock for recentNetworkTracker.now.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestRecentNetworkTracker_ZeroValue(t *testing.T) {
	var tr recentNetworkTracker
	assert.False(t, tr.anyRecent("default", []string{"a"}))
	assert.False(t, tr.anyRecent("default", nil))
	tr.record("default", "a")
	assert.True(t, tr.anyRecent("default", []string{"a"}))
}

func TestRecentNetworkTracker_AnyRecent(t *testing.T) {
	var tr recentNetworkTracker
	tr.record("default", "fresh")
	for _, tc := range []struct {
		name string
		ids  []string
		want bool
	}{
		{"none", nil, false},
		{"established only", []string{testNetA, testNetB}, false},
		{"fresh among established", []string{testNetA, "fresh"}, true},
		{"only fresh", []string{"fresh"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tr.anyRecent("default", tc.ids))
		})
	}
}

// Freshness depends only on what the provider created, not on the ID format.
func TestRecentNetworkTracker_IDFormatIndependent(t *testing.T) {
	var tr recentNetworkTracker
	objectID := fmt.Sprintf("%08x0000000000000042", time.Now().Unix())
	uuid := fakeUUIDNetworkID(1)
	assert.False(t, tr.anyRecent("default", []string{objectID, uuid}), "an ObjectID's embedded time no longer makes it fresh")
	tr.record("default", uuid)
	assert.True(t, tr.anyRecent("default", []string{uuid}))
	assert.False(t, tr.anyRecent("default", []string{objectID}))
	tr.record("default", objectID)
	assert.True(t, tr.anyRecent("default", []string{objectID}))
}

func TestRecentNetworkTracker_Expiry(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	tr := recentNetworkTracker{now: clock.now}
	tr.record("default", "old")
	clock.advance(30 * time.Second)
	tr.record("default", "new")

	clock.advance(recentNetworkTTL - 30*time.Second - time.Nanosecond)
	assert.True(t, tr.anyRecent("default", []string{"old"}), "still fresh just before the TTL")

	clock.advance(time.Nanosecond)
	assert.False(t, tr.anyRecent("default", []string{"old"}), "expired at the TTL")
	assert.True(t, tr.anyRecent("default", []string{"new"}))

	clock.advance(30 * time.Second)
	assert.False(t, tr.anyRecent("default", []string{"new"}))
}

func TestRecentNetworkTracker_LazyCleanup(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	tr := recentNetworkTracker{now: clock.now}
	for i := range 100 {
		tr.record("default", fmt.Sprint(i))
	}
	require.Len(t, tr.created, 100)
	clock.advance(recentNetworkTTL)
	tr.record("default", "latest")
	assert.Len(t, tr.created, 1, "recording sweeps expired entries")
	clock.advance(recentNetworkTTL)
	assert.False(t, tr.anyRecent("default", []string{"latest"}))
	assert.Empty(t, tr.created, "checking sweeps expired entries")
}

func TestRecentNetworkTracker_RecreateRefreshes(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	tr := recentNetworkTracker{now: clock.now}
	tr.record("default", "n")
	clock.advance(50 * time.Second)
	tr.record("default", "n")
	clock.advance(50 * time.Second)
	assert.True(t, tr.anyRecent("default", []string{"n"}))
}

func TestRecentNetworkTracker_SiteIsolation(t *testing.T) {
	var tr recentNetworkTracker
	tr.record("site-a", "n")
	assert.True(t, tr.anyRecent("site-a", []string{"n"}))
	assert.False(t, tr.anyRecent("site-b", []string{"n"}), "the same ID on another site is a different network")
	assert.False(t, tr.anyRecent("", []string{"n"}))
}

func TestRecentNetworkTracker_ClientIsolation(t *testing.T) {
	a, b := &Client{}, &Client{}
	a.recentNetworks.record("default", "n")
	assert.True(t, a.recentNetworks.anyRecent("default", []string{"n"}))
	assert.False(t, b.recentNetworks.anyRecent("default", []string{"n"}), "each configured client has its own tracker")
}

// Run with -race to check the tracker's locking.
func TestRecentNetworkTracker_Concurrent(t *testing.T) {
	var tr recentNetworkTracker
	var wg sync.WaitGroup
	for w := range 16 {
		wg.Go(func() {
			for i := range 200 {
				id := fmt.Sprintf("%d-%d", w, i)
				tr.record(fmt.Sprint("site-", w%4), id)
				assert.True(t, tr.anyRecent(fmt.Sprint("site-", w%4), []string{id}))
				tr.anyRecent("other", []string{id})
			}
		})
	}
	wg.Wait()
	assert.Len(t, tr.created, 16*200)
}

// Creating a terrifi_network records it on the configured provider client,
// which the framework hands to every resource, under the resolved site.
func TestNetworkCreateRecordsRecentNetwork(t *testing.T) {
	_, client := newFakePortconfController(t)
	configure := func(r resource.ResourceWithConfigure) {
		var resp resource.ConfigureResponse
		r.Configure(t.Context(), resource.ConfigureRequest{ProviderData: client}, &resp)
		require.False(t, resp.Diagnostics.HasError())
	}
	network, profile, policy := &networkResource{}, &portProfileResource{}, &firewallPolicyResource{}
	configure(network)
	configure(profile)
	configure(policy)

	id := createTestNetwork(t, network.client, "fresh")
	assert.True(t, profile.client.recentNetworks.anyRecent("default", []string{id}))
	assert.True(t, policy.client.recentNetworks.anyRecent("default", []string{id}))
	assert.False(t, profile.client.recentNetworks.anyRecent("other", []string{id}))
}

// A failed create records nothing.
func TestNetworkCreateFailureRecordsNothing(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	client := newTestClient(t, server.URL, false)
	resp := runNetworkCreate(t, client, "fails")
	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, client.recentNetworks.created)
}
