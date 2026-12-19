package v1

import (
	"context"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func zoneValidationNodePool() *NodePool {
	return &NodePool{
		ObjectMeta: metav1.ObjectMeta{Name: "workers", Namespace: "customer"},
		Spec: NodePoolSpec{
			ClusterID: "example",
			Platform:  NodePoolPlatformSpec{Type: "GCP", GCP: &GCPNodePoolPlatform{Zone: "us-east1-b"}},
			Release:   NodePoolReleaseSpec{Version: "4.22.14", ChannelGroup: "stable"},
		},
	}
}

func TestNodePoolCreateRunsZoneValidation(t *testing.T) {
	SetValidatorDeps(ValidatorDeps{ValidateNodePoolZone: func(_ context.Context, pool *NodePool) error {
		if pool.Name != "workers" || pool.Spec.Platform.GCP.Zone != "us-east1-b" {
			t.Fatal("unexpected validation input")
		}
		return nil
	}})
	t.Cleanup(func() { SetValidatorDeps(ValidatorDeps{}) })
	if err := zoneValidationNodePool().ValidateCreate(t.Context()); err != nil {
		t.Fatal(err)
	}

	SetValidatorDeps(ValidatorDeps{ValidateNodePoolZone: func(context.Context, *NodePool) error {
		return errZoneValidation
	}})
	defer SetValidatorDeps(ValidatorDeps{})
	err := zoneValidationNodePool().ValidateCreate(t.Context())
	if err == nil || !strings.Contains(err.Error(), "zone rejected") {
		t.Fatalf("error = %v, want %q", err, "zone rejected")
	}
}

type errZoneValidationType struct{}

func (errZoneValidationType) Error() string { return "zone rejected" }

var errZoneValidation = errZoneValidationType{}

func TestNodePoolZoneAddedOnUpdateRunsValidation(t *testing.T) {
	SetValidatorDeps(ValidatorDeps{ValidateNodePoolZone: func(_ context.Context, pool *NodePool) error {
		if pool.Spec.Platform.GCP.Zone != "us-east1-b" {
			t.Fatalf("unexpected zone %q", pool.Spec.Platform.GCP.Zone)
		}
		return nil
	}})
	t.Cleanup(func() { SetValidatorDeps(ValidatorDeps{}) })

	// A pool created without platform.gcp can have its zone set later; the
	// update must run the same validation as create.
	old := zoneValidationNodePool()
	old.Spec.Platform.GCP = nil
	updated := old.DeepCopy()
	updated.Spec.Platform.GCP = &GCPNodePoolPlatform{Zone: "us-east1-b"}
	if err := updated.ValidateUpdate(t.Context(), old); err != nil {
		t.Fatal(err)
	}

	// Unrelated updates on a pool that already has a zone must not re-run it.
	old = zoneValidationNodePool()
	updated = old.DeepCopy()
	updated.Spec.NodeCount = ptr.To(int32(3))
	if err := updated.ValidateUpdate(t.Context(), old); err != nil {
		t.Fatal(err)
	}
}

func TestNodePoolZoneAddedOnUpdateRejectsBadZone(t *testing.T) {
	SetValidatorDeps(ValidatorDeps{ValidateNodePoolZone: func(context.Context, *NodePool) error {
		return errZoneValidation
	}})
	t.Cleanup(func() { SetValidatorDeps(ValidatorDeps{}) })
	old := zoneValidationNodePool()
	old.Spec.Platform.GCP = nil
	updated := old.DeepCopy()
	updated.Spec.Platform.GCP = &GCPNodePoolPlatform{Zone: "us-east-1-a"}
	err := updated.ValidateUpdate(t.Context(), old)
	if err == nil || !strings.Contains(err.Error(), "zone rejected") {
		t.Fatalf("error = %v, want the zone validation error", err)
	}
}

func TestZoneRegionPrefix(t *testing.T) {
	for _, tt := range []struct{ zone, want string }{
		{"us-central1-a", "us-central1"},
		{"us-east-1-a", "us-east-1"},
		{"europe-west2-b", "europe-west2"},
		{"us-east1", "us"},
		{"", ""},
	} {
		if got := ZoneRegionPrefix(tt.zone); got != tt.want {
			t.Errorf("ZoneRegionPrefix(%q) = %q, want %q", tt.zone, got, tt.want)
		}
	}
}

func TestValidateNodePoolZonePlatformRegion(t *testing.T) {
	pool := zoneValidationNodePool()
	if err := ValidateNodePoolZonePlatformRegion(pool, "us-east1"); err != nil {
		t.Fatal(err)
	}
	// Empty platform region disables the check.
	if err := ValidateNodePoolZonePlatformRegion(pool, ""); err != nil {
		t.Fatal(err)
	}
	// Cross-region zone and the AWS-style incident zone are rejected.
	for _, zone := range []string{"us-central1-a", "us-east-1-a"} {
		pool.Spec.Platform.GCP.Zone = zone
		err := ValidateNodePoolZonePlatformRegion(pool, "us-east1")
		if err == nil || !strings.Contains(err.Error(), `is not in the platform's region "us-east1"`) {
			t.Fatalf("zone %q: error = %v, want the platform region mismatch message", zone, err)
		}
	}
	// Nothing to check without a zone.
	pool.Spec.Platform.GCP = nil
	if err := ValidateNodePoolZonePlatformRegion(pool, "us-east1"); err != nil {
		t.Fatal(err)
	}
}
