# Private Preview Troubleshooting Reference

Platform API, hosted clusters, and nodepools. Prepared December 10, 2026.

This is a personal reference using the production `us-east1` test cluster `pvupg1210`. Commands are saved examples; creating this document did not execute them. For another cluster, replace the customer project and cluster name, derive its UID again, and confirm its regional and management placement. Catalog releases and infrastructure assignments can change.

Customer CLI checks need access to the customer project. Regional and management GKE checks are operator diagnostics and require additional access. Setting a project or obtaining a kubeconfig does not grant that access.

Sources: [CLI reference](https://github.com/openshift-online/gcp-hcp-ctl/blob/main/README.md), [infrastructure deployment guide](https://github.com/openshift-online/gcp-hcp-infra/blob/main/docs/DEPLOYMENT_GUIDE.md).

## 1. Establish the production context

Run these in one terminal. Explicitly set both endpoints so a saved integration OIDC setting cannot be reused accidentally.

```bash
export OSD_PROJECT="gcp-hcp-dev-customer-pvasanth"
export OSD_ENVIRONMENT="production"
export OSD_REGION="us-east1"
export OSD_API_ENDPOINT="https://platform-api-us-east1-n5wk.prd.gcp-hcp.devshift.net"
export OSD_OIDC_ENDPOINT="https://oidc.prd-reg-us-e1-n5wk.prd.gcp-hcp.devshift.net"
export CLUSTER_NAME="pvupg1210"
export INFRA_ID="pvupg1210"
export NODEPOOL_NAME="workers-upg2"

osd version
osd config
osd regions list --env production
osd cluster list
osd nodepool list --cluster "$CLUSTER_NAME"
```

Flags override environment variables, which override the config file. `OSD_*` variables take precedence over legacy `GCPHCPCTL_*` variables. An explicit API or OIDC endpoint overrides discovery even if the environment name changes.

Check the live production discovery manifest and compare it with the effective configuration:

```bash
curl -fsS \
  https://discovery.prd.gcp-hcp.devshift.net/v2/endpoints.json | jq .
```

For the production sign-up flow, use [production signup](https://signup.prd.gcp-hcp.devshift.net) with the same Red Hat Google identity used by the CLI. Activation grants platform access for the selected customer project; it does not grant Google Cloud IAM administration.

## 2. Check identity, access, and request failures

Check the active Google account and whether gcloud impersonation is configured:

```bash
gcloud auth list --filter=status:ACTIVE --format='value(account)'
gcloud config get-value auth/impersonate_service_account
```

When a login is needed, these are separate credential stores. Platform commands normally use the active gcloud session for user authentication; Google Cloud IAM and networking commands use Application Default Credentials (ADC).

```bash
gcloud auth login pvasanth@redhat.com
gcloud auth application-default login
```

Service-account ADC or external-account ADC with impersonation can select a different platform identity. Check how your environment supplies credentials if the active gcloud user does not explain the request identity. Do not print credential files or tokens into a shared log.

For an access administrator, inspect this user's platform grants at the production authorization endpoint:

```bash
osd rolebinding list --project "$OSD_PROJECT" \
  --env production \
  --api-endpoint https://authz.prd.gcp-hcp.devshift.net \
  --subject pvasanth@redhat.com
```

That command also requires permission to inspect grants. A 403 by itself does not identify a missing role: check the account, customer project, environment, gateway, and project activation. Integration grants do not carry over to production.

Capture HTTP method, status, and timing for a failing read:

```bash
osd cluster get "$CLUSTER_NAME" --v=6
osd nodepool get "$NODEPOOL_NAME" --v=6
```

Higher verbosity can show additional redacted metadata, but non-success response bodies are deliberately omitted. Increasing verbosity does not necessarily reveal an `invalid request` explanation. Continue with resource conditions and controller logs.

## 3. See target, observed version, and upgrade readiness

Saved command: the target is requested configuration; the observed version is the platform's last completed control-plane release.

```bash
osd cluster get pvupg1210 -o json | jq '{
  target: .spec.release.version,
  observed: .status.hostedClusterResult.version
}'
```

If `target` is `5.0.4` and `observed` is `null`, the platform has no completed version recorded. An available API endpoint or a top-level `Ready` label does not establish that the entire initial release installation has completed.

Saved operator command: inspect the underlying HostedCluster installation history through the management-cluster workflow.

```bash
osd ops get hostedclusters pvupg1210 \
  --namespace clusters-336b2ac0-37bb-49c6-960d-ce8a410417b5 \
  --project prd-mgt-us-e1-ulat \
  --region us-east1 \
  --output json |
jq '.resource.status.version | {
  desired: .desired.version,
  history: .history
}'
```

Read the history: `Partial` means the release has not finished installing. `Completed` records a finished release. The platform uses the first completed entry in the newest-first history as its observed version. The `desired.version` field alone is a target, not proof of completion.

Inspect the worker pool's installed version and conditions:

```bash
osd nodepool get "$NODEPOOL_NAME" -o json | jq '{
  target: .spec.release.version,
  observed: .status.version,
  conditions: .status.conditions
}'
osd versions list
```

Before a worker upgrade, the pool needs an observed installed version and healthy feedback, and the control plane needs an observed version at least as new as the target. The target must be in the pool's channel, be a supported forward step, and have the required IAM contract. Release changes are locked while an accepted upgrade is active.

Sources: [nodepool upgrade rules](https://github.com/openshift-online/gecko/blob/main/controllers/nodepoolupgrade/README.md), [control-plane upgrade rules](https://github.com/openshift-online/gecko/blob/main/controllers/controlplaneupgrade/README.md).

## 4. Find the regional and management GKE clusters

These are different from the customer's hosted cluster. The regional GKE cluster runs the Platform API and Gecko controllers. The management GKE cluster runs HyperShift and customer control-plane workloads. The projects below are the known placement for this example; confirm placement again for another cluster.

```bash
export REGIONAL_PROJECT="prd-reg-us-e1-n5wk"
export MGMT_PROJECT="prd-mgt-us-e1-ulat"

gcloud container clusters list \
  --project "$REGIONAL_PROJECT" --region "$OSD_REGION"
gcloud container clusters list \
  --project "$MGMT_PROJECT" --region "$OSD_REGION"
```

Expected cluster names for this example are `prd-reg-us-e1-n5wk-gke` and `prd-mgt-us-e1-ulat-gke`. If the listing differs, use the names returned by the listing. The customer project is not the regional or management project.

Use an operator kubeconfig separate from your usual kubeconfig. The following commands write that local file when you run them; they do not provision cloud resources.

```bash
mkdir -p "$HOME/.kube"
export KUBECONFIG="$HOME/.kube/gcp-hcp-preview-debug"

gcloud container clusters get-credentials prd-reg-us-e1-n5wk-gke \
  --project "$REGIONAL_PROJECT" --region "$OSD_REGION"
export REGIONAL_CONTEXT="gke_${REGIONAL_PROJECT}_${OSD_REGION}_prd-reg-us-e1-n5wk-gke"

gcloud container clusters get-credentials prd-mgt-us-e1-ulat-gke \
  --project "$MGMT_PROJECT" --region "$OSD_REGION"
export MGMT_CONTEXT="gke_${MGMT_PROJECT}_${OSD_REGION}_prd-mgt-us-e1-ulat-gke"

kubectl config get-contexts
kubectl --context "$REGIONAL_CONTEXT" get namespaces
kubectl --context "$MGMT_CONTEXT" get namespaces
```

Use the explicit `--context` on subsequent commands because the second credential command changes the current context. A connection timeout can indicate network reachability; a 403 indicates access was denied. Use the approved access path for that GKE endpoint. Where direct GKE access is unavailable, the `osd ops get`, `describe`, and `logs` workflows provide the operator diagnostic path.

## 5. Inspect the regional Platform API and controllers

Inspect workloads, services, and gateway routing in the regional context:

```bash
kubectl --context "$REGIONAL_CONTEXT" -n gecko-system \
  get deployments,pods,services -o wide
kubectl --context "$REGIONAL_CONTEXT" -n gecko-system \
  get events --sort-by=.metadata.creationTimestamp
kubectl --context "$REGIONAL_CONTEXT" -n platform-gateway \
  get gateways,httproutes
```

Check the API server and its ESP gateway proxy separately. These examples use the deployment and container names from the current chart; confirm them in the workload listing if a deployment was renamed.

```bash
kubectl --context "$REGIONAL_CONTEXT" -n gecko-system \
  logs deployment/platform-api-server -c platform-api-server \
  --since=30m --tail=200
kubectl --context "$REGIONAL_CONTEXT" -n gecko-system \
  logs deployment/platform-api-server -c esp \
  --since=30m --tail=200
```

Inspect the controller for the failing layer. `gecko-hc` reconciles hosted clusters; `gecko-nodepool` reconciles worker pools. Find the installed upgrade and version-resolution controller names in the deployment listing before selecting their logs.

```bash
kubectl --context "$REGIONAL_CONTEXT" -n gecko-system \
  logs deployment/gecko-hc --all-containers=true \
  --since=30m --tail=200
kubectl --context "$REGIONAL_CONTEXT" -n gecko-system \
  logs deployment/gecko-nodepool --all-containers=true \
  --since=30m --tail=200
kubectl --context "$REGIONAL_CONTEXT" -n argocd \
  get applications.argoproj.io
```

For a failing pod, select its actual name from the listing, then inspect `describe pod` and its logs. Use `logs --previous` on a named pod/container when it has restarted. For a new create with an uncertain outcome, inspect the resource before retrying the create.

## 6. Inspect management-cluster workloads

Derive the customer namespace from its platform UID. This is not the customer GCP project ID. For this example the HostedCluster name matches the customer cluster name; list HostedClusters in the namespace to confirm the name for other clusters.

```bash
export CLUSTER_UID="$(osd cluster get "$CLUSTER_NAME" -o json | jq -er '.metadata.uid')"
export HC_NAMESPACE="clusters-${CLUSTER_UID}"
export HCP_NAMESPACE="${HC_NAMESPACE}-${CLUSTER_NAME}"

kubectl --context "$MGMT_CONTEXT" -n "$HC_NAMESPACE" \
  get hostedclusters,nodepools
kubectl --context "$MGMT_CONTEXT" -n "$HCP_NAMESPACE" \
  get hostedcontrolplanes,pods -o wide
kubectl --context "$MGMT_CONTEXT" -n "$HCP_NAMESPACE" \
  get machines,gcpmachines
kubectl --context "$MGMT_CONTEXT" -n "$HCP_NAMESPACE" \
  get events --sort-by=.metadata.creationTimestamp
```

The HostedCluster and HyperShift NodePool objects are in `HC_NAMESPACE`. HostedControlPlane pods and machine objects are in `HCP_NAMESPACE`. Confirm the namespace listing if a deployment uses a different naming convention.

The equivalent workflow reads do not require a local management-cluster kubeconfig:

```bash
osd ops get hostedclusters "$CLUSTER_NAME" \
  --namespace "$HC_NAMESPACE" \
  --project "$MGMT_PROJECT" --region "$OSD_REGION" -o json
osd ops get nodepools "$NODEPOOL_NAME" \
  --namespace "$HC_NAMESPACE" \
  --project "$MGMT_PROJECT" --region "$OSD_REGION" -o json
osd ops get gcpmachines --namespace "$HCP_NAMESPACE" \
  --project "$MGMT_PROJECT" --region "$OSD_REGION" -o json
osd ops get pods --namespace "$HCP_NAMESPACE" \
  --project "$MGMT_PROJECT" --region "$OSD_REGION"
```

Workflow lists can be limited; use a resource name or selector to focus the result. For a pod's failure details, replace `POD_NAME` with a returned pod name:

```bash
osd ops describe pods POD_NAME --namespace "$HCP_NAMESPACE" \
  --project "$MGMT_PROJECT" --region "$OSD_REGION"
osd ops logs POD_NAME --namespace "$HCP_NAMESPACE" \
  --project "$MGMT_PROJECT" --region "$OSD_REGION" --tail 100
```

Add `-c CONTAINER_NAME` for a specific container, or `--previous` for the previous container instance. Machine messages such as `Waiting for GCPMachine to report spec.providerID` mean VM provisioning has not completed; inspect the machine-controller error before changing versions.

## 7. Check IAM, OIDC, and Google Cloud provisioning

Check project readiness and verify the cluster's pinned IAM contract:

```bash
osd preflight
osd iam verify "$CLUSTER_NAME"
```

Preflight reports billing, required APIs, and quota information; it is not a complete test of network reachability or physical capacity. IAM verification is read-only. Source: [IAM lifecycle](https://github.com/openshift-online/gcp-hcp-ctl/blob/main/docs/iam-lifecycle.md).

Compare the cluster issuer, GCP provider issuer, and published OIDC document. Run the discovery check after the cluster has published its identity documents.

```bash
osd cluster get "$CLUSTER_NAME" -o json | jq '.spec.issuerURL'
gcloud iam workload-identity-pools providers describe \
  "${INFRA_ID}-k8s-provider" \
  --workload-identity-pool="${INFRA_ID}-wi-pool" \
  --location=global --project="$OSD_PROJECT" \
  --format='json(state,oidc.issuerUri,attributeMapping)'
curl -fsS \
  "${OSD_OIDC_ENDPOINT}/${INFRA_ID}/.well-known/openid-configuration" |
jq '{issuer, jwks_uri}'
```

For this production example, all issuer references must use the production issuer and the same infra ID. The discovery document's `jwks_uri` must also be reachable. An integration issuer returning 404 together with `invalid_grant: Error connecting to the given credential's issuer` explains a shared provisioning failure. Changing a shell variable does not repair an existing cluster's immutable issuer.

Check whether VMs exist, then inspect network and regional quota state:

```bash
gcloud compute instances list --project="$OSD_PROJECT" \
  --format='table(name,zone.basename(),status)'
gcloud compute networks subnets describe "${INFRA_ID}-subnet" \
  --region="$OSD_REGION" --project="$OSD_PROJECT" \
  --format='json(name,network,ipCidrRange,privateIpGoogleAccess)'
gcloud compute regions describe "$OSD_REGION" \
  --project="$OSD_PROJECT" --format='json(quotas)'
```

Read management workload errors in Cloud Logging, focused on this customer control-plane namespace:

```bash
gcloud logging read \
  "resource.labels.namespace_name=\"${HCP_NAMESPACE}\" AND severity>=WARNING" \
  --project="$MGMT_PROJECT" --freshness=1h --limit=30 \
  --format='json(timestamp,severity,textPayload,jsonPayload.message,jsonPayload.error)'
```

Some workloads write ordinary messages to stderr, which can be classified as ERROR by ingestion. Read the message itself and its controller context rather than relying on severity alone. An empty customer-project audit query does not prove that provisioning was attempted: credential exchange can fail before a Compute API request is made.

## 8. Check the guest cluster and re-test upgrades

When the guest API is reachable, create a separate guest kubeconfig. Use this file for customer Kubernetes checks; use the operator kubeconfig from section 4 for regional and management GKE checks.

```bash
export GUEST_KUBECONFIG="$HOME/.kube/pvupg1210-guest"
osd cluster login "$CLUSTER_NAME" --kubeconfig "$GUEST_KUBECONFIG"
kubectl --kubeconfig "$GUEST_KUBECONFIG" get nodes -o wide
kubectl --kubeconfig "$GUEST_KUBECONFIG" get clusteroperators
kubectl --kubeconfig "$GUEST_KUBECONFIG" \
  get clusterversion version -o json | jq '{
    desired: .status.desired,
    history: .status.history,
    conditions: .status.conditions
  }'
```

If initial installation remains partial, inspect the named failing cluster operator. In the observed example, monitoring was unavailable and the HostedCluster also reported an unavailable openshift-apiserver replica. Investigate those components rather than recreating a healthy worker pool.

Once the worker is healthy at 5.0.3 and the control plane has completed 5.0.4, the following command requests a worker upgrade. This changes the NodePool desired version when you run it.

```bash
osd nodepool upgrade "$NODEPOOL_NAME" --version 5.0.4
osd nodepool get "$NODEPOOL_NAME"
```

Successful completion requires observed version 5.0.4, healthy feedback, and `NodePoolUpgradeProgressing=False` with reason `UpgradeCompleted`. Target equality alone is insufficient. A scheduled upgrade can wait for `upgradeStartTime`; inspect the saved schedule before deciding whether to clear it.

Production control-plane creation accepts a minor stream such as `5.0` and selects its latest patch. It cannot be used to install an intentionally older patch. A real control-plane patch-upgrade test needs an existing older production cluster or a test environment with exact-version creation enabled. For an eligible existing cluster, `osd cluster upgrade control-plane CLUSTER_NAME --version 5.0` requests the newest eligible advertised patch in that stream; it does not guarantee that a new rollout will occur.

## 9. Match symptoms and collect evidence

- **Permission denied:** check effective endpoints, active identity, project activation and grants, then the regional ESP/API logs. A 403 alone does not identify a missing role.
- **Conflict on nodepool creation:** list nodepools across the project. Names are project-scoped, including pools on other clusters and resources still deleting. Use a new name or wait for deletion to finish.
- **Invalid upgrade request:** check observed pool and control-plane versions, channel membership, active-upgrade locks, and conditions. A healthy pool can still be blocked by an uncompleted control-plane installation.
- **Machines pending with no provider ID:** inspect GCPMachine conditions, controller authentication errors, VM existence, quota, network settings, and IAM/OIDC agreement.
- **Target shown but observed missing:** inspect HostedCluster history. Partial initial installation must finish before there is a completed observed version.
- **Deletion stalls:** inspect deletion conditions and management-cluster events. Preserve the old IAM and networking while controllers still need them for cleanup; do not bypass finalizers as a diagnostic step.

Save a small evidence bundle locally. This collects resource state and HTTP metadata without changing cloud resources:

```bash
export DIAG_DIR="$(mktemp -d "${TMPDIR:-/tmp}/osd-debug.XXXXXX")"
osd version > "$DIAG_DIR/cli-version.txt"
osd config > "$DIAG_DIR/config.txt"
osd cluster get "$CLUSTER_NAME" -o json \
  > "$DIAG_DIR/cluster.json"
osd nodepool get "$NODEPOOL_NAME" -o json \
  > "$DIAG_DIR/nodepool.json"
osd cluster get "$CLUSTER_NAME" --v=6 \
  > "$DIAG_DIR/cluster-summary.txt" 2> "$DIAG_DIR/http-trace.txt"
echo "$DIAG_DIR"
```

Include the exact failed command, time and timezone, resource UID, environment, and relevant controller error in the handoff. Review the bundle before sharing: resource names, project IDs, emails, and ordinary log fields may still be present. Never include identity tokens, ADC files, private keys, or kubeconfig credentials.

This reference creates no ticket, changes no permission, and performs no cleanup automatically. Update the examples when production placement, CLI behavior, or the release catalog changes.
