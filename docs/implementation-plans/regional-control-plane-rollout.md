# Regional control-plane rollout implementation plan

Status: Draft for contract and implementation review. No runtime changes are
included in this document.

Prepared: 19 November 2026.
Reassessed: 7 December 2026.

## Source and code baseline

The source proposal is [Design regional progressive rollout for control plane
upgrades](https://docs.google.com/document/d/15mWG1MMRGU5UYnFiQn4zyo8YOLhfFBYr/edit),
titled `GCP-HCP-Regional-Progressive-Rollout-Spike.md` in Google Drive. It is marked
"Proposed design for team discussion" and has a spike date of 26 October 2026.

This plan uses that proposal in preference to the broader Milestone 2 description
in `gcp-hcp/implementation-plans/hosted-cluster-upgrade-controllers.md`.
The planning direction from this discussion is to include manual and
administrative control-plane upgrades in the same regional capacity limit.

The December reassessment refreshed upstream refs and read `upstream/main` at
`9e0957eda92268d4791fdf152a6435935a058f1d` (7 December 2026). The earlier baseline
was `492bff6092b81b9c57417531ccfdd073ac1097f3` (17 November 2026).
The Google Doc was fetched again on 7 December; it still describes the October
spike and its undecided contract. Its PostgreSQL and separate maintenance-policy
observations are historical rather than current code facts.

The working branch is `codex/gcp-1547-production-create-versions` at `f2accee`,
associated with open PR #724. Its creation-version changes are separate from
this feature. The storage, upgrade, HC, and shared IAM-dispatch packages inspected
and tested here match current upstream. No branch switch, rebase, runtime edit,
or deployment was performed. Only this plan is being revised.

## What changed since the first plan

### Already implemented: reuse these foundations

- [PR #690](https://github.com/openshift-online/gecko/pull/690), merged
  25 November, added PostgreSQL conditional updates against the caller's resource
  version, validation of malformed revisions, and a real concurrent-write
  regression. The old "fix PostgreSQL first" PR is no longer needed. Protocol
  writers must still send a fetched nonempty resource version; unversioned direct
  storage writes retain legacy unguarded semantics.
- [PR #664](https://github.com/openshift-online/gecko/pull/664) and
  [PR #665](https://github.com/openshift-online/gecko/pull/665), merged
  24 November, implemented catalog recovery and synchronous release validation.
  Preserve the current bounded, persisted automatic catalog wait and the
  distinction between automatic cancellation and failed customer intent.
- [PR #706](https://github.com/openshift-online/gecko/pull/706) and
  [PR #714](https://github.com/openshift-online/gecko/pull/714), merged
  30 November, added shared IAM checks at upgrade approval and installer dispatch,
  plus private pending/dispatched receipts for the exact release, image, channel,
  object identity, and pinned IAM contract. Integrate capacity with this boundary;
  do not build a parallel payload-authorization protocol.
- [PR #716](https://github.com/openshift-online/gecko/pull/716), merged
  30 November, strengthened delivery uncertainty, target-correlated failure
  recovery, completion, and adoption. `upgradeReadyToComplete` now requires
  matching desired/completed target, positive health, no recorded failure, and
  affirmative `ClusterVersionProgressing=False`. Uncertain dispatch retains
  admission. An adopted rollout remains locked through healthy completion and
  may follow a valid forward change in the externally observed target.

### Still missing: this feature's work

Current upstream has the `WithAdmissionGate` hook and
`WaitingForUpgradeCapacity`, but the command does not wire a capacity gate.
There is no `ControlPlaneRolloutPolicy`, durable regional reservation list,
regional allocation/release coordinator, or configured upgrade limit.
The current upgrade README explicitly identifies these as future work.

An existing IAM receipt authorizes exact-target delivery; it is not a regional
slot or unique upgrade-attempt ID. `CompletedTime` is public upgrade progress,
not sufficient by itself to prove safe capacity reuse after a delayed writer.

### Adjacent work: avoid expanding this feature

- The 7 December open-PR inventory contains no regional-capacity implementation.
  PR #724 changes cluster creation versions; keep upgrades and initial creation
  distinct. API metrics PR #737 is adjacent work, not rollout capacity telemetry.
- GAR readiness and image-mirror changes affect NodePool dispatch; NodePools
  remain outside this control-plane capacity feature. Do not add a new
  control-plane GAR gate on that basis.
- Published sibling-module versions and `platform-api/API-CONVENTIONS.md` are
  now explicit workflow constraints. Keep directory replaces and follow the
  repository's module publication process when consuming new API types.

The delivery sequence below is now four feature PRs, with a storage-verification
checkpoint rather than a redundant storage-fix PR.

## Outcome and scope

Enforce one capacity limit per regional Gecko/platform API deployment. All
Gecko-controlled control-plane upgrade sources share it across management
clusters, customer namespaces, channels, and target versions.

- Automatic z-stream and authorized y-stream upgrades reserve capacity.
- Customer and administrative requests using Gecko reserve the same capacity.
- A valid manual API request can remain pending when capacity is full; capacity
  exhaustion does not by itself turn the request into an API validation error.
- Existing per-cluster target selection, upgrade-path checks, health rules,
  source-specific timing rules, and channel authorization remain in effect.
- Critical maintenance overrides bypass customer timing only. They do not
  bypass regional capacity.
- A slot covers reservation, preparation, uncertain dispatch, execution, and
  the agreed completion rule, including soak if the team requires it.

Dedicated canaries, cross-region promotion, a common fleet target version,
additional CI release approval, NodePool upgrades, and release-wide automatic
pause are outside this delivery. Zero capacity can stop new admissions; it does
not cancel upgrades already running. A concurrency limit alone does not limit
cumulative exposure to an unhealthy release.

Initial cluster installation is not an upgrade and does not consume a slot.
Direct changes to HostedCluster resources outside Gecko are outside the enforced
request path. Inventory and adoption must account for activity already present;
the implementation must not claim it can prevent arbitrary external writers.

## Contract to review before behavior changes

The following are proposed implementation choices, not decisions already settled
by the source document:

1. Use a private, cluster-scoped `ControlPlaneRolloutPolicy` named
   `regional-default`. Reject other names. Infra GitOps owns spec; the capacity
   coordinator owns status. The resource is absent from public discovery, public
   schemas, public routes, and customer authorization.
2. Require an explicit nonnegative `spec.maxConcurrentUpgrades`. Zero stops new
   reservations while observation, adoption, and completion continue. Do not
   ship an implicit production limit of five. Use one for the first development
   demonstration; set production values through regional configuration later.
3. Once enforcement is enabled, a missing, unreadable, invalid, or deleting
   policy blocks new starts. Existing dispatched work continues with its
   accounting retained. A policy must not be deleted/recreated to reset usage:
   define deletion protection and bind receipts to its UID.
4. Manual/admin and automatic requests use one admission protocol. Preserve the
   existing distinctions in their health/timing/target authorization. A manual
   request does not gain permission to bypass capacity because it was accepted
   by the API or requested through the CLI.
5. Prefer the oldest currently eligible request, with a stable tie-breaker and
   bounded requeue. Persist waiting age on the Cluster; do not add an unbounded
   waiting queue to policy status. Specify fairness under contention without
   promising exact queue positions or strict FIFO across changing eligibility.
6. Release only after fresh, matching control-plane completion and affirmative
   health evidence. Whether to add a continuous healthy soak, its duration, and
   its reset behavior remains a team decision before the release path ships.

Finalize numeric/schema bounds, safe policy deletion, feedback freshness,
attempt retirement, and optional soak in the protocol checkpoint below. Lowering
the limit never deletes existing reservations. Adoption may temporarily put
occupancy above the configured limit; admit no new work until it falls below it.

## Existing integration points

These paths refer to the inspected upstream revision, not necessarily the older
working checkout:

- `controllers/controlplaneupgrade/controlplaneupgrade_controller.go` exposes
  `AdmissionGate` and `WithAdmissionGate`. An unwired gate currently means
  unrestricted admission.
- `controllers/controlplaneupgrade/inline.go` calls that gate from
  `approveUpgrade` for both automatic and customer targets. Automatic intent is
  durably prepared before the spec version changes; customer intent is already
  in spec before approval. The gate therefore belongs before upgrade approval,
  rather than assuming every request first changes spec in the controller.
  It also owns `upgradeReadyToComplete`, adopted-rollout observation, and bounded
  pre-dispatch catalog-wait/cancellation behavior; extend those paths in place.
- `controllers/hc/upgrade.go` persists `ControlPlaneUpgradeSubmitted=Unknown`
  and the exact IAM dispatch receipt before external Apply. The existing
  `persistDispatchBoundary`, `dispatchFailure`, and `acknowledgeDispatch` methods
  own commitment, uncertainty, and acknowledgement. Compose capacity with them.
- `controllers/util/catalog/dispatch.go` supplies `DispatchIntent` and
  `EvaluateDispatch`; `platform-api/api/private/v1/iam_dispatch_types.go` defines
  `IAMDispatchState`. Reuse their exact payload/contract identity and private
  status ownership. IAM commitment and capacity ownership have different
  lifetimes, so one must not be used as a substitute for the other.
- `controllers/hc/hc_controller.go` owns HostedCluster feedback.
  `controllers/client/transport/firestore/status.go` extracts that feedback.
  Sticky version fields and rewritten Gecko condition generations alone do not
  prove a new target has freshly completed.
- `controllers/cmd/controlplaneupgrade/cmd.go` supplies manager wiring and
  watches. Use a direct API reader for coordination; cached counts are not a
  capacity authority.
- `orlop/pkg/apiserver/storage/{memory,spanner,postgres}/store.go` provides the
  backing stores. Memory compares resource versions under its lock. Spanner
  compares a supplied nonzero version inside its transaction. PostgreSQL now
  compares a supplied revision in its SQL predicate. Existing CAS regressions
  are prerequisites to run, not functionality to reimplement.
- `orlop/pkg/apiserver/aggregated/storage.go` and
  `orlop/pkg/apiserver/handlers/status.go` are relevant API update paths. A
  handler's read-before-write check does not replace storage-level atomicity.
- `helm/charts/gecko-control-plane-upgrade/` is the existing controller chart.
  The related infra application is
  `gcp-hcp-infra/argocd/config/region/gecko-control-plane-upgrade/template.yaml`.

Keep the existing controller deployment. A capacity package and policy-driven
reconciliation can live in the same process; this feature does not require a
separate upgrade-request resource or another deployment by default.

## Reservation and dispatch protocol checkpoint

Complete this checkpoint before implementing automatic release or reclamation.
The policy and Cluster are separate persisted objects; their writes and external
dispatch cannot be treated as one transaction.

### Required identity and state

Each active reservation needs Cluster namespace/name/UID, stable attempt ID,
source and target versions, channel identity, reservation time, and the policy
incarnation. Bind its dispatch identity to the existing `DispatchIntent`/IAM
receipt, including the resolved immutable payload and pinned contract.
Gecko-approved targets remain immutable. Adoption is different: preserve the
existing observation-only behavior when an externally selected target advances;
update that occupied reservation without freeing and reacquiring a slot or
granting new Gecko dispatch permission.

Add a private Cluster receipt referring to the same policy UID and attempt.
Retries reuse it; repeating a version after a cancelled attempt must not revive
an old receipt. Reserved, authorized, dispatch-started, and retiring describe
protocol transitions, not a proposed API `phase` field or second public lifecycle.
Keep public progress in the existing Cluster upgrade result and conditions.
Finalize which object owns each transition to avoid duplicating lifecycle state.

### Required transitions

1. Recover existing receipts and adopt already-active upgrades before allocating
   new capacity. Establish an inventory/adoption barrier during enablement and
   restart so an unobserved legacy upgrade cannot be ignored by another worker.
2. Evaluate the Cluster's current target and eligibility. Establish waiting age
   without granting installation approval.
3. Read the policy directly and conditionally add the exact reservation using a
   nonempty `metadata.resourceVersion`. On conflict, reread and recompute
   occupancy. A successful retry must not create another slot for the attempt.
4. Refetch the Cluster, check its UID and intent, and recheck target eligibility.
   Conditionally persist its receipt and approval using the Cluster resource
   version. Recover an interrupted handoff instead of allocating again.
5. Before a new upgrade's IAM dispatch commitment, the installer must match the active receipt,
   reservation, policy UID, target, and payload. Serialize dispatch-started
   against cancellation on the Cluster's conditional state transition. Extend
   the existing `persistDispatchBoundary` write to bind capacity ownership, the
   IAM receipt, and the submission marker together where applicable. Capacity
   must precede IAM commitment, which already permits exact-target redelivery.
   Do not acquire another slot on redelivery or gate ordinary maintenance of an
   already-completed observed release as if it were a new upgrade.
6. Once dispatch may have occurred, retain occupancy across errors, policy
   changes, missing feedback, stalled progress, and restarts. Continue the same
   target. Neither timeout nor policy deletion authorizes slot reuse.
7. Release by conditional policy update only after the reviewed completion rule
   or proven pre-dispatch cancellation/teardown. Remove only the matching
   Cluster UID and attempt, and preserve unrelated reservations/spec updates.

### Race proof required for cancellation and slot reuse

A fresh policy read followed by a write is insufficient: a worker can pause
between those steps while another worker retires its reservation.

- Cancellation must first revoke permission through a conditional Cluster
  transition that competes with dispatch-started. A winning dispatch-started
  transition retains the slot; a winning cancellation makes stale transitions
  fail. Preserve the receipt until a delayed authorization writer also cannot
  revive it. Do not assume an attempt ID alone prevents this race.
- Treat a relevant committed IAM receipt as dispatch authority even when no
  external write is yet known to have happened. The absence of a Submitted
  condition alone cannot prove cancellation is safe. Do not erase existing
  exact-target redelivery authority as a shortcut to reclaiming capacity.
- Cluster NotFound or a different UID is insufficient evidence that its old
  HostedCluster and transport desires are gone. Coordinate cleanup with the
  existing deletion finalizer and transport acknowledgement, or retain the
  reservation and require recovery.
- The inspected Firestore `Apply` writes desires with `BulkWriter.Set`, without
  an attempt precondition in that method. Prove that delayed writes/retries from
  a retired attempt cannot reintroduce an old target after release or teardown.
  If the current transport cannot provide that guarantee, add narrowly scoped
  attempt/revision fencing at the durable dispatch boundary before enabling
  reclamation. A controller-side reread alone is not that guarantee.
- Keep uncertain reservations occupied and visible. Do not implement TTL-based
  cleanup, unrestricted "delete reservation" tooling, or automatic policy
  recreation with empty status.

The checkpoint deliverable is a reviewed state diagram with crash/race cases,
the conditional-write preconditions for each transition, and deterministic tests
for delayed approval, cancellation versus dispatch, late transport writes, and
deletion/recreation. Resolve any required transport/API work before enabling
the controller; do not hide it inside an admission callback.

## Completion and optional soak

Build on the existing `upgradeReadyToComplete` predicate and GCP-1360's failure
and adoption semantics. Do not independently recompute a weaker completion
definition in the policy reconciler. Capacity release additionally needs:

- Fresh transport/HostedCluster observations belonging to the recorded Cluster
  identity and dispatched attempt, not merely a recent reconciliation timestamp.
- A completed HostedCluster history entry matching the target and, where
  available, the pinned payload. Correlate desired/current state and completion
  with the dispatched revision; historical success for the same version is not
  sufficient.
- Affirmative availability, no degradation, and `ClusterVersionProgressing=False`.
  Absent or Unknown required conditions prevent release.
- No unresolved dispatch outcome or newer conflicting execution for that Cluster.

The current projection now checks target and health more strictly, but still does
not expose a capacity-attempt token or immutable-payload completion evidence.
Transport already compares desire/status revisions; prove whether that existing
evidence can be carried through the minimum private projection before adding
new fields. Do not infer freshness from `LastTransitionTime`, a sticky version,
or Gecko's rewritten observed generation. Historical success for the same
version is not proof of this reservation's completion.

If soak is selected, persist its start, reset it on unhealthy/unknown/stale
observations, and preserve it across restart only when continuity can be proven.
If completion without soak is selected, document that explicitly. Do not silently
introduce a zero-duration soak as a settled product decision. Keep public upgrade
completion and private capacity observation ownership clear if a slot outlives
`CompletedTime` for soak; a later upgrade of that same Cluster must not inherit
the old attempt's capacity permission. NodePool completion is independent and
never required to release this control-plane slot.

## Delivery sequence

### Prerequisite checkpoint — Verify existing storage and finalize protocol

The PostgreSQL fix is merged. Run its existing
`TestPostgresStore_UpdateRevisionCAS` against an isolated test database, the
existing memory/Spanner revision tests, and private `/status` conflict tests.
Verify the exact versioned API path the coordinator will use. A skipped database
test is not proof of backend concurrency. Add narrowly scoped tests or fixes only
if this exercise identifies a remaining gap; do not create a duplicate CAS PR.

In parallel, settle the reservation/IAM-commit handoff, delayed-writer rejection,
policy deletion, adoption barrier, and completion/optional-soak contract above.
This is the first design deliverable, before enabling new regional behavior.

### PR 1 — Private regional policy and capacity-attempt contract

Owning module: `platform-api`; depends on the reviewed protocol contract.

- Add the private policy/list types, singleton validation, status subresource,
  reservation identity, and deletion behavior. Keep Cluster capacity-receipt
  fields with PR 2's reviewed handshake rather than exposing an unused fencing
  contract in the API-only foundation. Reference existing dispatch identity
  rather than duplicating the IAM lifecycle. Follow `platform-api/API-CONVENTIONS.md` for
  bounds, nilable optional fields, list semantics, and controller ownership.
- Register with the existing resource discovery/storage pattern. Do not create
  hand-written backing tables solely for this resource.
- Define schema bounds and list semantics that reject duplicate identity without
  truncating adopted over-limit reservations. Size the shared object against the
  supported regional inventory and API/storage limits.
- Generate with `make -C platform-api generate`; inspect all generated changes.
  No public rollout-policy type or cross-customer reservation data is exposed.
- Test private discovery, public absence, validation boundaries, singleton and
  deletion behavior, spec/status ownership, and preservation of private receipt
  fields during public Cluster updates.

Exit: approved schema, storage registration, and authorization boundaries pass.
The API may merge before enforcement is enabled.

Implementation started on 7 December on `codex/regional-rollout-policy-api`.
The first change uses an explicit required limit (zero pauses), bounds the policy
to 1000 active reservations, prevents main-resource updates from erasing status,
and disables deletion following the retained-catalog validation pattern. These
are API constraints, not runtime capacity enforcement. The controller-side
receipt/dispatch protocol and completion/soak decisions remain follow-up work.

### PR 2 — Reservation coordinator and recovery

Owning module: `controllers`; depends on PR 1 and the protocol/storage checkpoint.

- Implement direct-read/conditional-write reserve, recover, retire, and release
  operations. Extend the current boolean admission seam as needed; it is not
  sufficient for lifecycle recovery on its own.
- Reconcile policy state even when its referenced Cluster was deleted or is
  deleting; the current Cluster reconciler's early return cannot own cleanup.
- Add inventory/adoption, over-limit behavior, policy UID protection, oldest
  eligible selection, and retry/backoff. Do not use cache occupancy, worker count,
  or leader election as the regional limit.
- Preserve GCP-1360's observation-only adoption lock and valid forward target
  changes while retaining capacity. Approved-target retries remain pinned.
- Implement the reviewed capacity-receipt operations. Keep enforcement disabled
  until the installer integration and any required transport fencing in PR 3
  are complete; allocation alone is not safe end-to-end enforcement.

Exit: deterministic concurrency and crash tests prove allocation, recovery,
cancellation, and deletion transitions against a version-enforcing store.
Fake-client happy paths alone do not establish the safety invariant.

### PR 3 — Shared admission, dispatch commitment, and completion integration

Owning modules: `controllers` and `platform-api` for required private feedback.

- Wire the coordinator before approval for automatic, customer, and supported
  administrative Gecko requests. Initial installation stays outside the gate.
- Integrate the installer check into `persistDispatchBoundary`, IAM receipts,
  uncertainty, and acknowledgement. Preserve active enforcement of
  `WIFConfigUpdateRequired`/`VersionIAMUnavailable` and exact-target recovery.
  Honor the actual IAM enforcement configuration; do not turn on a separate
  feature's staged enforcement as a side effect of enabling capacity.
- Capacity must be held before a committed receipt can authorize first upgrade
  delivery. A policy change, approval retry, template revocation, or catalog
  aging must not lose the slot for a committed in-flight target.
- Add the reviewed delayed-writer/transport protection if existing mechanisms
  cannot prove safe reuse. Prove this through deterministic cross-controller
  tests rather than claiming a fresh policy read is enough.
- Preserve accepted manual intent while full; reuse `WaitingForUpgradeCapacity`.
  Missing policy and initialization use distinct waiting reasons. Public status
  must not expose another customer's reservations or identity.
- Reuse `upgradeReadyToComplete` and add only the private correlation needed
  for reservation release. Preserve explicit release-rejection recovery,
  partial/Unknown feedback behavior, and the observation lock for adopted work.
- Preserve the existing 20-minute automatic catalog-wait behavior: expiry can
  begin proven pre-dispatch cancellation; it is not a reservation TTL and never
  authorizes reclaiming a possibly committed/dispatched target.
- Add the agreed soak behavior, idempotent release, policy/Cluster watches, and
  periodic recovery for missed events. Observe completion even when no new
  upgrade is eligible. IAM-blocked waiters should not take fresh capacity.
- Test both real reconciler paths together: request, reserve, approve, resolve,
  dispatch, feedback, complete, release, and next admission, with restarts.

Exit: mixed automatic/manual requests share the same limit and no supported
Gecko dispatch path bypasses it. Existing upgrade-policy tests still pass.

### PR 4 — Chart, operations, and regional enablement

Repositories: `gecko` and a separate infra change in `gcp-hcp-infra`.

- Add chart values for explicit enforcement and regional limit. Render the
  singleton policy through the existing chart. Protect controller-owned status
  from GitOps replacement and define pruning/deletion behavior. Wire both the
  upgrade coordinator and HC installer consistently; one flag on only one
  deployment is insufficient. Keep IAM and capacity activation independent.
- Grant the coordinator policy read/status rights and the HC installer only the
  reads/receipt permissions it needs. Do not give controllers policy-spec writes
  or customer access to policy status.
- Expose configured limit, occupancy, eligible waiters, wait/upgrade duration,
  and stuck/uncertain reservations. Add alerts for policy unavailability,
  prolonged wait/no progress, and unresolved reservations. Avoid customer- or
  attempt-ID labels in fleet metrics; use private structured logs for identity.
- Add an operator runbook for zero capacity, lowered limits, restart recovery,
  policy loss, orphaned resources, and evidence required for manual cleanup.
- Configure the existing regional Argo application; follow infra guidance and
  run `uv run argocd/scripts/render.py` for configuration changes.
- Coordinate collection with the existing metrics setup and adjacent metrics
  work; do not build another observability deployment by default.

Exit: chart renders, RBAC and GitOps ownership are tested, the recovery runbook is
reviewed, and development validation below has passed before broader enablement.

## Development validation and rollout

1. Install compatible API/storage and controller versions with enforcement
   disabled. Inspect all running upgrade/installer replicas and supported request
   sources; drain older writers before claiming strict enforcement. A rolling
   update containing unrestricted old writers is not a safe cutover.
2. Establish a coordinated no-new-dispatch cutover, create the policy at zero,
   inventory/adopt existing upgrades, and verify durable accounting. Resume with
   development capacity one only after every dispatch path uses the gate.
3. Use at least two eligible control planes. Start one automatic and one manual
   request; verify only one can dispatch and the other remains pending.
4. Demonstrate sharing across management clusters, namespaces, channels, and
   different target versions where the development inventory permits. Explicitly
   record which combinations were only covered in integration tests.
5. Restart workers after reservation, after approval, and after an uncertain
   dispatch. Inject conflicts, stale feedback, transport failures, and a delayed
   worker; verify occupancy is never prematurely released or duplicated.
   Exercise a committed IAM receipt with an unconfirmed external write, revoked
   or aged-out catalog data, and adopted work whose external target advances.
6. Lower the limit, set it to zero, close maintenance windows before dispatch,
   remove catalog eligibility, and exercise deletion/recreation. Preserve
   already-dispatched upgrades and apply existing source-specific recovery rules.
7. Supply matching fresh completion; verify exactly one slot is released and the
   next currently eligible request starts. Missing/Unknown progress or health,
   timeout alone, and unrelated NodePool state must not release a slot.
8. Test operational rollback: stop new admissions with zero capacity and retain
   observation/accounting. Do not uninstall the policy or downgrade to an
   unrestricted controller as a routine rollback while enforcement is claimed.

No live upgrade or deployment is part of preparing this plan. Production limits
and enablement follow the development evidence and operational review.

## Required validation for implementation PRs

Start with focused tests in the owning module. Add backend/emulator integration
tests for storage races and deterministic competing-worker tests for protocol
transitions. Use injected time for freshness/soak scenarios. Run the Go race
detector on affected concurrent packages as appropriate.

For API changes, run `make -C platform-api generate` and inspect the generated
private/public schema diff. Run generation twice and verify the second pass is
unchanged, following current platform-api guidance. Keep sibling-directory
replaces and follow the README publication/consumption checks when new types
require updating a dependent module's recorded version.
For chart changes, run Helm lint and render disabled, zero-limit, positive-limit,
and invalid-value configurations. Run the infra repository's applicable tests
and rendering checks for its change.

Before each applicable implementation handoff, run:

```sh
make lint-fmt
make test
make lint
git diff HEAD --check
```

State any skipped backend, integration, development, or repository-wide checks
and the reason. Do not present unit-test success as proof of production readiness.

## Validation of this reassessment

On 7 December, refreshed upstream refs, fetched the linked Google Doc, inspected
the listed merged changes, and checked open PRs. No live environment or deployed
controller configuration was inspected, so code availability does not establish
regional deployment readiness or whether IAM enforcement is enabled there.

Focused existing tests passed in:

- `orlop/pkg/apiserver/storage/memory` and `orlop/pkg/apiserver/aggregated` for
  update/status conflict handling;
- `controllers/controlplaneupgrade`, `controllers/hc`, and
  `controllers/util/catalog` for uncertainty, adopted completion, capacity
  waiting, and IAM dispatch/receipt behavior.

`TestPostgresStore_UpdateRevisionCAS` was attempted outside the sandbox after
the sandbox blocked its local connection. It skipped because the local
`orlop_test` database does not exist. PostgreSQL's actual concurrent-write test
therefore remains to run in an isolated backend test environment. Spanner
emulator/concurrency and live multi-cluster validation were not run during this
documentation refresh. Repository-wide formatting, tests, and lint are not
required to validate this document-only change and were not run; focused checks
above assess the reused foundations, not the unimplemented capacity protocol.

## First implementation step

Finalize the private policy and capacity-attempt contract with a state diagram
showing the existing IAM commitment boundary, then implement PR 1's API/storage
registration and tests on a branch from refreshed main. Run the existing real
backend regressions before enforcement. PostgreSQL CAS is no longer a new
implementation task. Cancellation fencing and completion/soak remain explicit
contract decisions; this reassessment does not claim they have been resolved.
