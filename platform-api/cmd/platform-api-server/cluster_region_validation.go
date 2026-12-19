package main

import (
	"context"
	"fmt"
	"log"
)

// newClusterRegionValidator returns a Cluster admission check that rejects
// GCP regions other than the region this platform serves: hosted clusters
// must run in the platform's own region. An empty platform region disables
// the check (local development, deployments without --region), keeping the
// behavior of servers that predate the flag.
func newClusterRegionValidator(platformRegion string) func(context.Context, string) error {
	if platformRegion == "" {
		log.Println("no --region configured; Cluster region validation is disabled, clusters may be created in any region")
		return nil
	}
	return func(_ context.Context, requested string) error {
		if requested != platformRegion {
			return fmt.Errorf("spec.platform.gcp.region %q does not match the platform's region %q: clusters can only be created in the region where the platform runs", requested, platformRegion)
		}
		return nil
	}
}
