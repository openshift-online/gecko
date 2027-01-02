// Package gcpzones validates GCP zone names against the Compute API zone
// catalog for a single region: each gecko instance only serves clusters and
// nodepools in the region it runs in, so only that region's zones matter. A
// background goroutine refreshes the snapshot every TTL and admission reads
// only the in-process snapshot, so the Compute API is never on the
// synchronous request path (platform-api/API-CONVENTIONS.md, "Validator
// performance and safety").
package gcpzones

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path"
	"sync"
	"time"

	"google.golang.org/api/compute/v1"
	"google.golang.org/api/option"
)

const (
	// DefaultTTL is the default zone catalog refresh interval.
	DefaultTTL = time.Hour
	// refreshRetry is the refresh cadence after a failed refresh.
	refreshRetry = time.Minute
	// refreshTimeout bounds a single Compute list attempt so a stalled
	// response cannot block later refreshes.
	refreshTimeout = 30 * time.Second
)

// ZonesLister fetches the names of the zones in one region.
type ZonesLister interface {
	ListZones(ctx context.Context, project, region string) (map[string]struct{}, error)
}

// ComputeLister lists zones through the Compute API using application default
// credentials.
//
//nolint:kubeapilinter // not a serialized API object; fields need no json tags
type ComputeLister struct {
	service *compute.Service
}

// NewComputeLister builds a Compute API-backed lister.
func NewComputeLister(ctx context.Context, opts ...option.ClientOption) (*ComputeLister, error) {
	service, err := compute.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("create Compute API client: %w", err)
	}
	return &ComputeLister{service: service}, nil
}

// ListZones implements ZonesLister. Zone.Region is a region self-link
// (https://compute.googleapis.com/compute/v1/projects/<p>/regions/<region>);
// only zones of the requested region are kept.
func (l *ComputeLister) ListZones(ctx context.Context, project, region string) (map[string]struct{}, error) {
	zones := map[string]struct{}{}
	err := l.service.Zones.List(project).Pages(ctx, func(page *compute.ZoneList) error {
		for _, zone := range page.Items {
			if path.Base(zone.Region) == region {
				zones[zone.Name] = struct{}{}
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list Compute zones in project %q: %w", project, err)
	}
	return zones, nil
}

// Catalog answers zone-existence queries for a single region from a snapshot
// that a background goroutine refreshes. ZoneExists performs no I/O.
//
//nolint:kubeapilinter // not a serialized API object; fields need no json tags
type Catalog struct {
	project string
	region  string
	lister  ZonesLister
	ttl     time.Duration

	// refreshTimeout bounds each list attempt; overridable in tests.
	refreshTimeout time.Duration

	mu    sync.RWMutex
	zones map[string]struct{}
}

// NewCatalog creates a catalog for the zones of one region; the caller must
// Start it to load data. A zero TTL falls back to DefaultTTL.
func NewCatalog(project, region string, lister ZonesLister, ttl time.Duration) *Catalog {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Catalog{project: project, region: region, lister: lister, ttl: ttl, refreshTimeout: refreshTimeout}
}

// Project reports the project the catalog lists zones in.
func (c *Catalog) Project() string { return c.project }

// Region reports the region whose zones the catalog holds.
func (c *Catalog) Region() string { return c.region }

// Start launches the background refresh loop: an immediate load, then a
// refresh every TTL (every refreshRetry after a failure) until ctx is done.
func (c *Catalog) Start(ctx context.Context) {
	go func() {
		for {
			interval := c.ttl
			if err := c.Refresh(ctx); err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Printf("refresh GCP zone catalog for region %s: %v", c.region, err)
				interval = refreshRetry
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}()
}

// Refresh fetches the catalog and swaps the snapshot under the write lock.
// Start calls it on its schedule; it is exported for embedding and tests.
// Each attempt is bounded by refreshTimeout so a stalled Compute response
// cannot block the next refresh.
func (c *Catalog) Refresh(ctx context.Context) error {
	attemptCtx, cancel := context.WithTimeout(ctx, c.refreshTimeout)
	defer cancel()
	zones, err := c.lister.ListZones(attemptCtx, c.project, c.region)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.zones = zones
	c.mu.Unlock()
	return nil
}

// errNotLoaded reports that the background refresh has not succeeded yet.
var errNotLoaded = errors.New("the GCP zone catalog has not been loaded yet")

// ZoneExists reports whether the zone exists in the catalog's region. It
// reads only the in-process snapshot; an error means the catalog has not
// loaded yet, not that the zone is invalid.
func (c *Catalog) ZoneExists(zone string) (bool, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.zones == nil {
		return false, errNotLoaded
	}
	_, ok := c.zones[zone]
	return ok, nil
}
