package main

import (
	"context"
	"strings"
	"testing"
	"time"

	privatev1 "github.com/openshift-online/gecko/platform-api/api/private/v1"
	"github.com/openshift-online/gecko/platform-api/pkg/gcpzones"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func zoneValidationPool() *privatev1.NodePool {
	return &privatev1.NodePool{
		ObjectMeta: metav1.ObjectMeta{Name: "workers", Namespace: "customer"},
		Spec: privatev1.NodePoolSpec{
			ClusterID: "example",
			Platform:  privatev1.NodePoolPlatformSpec{Type: "GCP", GCP: &privatev1.GCPNodePoolPlatform{Zone: "us-east1-b"}},
		},
	}
}

// loadedCatalog returns a us-east1 catalog holding us-east1-b and us-east1-c.
func loadedCatalog(t *testing.T) *gcpzones.Catalog {
	t.Helper()
	catalog := gcpzones.NewCatalog("runtime-project", "us-east1", staticZoneLister{zones: map[string]struct{}{
		"us-east1-b": {}, "us-east1-c": {},
	}}, time.Hour)
	if err := catalog.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return catalog
}

func TestNodePoolZoneValidator(t *testing.T) {
	tests := []struct {
		name   string
		region string
		zones  *gcpzones.Catalog
		change func(*privatev1.NodePool)
		want   string
	}{
		{name: "zone in the platform's region", region: "us-east1", zones: loadedCatalog(t)},
		{name: "cross-region zone rejected", region: "us-east1", change: func(p *privatev1.NodePool) { p.Spec.Platform.GCP.Zone = "us-central1-a" }, want: `is not in the platform's region "us-east1"`},
		{name: "AWS-style incident zone rejected", region: "us-east1", change: func(p *privatev1.NodePool) { p.Spec.Platform.GCP.Zone = "us-east-1-a" }, want: `is not in the platform's region "us-east1"`},
		{name: "unknown zone in the region rejected", region: "us-east1", zones: loadedCatalog(t), change: func(p *privatev1.NodePool) { p.Spec.Platform.GCP.Zone = "us-east1-z" }, want: `is not a valid zone in region "us-east1"`},
		{name: "empty region disables the checks", change: func(p *privatev1.NodePool) { p.Spec.Platform.GCP.Zone = "us-central1-a" }},
		{name: "unloaded catalog fails open to the prefix check", region: "us-east1", zones: gcpzones.NewCatalog("runtime-project", "us-east1", staticZoneLister{err: errZonesUnavailable}, time.Hour)},
		{name: "no GCP platform has nothing to check", region: "us-east1", change: func(p *privatev1.NodePool) { p.Spec.Platform.GCP = nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validator := newNodePoolZoneValidator(tt.region, tt.zones)
			pool := zoneValidationPool()
			if tt.change != nil {
				tt.change(pool)
			}
			err := validator.Validate(t.Context(), pool)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

// staticZoneLister serves a fixed zone set or error.
//
//nolint:kubeapilinter // test fixture; fields need no json tags
type staticZoneLister struct {
	zones map[string]struct{}
	err   error
}

func (s staticZoneLister) ListZones(context.Context, string, string) (map[string]struct{}, error) {
	return s.zones, s.err
}

type errZonesUnavailableType struct{}

func (errZonesUnavailableType) Error() string { return "compute unavailable" }

var errZonesUnavailable = errZonesUnavailableType{}

func TestNewNodePoolZoneCatalogDisabled(t *testing.T) {
	for _, tc := range []struct{ name, project, region string }{{"project", "", "us-east1"}, {"region", "my-proj", ""}} {
		if catalog := newNodePoolZoneCatalog(t.Context(), tc.project, tc.region); catalog != nil {
			t.Fatalf("want nil catalog without a %s", tc.name)
		}
	}
}
