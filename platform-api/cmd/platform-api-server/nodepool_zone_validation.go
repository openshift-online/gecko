package main

import (
	"context"
	"fmt"
	"log"

	privatev1 "github.com/openshift-online/gecko/platform-api/api/private/v1"
	"github.com/openshift-online/gecko/platform-api/pkg/gcpzones"
)

// nodePoolZoneValidator enforces that a NodePool's GCP zone belongs to the
// platform's own region, independently of the parent Cluster (which equals
// the platform region by the enforced invariant), so NodePools created before
// their Cluster cannot smuggle in a zone from another region.
//
//nolint:kubeapilinter // runtime validation state, not a serialized API object
type nodePoolZoneValidator struct {
	// region is the platform's own region (--region); empty (local
	// development) disables the checks.
	region string
	// zones, when non-nil, additionally verifies the zone exists per the
	// region-scoped Compute zone catalog.
	zones *gcpzones.Catalog
}

func newNodePoolZoneValidator(region string, zones *gcpzones.Catalog) *nodePoolZoneValidator {
	return &nodePoolZoneValidator{region: region, zones: zones}
}

// Validate runs on create and on updates that add a zone; updates that change
// an existing zone are rejected by the schema's immutability rule. The
// Compute catalog is refreshed in the background, so this reads only
// in-process state; a not-yet-loaded catalog fails open to the region-prefix
// check (API-CONVENTIONS.md: admission must not call external services).
func (v *nodePoolZoneValidator) Validate(_ context.Context, pool *privatev1.NodePool) error {
	if pool.Spec.Platform.GCP == nil || pool.Spec.Platform.GCP.Zone == "" {
		return nil
	}
	if err := privatev1.ValidateNodePoolZonePlatformRegion(pool, v.region); err != nil {
		return err
	}
	if v.zones == nil {
		return nil
	}
	exists, err := v.zones.ZoneExists(pool.Spec.Platform.GCP.Zone)
	if err != nil {
		log.Printf("NodePool zone existence check skipped: %v", err)
		return nil
	}
	if !exists {
		return fmt.Errorf("spec.platform.gcp.zone %q is not a valid zone in region %q: use a zone from the platform's region", pool.Spec.Platform.GCP.Zone, v.zones.Region())
	}
	return nil
}
