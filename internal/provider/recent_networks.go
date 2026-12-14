package provider

import (
	"sync"
	"time"
)

// recentNetworkTTL is how long a network created by this provider counts as
// fresh. When a network is created, the controller runs background work about
// a second later that can strip the network from port profiles and firewall
// policies written in that window. A minute comfortably covers that window
// and the rest of a typical apply that references the network.
const recentNetworkTTL = time.Minute

// recentNetworkKey identifies a network on a site.
type recentNetworkKey struct {
	site, id string
}

// recentNetworkTracker remembers the networks this client created recently, so
// resources written in the same apply can verify themselves against the
// controller's background network processing. Controller network IDs can't be
// used for this: UniFi Network 11 assigns random UUIDs with no creation time.
// The zero value is ready to use and safe for concurrent use. Expired entries
// are removed lazily on each call.
type recentNetworkTracker struct {
	mu      sync.Mutex
	now     func() time.Time // nil means time.Now
	created map[recentNetworkKey]time.Time
}

// record notes that the network with the given ID was just created on site.
func (r *recentNetworkTracker) record(site, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.sweep()
	if r.created == nil {
		r.created = map[recentNetworkKey]time.Time{}
	}
	r.created[recentNetworkKey{site, id}] = now
}

// anyRecent reports whether any of the network IDs on site was recorded
// within the last recentNetworkTTL.
func (r *recentNetworkTracker) anyRecent(site string, ids []string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweep()
	for _, id := range ids {
		if _, ok := r.created[recentNetworkKey{site, id}]; ok {
			return true
		}
	}
	return false
}

// sweep removes expired entries and returns the current time. The caller
// holds r.mu.
func (r *recentNetworkTracker) sweep() time.Time {
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	for k, at := range r.created {
		if now.Sub(at) >= recentNetworkTTL {
			delete(r.created, k)
		}
	}
	return now
}
