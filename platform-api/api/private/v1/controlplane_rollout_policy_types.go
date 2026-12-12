package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

const (
	// ControlPlaneRolloutPolicyName identifies the single regional policy.
	ControlPlaneRolloutPolicyName = "regional-default"
	// MaxControlPlaneRolloutReservations bounds the regional coordination object.
	// Adoption may exceed the configured concurrency limit, but never this bound.
	MaxControlPlaneRolloutReservations = 1000
)

// ControlPlaneRolloutPolicy configures regional control-plane upgrade capacity.
// This resource and its cross-customer reservations are private platform data.
// Defining a policy does not enable enforcement; the upgrade coordinator must
// reserve capacity and the installer must honor that reservation before dispatch.
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
type ControlPlaneRolloutPolicy struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec contains the platform-managed regional capacity configuration.
	// +required
	Spec ControlPlaneRolloutPolicySpec `json:"spec"`

	// status contains bookkeeping owned by the regional capacity coordinator.
	// +optional
	Status *ControlPlaneRolloutPolicyStatus `json:"status,omitempty"`
}

// ControlPlaneRolloutPolicyList contains the regional policy.
// +kubebuilder:object:root=true
type ControlPlaneRolloutPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`
	// items contains the singleton regional policy when it exists.
	// +required
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=1
	Items []ControlPlaneRolloutPolicy `json:"items"`
}

// ControlPlaneRolloutPolicySpec defines the regional upgrade allowance.
type ControlPlaneRolloutPolicySpec struct {
	// maxConcurrentUpgrades limits new upgrade admissions across management
	// clusters, namespaces, channels, and targets in this regional API deployment.
	// Zero pauses new admissions while existing reservations remain occupied.
	// Lowering the limit does not cancel or discard existing reservations.
	// There is no default; operators must explicitly configure the allowance.
	// +required
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1000
	MaxConcurrentUpgrades *int32 `json:"maxConcurrentUpgrades"` //nolint:kubeapilinter // A required pointer distinguishes an omitted limit from an explicit zero pause.
}

// ControlPlaneRolloutPolicyStatus holds private regional coordination state.
type ControlPlaneRolloutPolicyStatus struct {
	// conditions reports observations owned by the regional capacity coordinator.
	// +optional
	// +listType=map
	// +listMapKey=type
	// +patchStrategy=merge
	// +patchMergeKey=type
	// +kubebuilder:validation:MaxItems=16
	Conditions []metav1.Condition `json:"conditions,omitempty"`
	// activeReservations identifies occupied slots, including uncertain delivery
	// and adopted upgrades. It may exceed maxConcurrentUpgrades after adoption or
	// a limit reduction. It is not a queue or an upgrade history. A reservation
	// does not itself authorize dispatch, and reservedTime is not an expiry.
	// Writers must use the fetched resourceVersion to update this list atomically.
	// +optional
	// +listType=map
	// +listMapKey=clusterUID
	// +kubebuilder:validation:MaxItems=1000
	ActiveReservations []ControlPlaneUpgradeReservation `json:"activeReservations,omitempty"`
}

// ControlPlaneUpgradeReservation identifies one occupied regional upgrade slot.
// Detailed upgrade progress and dispatch authority remain on the Cluster.
type ControlPlaneUpgradeReservation struct {
	// clusterNamespace identifies the customer namespace of the installation.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	ClusterNamespace string `json:"clusterNamespace"`
	// clusterName identifies the Cluster within its namespace.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ClusterName string `json:"clusterName"`
	// clusterUID distinguishes an installation from a recreated Cluster name.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	ClusterUID string `json:"clusterUID"`
	// attemptID is an opaque identity reused across retries of this attempt.
	// It is not derived from the version or whole-object generation.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	AttemptID string `json:"attemptID"`
	// sourceVersion is the completed control-plane version at reservation time.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	SourceVersion string `json:"sourceVersion"`
	// targetVersion is the exact release associated with this occupied slot.
	// Observing an adopted upgrade never grants permission to dispatch its target.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	TargetVersion string `json:"targetVersion"`
	// channelGroup is the release group associated with this attempt.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	ChannelGroup string `json:"channelGroup"`
	// reservedTime records when the slot was allocated, not when it may be freed.
	// +required
	ReservedTime metav1.Time `json:"reservedTime"`
}

func init() { register(&ControlPlaneRolloutPolicy{}, &ControlPlaneRolloutPolicyList{}) }
