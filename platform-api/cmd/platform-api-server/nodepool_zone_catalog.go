package main

import (
	"context"
	"log"

	"github.com/openshift-online/gecko/platform-api/pkg/gcpzones"
)

// newNodePoolZoneCatalog builds the region-scoped Compute zone catalog used
// for NodePool zone-existence validation and starts its background refresh,
// or nil when --gcp-project or --region is not configured (local
// development). A nil catalog disables the existence check; the
// region-prefix check still applies.
func newNodePoolZoneCatalog(ctx context.Context, project, region string) *gcpzones.Catalog {
	if project == "" || region == "" {
		log.Println("no --gcp-project/--region configured; NodePool zone existence validation is disabled, region-prefix checks still apply")
		return nil
	}
	lister, err := gcpzones.NewComputeLister(ctx)
	if err != nil {
		log.Printf("NodePool zone existence validation disabled: %v", err)
		return nil
	}
	log.Printf("NodePool zone existence validation enabled for GCP project %s region %s (zone catalog refreshed every %s in the background)", project, region, gcpzones.DefaultTTL)
	catalog := gcpzones.NewCatalog(project, region, lister, gcpzones.DefaultTTL)
	catalog.Start(ctx)
	return catalog
}
