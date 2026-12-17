package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	privatev1 "github.com/openshift-online/gecko/platform-api/api/private/v1"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func TestControlPlaneRolloutPolicyPrivateAPI(t *testing.T) {
	server := newPublicAuthorizationTestServer(t)
	collection := server.apiPrefix + "/controlplanerolloutpolicies"
	path := collection + "/" + privatev1.ControlPlaneRolloutPolicyName
	request := func(method, path string, body any, contentType string) (int, string) {
		t.Helper()
		var data []byte
		if body != nil {
			var err error
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		return server.privateRequest(method, path, data, contentType)
	}
	var policy privatev1.ControlPlaneRolloutPolicy
	decode := func(body string) {
		t.Helper()
		policy = privatev1.ControlPlaneRolloutPolicy{}
		if err := json.Unmarshal([]byte(body), &policy); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name string
		body map[string]any
	}{
		{name: "missing limit", body: map[string]any{"metadata": map[string]any{"name": privatev1.ControlPlaneRolloutPolicyName}, "spec": map[string]any{}}},
		{name: "negative limit", body: map[string]any{"metadata": map[string]any{"name": privatev1.ControlPlaneRolloutPolicyName}, "spec": map[string]any{"maxConcurrentUpgrades": -1}}},
		{name: "too large limit", body: map[string]any{"metadata": map[string]any{"name": privatev1.ControlPlaneRolloutPolicyName}, "spec": map[string]any{"maxConcurrentUpgrades": 1001}}},
		{name: "other singleton name", body: map[string]any{"metadata": map[string]any{"name": "other"}, "spec": map[string]any{"maxConcurrentUpgrades": 5}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.body["apiVersion"], tt.body["kind"] = privatev1.GroupVersion.String(), "ControlPlaneRolloutPolicy"
			if status, body := request(http.MethodPost, collection, tt.body, "application/json"); status != http.StatusUnprocessableEntity {
				t.Fatalf("invalid policy create = %d, want 422: %s", status, body)
			}
		})
	}
	body := map[string]any{
		"apiVersion": privatev1.GroupVersion.String(), "kind": "ControlPlaneRolloutPolicy",
		"metadata": map[string]any{"name": privatev1.ControlPlaneRolloutPolicyName},
		"spec":     map[string]any{"maxConcurrentUpgrades": 5},
	}
	if status, result := request(http.MethodPost, collection, body, "application/json"); status != http.StatusCreated {
		t.Fatalf("policy create = %d, want 201: %s", status, result)
	} else {
		decode(result)
	}
	if policy.UID == "" || policy.ResourceVersion == "" || policy.Namespace != "" {
		t.Fatal("policy must have a durable identity and revision at regional scope")
	}
	created := policy.DeepCopy()
	if status, result := request(http.MethodPost, collection, body, "application/json"); status != http.StatusConflict {
		t.Fatalf("duplicate singleton = %d, want 409: %s", status, result)
	}

	// The status route keeps spec intact even when a status writer sends a
	// different allowance, and it persists occupancy above a later paused limit.
	policy.Status = &privatev1.ControlPlaneRolloutPolicyStatus{ActiveReservations: []privatev1.ControlPlaneUpgradeReservation{{
		ClusterNamespace: "customer", ClusterName: "example", ClusterUID: "cluster-uid", AttemptID: "attempt-1",
		SourceVersion: "4.22.19", TargetVersion: "4.22.20", ChannelGroup: "stable",
		ReservedTime: metav1.NewTime(time.Date(2026, time.December, 7, 12, 0, 0, 0, time.UTC)),
	}}}
	policy.Spec.MaxConcurrentUpgrades = ptr.To(int32(999))
	if status, result := request(http.MethodPut, path+"/status", &policy, "application/json"); status != http.StatusOK {
		t.Fatalf("status update = %d, want 200: %s", status, result)
	} else {
		decode(result)
	}
	if policy.Spec.MaxConcurrentUpgrades == nil || *policy.Spec.MaxConcurrentUpgrades != 5 || policy.Status == nil || len(policy.Status.ActiveReservations) != 1 {
		t.Fatal("status update did not preserve spec and persist the reservation")
	}
	if status, result := request(http.MethodPut, path+"/status", created, "application/json"); status != http.StatusConflict {
		t.Fatalf("stale status write = %d, want 409: %s", status, result)
	}
	withoutStatus := policy.DeepCopy()
	withoutStatus.Status = nil
	if status, result := request(http.MethodPut, path, withoutStatus, "application/json"); status != http.StatusUnprocessableEntity {
		t.Fatalf("erasing reservations through main resource = %d, want 422: %s", status, result)
	}
	if status, result := request(http.MethodPatch, path, map[string]any{"spec": map[string]any{"maxConcurrentUpgrades": 0}}, "application/merge-patch+json"); status != http.StatusOK {
		t.Fatalf("pause policy = %d, want 200: %s", status, result)
	} else {
		decode(result)
	}
	if policy.Spec.MaxConcurrentUpgrades == nil || *policy.Spec.MaxConcurrentUpgrades != 0 || policy.Status == nil || len(policy.Status.ActiveReservations) != 1 {
		t.Fatal("pausing the policy erased occupied capacity")
	}
	if status, result := request(http.MethodDelete, path, nil, ""); status != http.StatusBadRequest || !strings.Contains(result, "deletion is disabled") {
		t.Fatalf("policy delete = %d, want retained accounting: %s", status, result)
	}
	if status, result := request(http.MethodGet, path, nil, ""); status != http.StatusOK {
		t.Fatalf("policy disappeared: %d %s", status, result)
	}
	testControlPlaneRolloutPolicyDiscovery(t, server, path)
}

func testControlPlaneRolloutPolicyDiscovery(t *testing.T, server publicAuthorizationTestServer, path string) {
	t.Helper()
	if status, result := server.privateRequest(http.MethodGet, server.apiPrefix, nil, ""); status != http.StatusOK || !strings.Contains(result, "controlplanerolloutpolicies/status") {
		t.Fatalf("private policy/status discovery missing: %d %s", status, result)
	}
	if status, result := server.request(http.MethodGet, server.apiPrefix, nil, ""); status != http.StatusOK || strings.Contains(result, "controlplanerolloutpolic") {
		t.Fatalf("public discovery must omit the regional policy: %d %s", status, result)
	}
	if status, result := server.request(http.MethodGet, path, nil, ""); (status != http.StatusNotFound && status != http.StatusForbidden) || strings.Contains(result, "activeReservations") {
		t.Fatalf("public API exposed regional state: %d %s", status, result)
	}
}
