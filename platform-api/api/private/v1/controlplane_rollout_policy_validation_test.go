package v1

import (
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	genericapirequest "k8s.io/apiserver/pkg/endpoints/request"
	"k8s.io/utils/ptr"
)

func rolloutTestPolicy() *ControlPlaneRolloutPolicy {
	return &ControlPlaneRolloutPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: ControlPlaneRolloutPolicyName},
		Spec:       ControlPlaneRolloutPolicySpec{MaxConcurrentUpgrades: ptr.To(int32(5))},
	}
}

func rolloutTestReservation() ControlPlaneUpgradeReservation {
	return ControlPlaneUpgradeReservation{
		ClusterNamespace: "customer", ClusterName: "example", ClusterUID: "cluster-uid",
		AttemptID: "attempt-1", SourceVersion: "4.22.19", TargetVersion: "4.22.20", ChannelGroup: "stable",
		ReservedTime: metav1.NewTime(time.Date(2026, time.December, 7, 12, 0, 0, 0, time.UTC)),
	}
}

func TestControlPlaneRolloutPolicyCreateValidation(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*ControlPlaneRolloutPolicy)
		want   string
	}{
		{name: "explicit limit"},
		{name: "paused", change: func(p *ControlPlaneRolloutPolicy) { p.Spec.MaxConcurrentUpgrades = ptr.To(int32(0)) }},
		{name: "maximum", change: func(p *ControlPlaneRolloutPolicy) {
			p.Spec.MaxConcurrentUpgrades = ptr.To(int32(MaxControlPlaneRolloutReservations))
		}},
		{name: "omitted limit", change: func(p *ControlPlaneRolloutPolicy) { p.Spec.MaxConcurrentUpgrades = nil }, want: "explicitly set"},
		{name: "empty status", change: func(p *ControlPlaneRolloutPolicy) { p.Status = &ControlPlaneRolloutPolicyStatus{} }},
		{name: "other name", change: func(p *ControlPlaneRolloutPolicy) { p.Name = "another-policy" }, want: "regional-default"},
		{name: "generated name", change: func(p *ControlPlaneRolloutPolicy) { p.GenerateName = "policy-" }, want: "generateName"},
		{name: "namespace", change: func(p *ControlPlaneRolloutPolicy) { p.Namespace = "customer" }, want: "cluster-scoped"},
		{name: "negative", change: func(p *ControlPlaneRolloutPolicy) { p.Spec.MaxConcurrentUpgrades = ptr.To(int32(-1)) }, want: "between 0 and 1000"},
		{name: "too large", change: func(p *ControlPlaneRolloutPolicy) {
			p.Spec.MaxConcurrentUpgrades = ptr.To(int32(MaxControlPlaneRolloutReservations + 1))
		}, want: "between 0 and 1000"},
		{name: "seeded reservations", change: func(p *ControlPlaneRolloutPolicy) {
			p.Status = &ControlPlaneRolloutPolicyStatus{ActiveReservations: []ControlPlaneUpgradeReservation{rolloutTestReservation()}}
		}, want: "status must be empty"},
		{name: "seeded conditions", change: func(p *ControlPlaneRolloutPolicy) {
			p.Status = &ControlPlaneRolloutPolicyStatus{Conditions: []metav1.Condition{{Type: "Ready"}}}
		}, want: "status must be empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			policy := rolloutTestPolicy()
			if tt.change != nil {
				tt.change(policy)
			}
			err := policy.ValidateCreate(t.Context())
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestControlPlaneRolloutPolicyStatusOwnership(t *testing.T) {
	old := rolloutTestPolicy()
	old.Status = &ControlPlaneRolloutPolicyStatus{ActiveReservations: []ControlPlaneUpgradeReservation{rolloutTestReservation()}}
	for _, limit := range []int32{0, 1, 1000} {
		updated := old.DeepCopy()
		updated.Spec.MaxConcurrentUpgrades = ptr.To(limit)
		if err := updated.ValidateUpdate(t.Context(), old); err != nil {
			t.Fatalf("changing the limit with occupied capacity: %v", err)
		}
	}
	cleared := old.DeepCopy()
	cleared.Status = nil
	if err := cleared.ValidateUpdate(t.Context(), old); err == nil || !strings.Contains(err.Error(), "status must be preserved") {
		t.Fatalf("main-resource update erased reservations: %v", err)
	}
	ctx := genericapirequest.WithRequestInfo(t.Context(), &genericapirequest.RequestInfo{Subresource: "status"})
	if err := cleared.ValidateUpdate(ctx, old); err != nil {
		t.Fatalf("status-subresource update rejected: %v", err)
	}
	if err := old.ValidateUpdate(t.Context(), (*ControlPlaneRolloutPolicy)(nil)); err == nil {
		t.Fatal("nil old object accepted")
	}
	if err := old.ValidateUpdate(t.Context(), &Cluster{}); err == nil {
		t.Fatal("wrong old object type accepted")
	}
	for _, policy := range []*ControlPlaneRolloutPolicy{rolloutTestPolicy(), old} {
		if err := policy.ValidateDelete(t.Context()); err == nil || !strings.Contains(err.Error(), "deletion is disabled") {
			t.Fatalf("policy deletion must not race with reservations: %v", err)
		}
	}
}

func TestControlPlaneRolloutReservationValidation(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*ControlPlaneRolloutPolicy)
		want   string
	}{
		{name: "occupied above paused allowance"},
		{name: "recreated Cluster retains separate occupancy", change: func(p *ControlPlaneRolloutPolicy) {
			other := rolloutTestReservation()
			other.ClusterUID, other.AttemptID = "replacement-uid", "replacement-attempt"
			p.Status.ActiveReservations = append(p.Status.ActiveReservations, other)
		}},
		{name: "duplicate Cluster", change: func(p *ControlPlaneRolloutPolicy) {
			other := rolloutTestReservation()
			other.AttemptID = "another-attempt"
			p.Status.ActiveReservations = append(p.Status.ActiveReservations, other)
		}, want: "unique clusterUID and attemptID"},
		{name: "duplicate attempt", change: func(p *ControlPlaneRolloutPolicy) {
			other := rolloutTestReservation()
			other.ClusterUID = "another-cluster"
			p.Status.ActiveReservations = append(p.Status.ActiveReservations, other)
		}, want: "unique clusterUID and attemptID"},
		{name: "invalid namespace", change: func(p *ControlPlaneRolloutPolicy) {
			p.Status.ActiveReservations[0].ClusterNamespace = "invalid/namespace"
		}, want: "valid Cluster namespace and name"},
		{name: "invalid name", change: func(p *ControlPlaneRolloutPolicy) { p.Status.ActiveReservations[0].ClusterName = "invalid/name" }, want: "valid Cluster namespace and name"},
		{name: "missing uid", change: func(p *ControlPlaneRolloutPolicy) { p.Status.ActiveReservations[0].ClusterUID = "" }, want: "1 to 128 characters"},
		{name: "whitespace attempt", change: func(p *ControlPlaneRolloutPolicy) { p.Status.ActiveReservations[0].AttemptID = " attempt " }, want: "1 to 128 characters"},
		{name: "long target", change: func(p *ControlPlaneRolloutPolicy) {
			p.Status.ActiveReservations[0].TargetVersion = strings.Repeat("x", 129)
		}, want: "1 to 128 characters"},
		{name: "missing source", change: func(p *ControlPlaneRolloutPolicy) { p.Status.ActiveReservations[0].SourceVersion = "" }, want: "1 to 128 characters"},
		{name: "missing channel", change: func(p *ControlPlaneRolloutPolicy) { p.Status.ActiveReservations[0].ChannelGroup = "" }, want: "1 to 128 characters"},
		{name: "missing time", change: func(p *ControlPlaneRolloutPolicy) { p.Status.ActiveReservations[0].ReservedTime = metav1.Time{} }, want: "nonzero timestamp"},
		{name: "too many reservations", change: func(p *ControlPlaneRolloutPolicy) {
			p.Status.ActiveReservations = make([]ControlPlaneUpgradeReservation, MaxControlPlaneRolloutReservations+1)
		}, want: "size bounds"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old := rolloutTestPolicy()
			old.Spec.MaxConcurrentUpgrades = ptr.To(int32(0))
			updated := old.DeepCopy()
			updated.Status = &ControlPlaneRolloutPolicyStatus{ActiveReservations: []ControlPlaneUpgradeReservation{rolloutTestReservation()}}
			if tt.change != nil {
				tt.change(updated)
			}
			ctx := genericapirequest.WithRequestInfo(t.Context(), &genericapirequest.RequestInfo{Subresource: "status"})
			err := updated.ValidateUpdate(ctx, old)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
