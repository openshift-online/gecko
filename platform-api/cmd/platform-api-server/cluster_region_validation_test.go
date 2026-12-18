package main

import (
	"context"
	"strings"
	"testing"
)

func TestNewClusterRegionValidator(t *testing.T) {
	t.Run("disabled without a platform region", func(t *testing.T) {
		if validate := newClusterRegionValidator(""); validate != nil {
			t.Fatal("want nil validator without a platform region")
		}
	})
	t.Run("matching region accepted", func(t *testing.T) {
		if err := newClusterRegionValidator("us-east1")(t.Context(), "us-east1"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("mismatching region rejected", func(t *testing.T) {
		err := newClusterRegionValidator("us-east1")(context.Background(), "us-central1")
		if err == nil || !strings.Contains(err.Error(), `does not match the platform's region "us-east1"`) {
			t.Fatalf("error = %v, want the region mismatch message", err)
		}
	})
	t.Run("AWS-style region rejected", func(t *testing.T) {
		err := newClusterRegionValidator("us-east1")(context.Background(), "us-east-1")
		if err == nil || !strings.Contains(err.Error(), `does not match the platform's region "us-east1"`) {
			t.Fatalf("error = %v, want the region mismatch message", err)
		}
	})
}
