package v1

import (
	"context"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	genericapirequest "k8s.io/apiserver/pkg/endpoints/request"
)

// ValidateCreate checks the singleton configuration and rejects seeded status.
func (p *ControlPlaneRolloutPolicy) ValidateCreate(_ context.Context) error {
	if err := p.validate(); err != nil {
		return err
	}
	if p.Status != nil && (len(p.Status.Conditions) != 0 || len(p.Status.ActiveReservations) != 0) {
		return fmt.Errorf("status must be empty on creation; use the status subresource")
	}
	return nil
}

// ValidateUpdate permits limit changes without erasing controller bookkeeping.
func (p *ControlPlaneRolloutPolicy) ValidateUpdate(ctx context.Context, oldObj runtime.Object) error {
	old, ok := oldObj.(*ControlPlaneRolloutPolicy)
	if !ok || old == nil {
		return fmt.Errorf("expected a ControlPlaneRolloutPolicy old object")
	}
	if err := p.validate(); err != nil {
		return err
	}
	info, _ := genericapirequest.RequestInfoFrom(ctx)
	if info == nil || info.Subresource != "status" {
		if !equality.Semantic.DeepEqual(p.Status, old.Status) {
			return fmt.Errorf("status must be preserved on policy updates; use the status subresource")
		}
	}
	return nil
}

// ValidateDelete retains regional accounting and avoids allocation/delete races.
func (p *ControlPlaneRolloutPolicy) ValidateDelete(_ context.Context) error {
	return fmt.Errorf("ControlPlaneRolloutPolicy deletion is disabled; set spec.maxConcurrentUpgrades=0 to pause new admissions")
}

func (p *ControlPlaneRolloutPolicy) validate() error {
	if p.Name != ControlPlaneRolloutPolicyName || p.GenerateName != "" {
		return fmt.Errorf("metadata.name must be regional-default and metadata.generateName must be empty")
	}
	if p.Namespace != "" {
		return fmt.Errorf("ControlPlaneRolloutPolicy must be cluster-scoped")
	}
	if p.Spec.MaxConcurrentUpgrades == nil {
		return fmt.Errorf("spec.maxConcurrentUpgrades must be explicitly set")
	}
	if *p.Spec.MaxConcurrentUpgrades < 0 || *p.Spec.MaxConcurrentUpgrades > MaxControlPlaneRolloutReservations {
		return fmt.Errorf("spec.maxConcurrentUpgrades must be between 0 and 1000")
	}
	if p.Status == nil {
		return nil
	}
	if len(p.Status.Conditions) > 16 || len(p.Status.ActiveReservations) > MaxControlPlaneRolloutReservations {
		return fmt.Errorf("status exceeds the regional policy size bounds")
	}
	clusters, attempts := make(map[string]bool), make(map[string]bool)
	for _, reservation := range p.Status.ActiveReservations {
		if len(validation.IsDNS1123Label(reservation.ClusterNamespace)) != 0 || len(validation.IsDNS1123Subdomain(reservation.ClusterName)) != 0 {
			return fmt.Errorf("reservation must identify a valid Cluster namespace and name")
		}
		for _, value := range []string{reservation.ClusterUID, reservation.AttemptID, reservation.SourceVersion, reservation.TargetVersion, reservation.ChannelGroup} {
			if value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
				return fmt.Errorf("reservation identities and release fields must contain 1 to 128 characters without surrounding whitespace")
			}
		}
		if reservation.ReservedTime.IsZero() {
			return fmt.Errorf("reservation reservedTime must be a nonzero timestamp")
		}
		if clusters[reservation.ClusterUID] || attempts[reservation.AttemptID] {
			return fmt.Errorf("reservations must have unique clusterUID and attemptID values")
		}
		clusters[reservation.ClusterUID], attempts[reservation.AttemptID] = true, true
	}
	return nil
}
