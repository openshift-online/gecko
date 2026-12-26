package v1

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestClusterRegionValidationOnCreate(t *testing.T) {
	cluster := validClusterWithWindow()
	cluster.Spec.Platform = ClusterPlatformSpec{Type: "GCP", GCP: &GCPClusterPlatform{Region: "us-east1"}}

	SetValidatorDeps(ValidatorDeps{ValidateClusterRegion: func(_ context.Context, region string) error {
		if region != "us-east1" {
			t.Fatalf("unexpected region %q", region)
		}
		return nil
	}})
	t.Cleanup(func() { SetValidatorDeps(ValidatorDeps{}) })
	if err := cluster.ValidateCreate(t.Context()); err != nil {
		t.Fatal(err)
	}

	SetValidatorDeps(ValidatorDeps{ValidateClusterRegion: func(context.Context, string) error {
		return errors.New("region rejected by the platform region check")
	}})
	defer SetValidatorDeps(ValidatorDeps{})
	err := cluster.ValidateCreate(t.Context())
	if err == nil || !strings.Contains(err.Error(), "region rejected by the platform region check") {
		t.Fatalf("error = %v, want the platform region error", err)
	}
}

func TestClusterRegionValidationSkips(t *testing.T) {
	// No checker installed (no --region): the check is skipped.
	cluster := validClusterWithWindow()
	cluster.Spec.Platform = ClusterPlatformSpec{Type: "GCP", GCP: &GCPClusterPlatform{Region: "us-east1"}}
	if err := cluster.ValidateCreate(t.Context()); err != nil {
		t.Fatal(err)
	}

	// No GCP platform or region on the object: the checker is not invoked.
	called := false
	SetValidatorDeps(ValidatorDeps{ValidateClusterRegion: func(context.Context, string) error {
		called = true
		return nil
	}})
	t.Cleanup(func() { SetValidatorDeps(ValidatorDeps{}) })
	bare := validClusterWithWindow()
	if err := bare.ValidateCreate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("region checker must not run without spec.platform.gcp.region")
	}
}
