package gcpzones

import (
	"context"
	"errors"
	"testing"
	"time"
)

//nolint:kubeapilinter // test fixture; fields need no json tags
type fakeLister struct {
	zones   map[string]struct{}
	err     error
	calls   int32
	callsFn func(int32) (map[string]struct{}, error)
}

func (f *fakeLister) ListZones(context.Context, string, string) (map[string]struct{}, error) {
	f.calls++
	if f.callsFn != nil {
		return f.callsFn(f.calls)
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.zones, nil
}

func sampleZones() map[string]struct{} {
	return map[string]struct{}{"us-east1-b": {}, "us-east1-c": {}}
}

func usEast1Catalog(lister ZonesLister) *Catalog {
	return NewCatalog("runtime-project", "us-east1", lister, time.Hour)
}

func TestCatalogZoneExists(t *testing.T) {
	catalog := usEast1Catalog(&fakeLister{zones: sampleZones()})
	if _, err := catalog.ZoneExists("us-east1-b"); !errors.Is(err, errNotLoaded) {
		t.Fatalf("err = %v, want errNotLoaded before the first refresh", err)
	}
	if err := catalog.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}

	exists, err := catalog.ZoneExists("us-east1-b")
	if err != nil || !exists {
		t.Fatalf("exists=%t err=%v, want true/nil", exists, err)
	}
	exists, err = catalog.ZoneExists("us-east1-z")
	if err != nil || exists {
		t.Fatalf("exists=%t err=%v, want false/nil", exists, err)
	}
	// Zones of other regions are not in a region-scoped catalog.
	exists, err = catalog.ZoneExists("us-central1-a")
	if err != nil || exists {
		t.Fatalf("exists=%t err=%v, want false/nil for a zone outside the catalog's region", exists, err)
	}
}

func TestCatalogRefreshReplacesSnapshot(t *testing.T) {
	catalog := usEast1Catalog(&fakeLister{err: errors.New("compute unavailable")})
	if err := catalog.Refresh(t.Context()); err == nil {
		t.Fatal("want refresh error with a failing lister")
	}
	if _, err := catalog.ZoneExists("us-east1-b"); !errors.Is(err, errNotLoaded) {
		t.Fatalf("err = %v, want errNotLoaded after a failed refresh", err)
	}

	catalog.lister = &fakeLister{zones: sampleZones()}
	if err := catalog.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	exists, err := catalog.ZoneExists("us-east1-b")
	if err != nil || !exists {
		t.Fatalf("exists=%t err=%v, want true/nil after successful refresh", exists, err)
	}
}

func TestCatalogStartLoadsAndKeepsServing(t *testing.T) {
	catalog := usEast1Catalog(&fakeLister{zones: sampleZones()})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	catalog.Start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for {
		exists, err := catalog.ZoneExists("us-east1-b")
		if err == nil {
			if !exists {
				t.Fatal("zone should exist once loaded")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("catalog never loaded: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCatalogRefreshTimesOut(t *testing.T) {
	catalog := usEast1Catalog(&blockingLister{})
	catalog.refreshTimeout = 10 * time.Millisecond
	start := time.Now()
	if err := catalog.Refresh(t.Context()); err == nil {
		t.Fatal("want a timeout error from a stalled list attempt")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("refresh took %s, want a fast bounded failure", elapsed)
	}
	if _, err := catalog.ZoneExists("us-east1-b"); !errors.Is(err, errNotLoaded) {
		t.Fatalf("err = %v, want errNotLoaded after a timed-out refresh", err)
	}
}

func TestNewCatalogDefaultsTTL(t *testing.T) {
	if got := NewCatalog("p", "us-east1", &fakeLister{}, 0).ttl; got != DefaultTTL {
		t.Fatalf("ttl = %s, want DefaultTTL", got)
	}
}

//nolint:kubeapilinter // test double; fields need no json tags
type blockingLister struct{}

func (b *blockingLister) ListZones(ctx context.Context, _, _ string) (map[string]struct{}, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
