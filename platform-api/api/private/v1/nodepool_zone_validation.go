package v1

import (
	"fmt"
	"strings"
)

// ZoneRegionPrefix returns the region portion of a GCP zone: the zone minus
// its last hyphen-separated segment (us-central1-a -> us-central1). It
// returns an empty string for zones without a region prefix.
func ZoneRegionPrefix(zone string) string {
	if i := strings.LastIndex(zone, "-"); i > 0 {
		return zone[:i]
	}
	return ""
}

// ValidateNodePoolZonePlatformRegion rejects zones whose region prefix does not
// match the platform's own region, independent of the parent Cluster (which
// equals the platform region by the enforced invariant), so NodePools created
// before their Cluster are guarded too. An empty platformRegion disables the
// check.
func ValidateNodePoolZonePlatformRegion(pool *NodePool, platformRegion string) error {
	if platformRegion == "" {
		return nil
	}
	gcp := pool.Spec.Platform.GCP
	if gcp == nil || gcp.Zone == "" {
		return nil
	}
	if zoneRegion := ZoneRegionPrefix(gcp.Zone); zoneRegion != platformRegion {
		return fmt.Errorf("spec.platform.gcp.zone %q is not in the platform's region %q: zones must belong to the region where the platform runs", gcp.Zone, platformRegion)
	}
	return nil
}
