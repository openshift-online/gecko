# GCP-1360: upgrade cancellation and failure reporting

Status: proposed minimal design and follow-up design; no runtime changes.
Prepared: 30 November 2026.

## Recommendation

Allow Gecko to abandon an upgrade only while it can prove that dispatch has not
started. Once dispatch starts, or its outcome is uncertain, retain the selected
target and report transport or HyperShift errors through Cluster conditions.
Restoring a pending desired version is cancellation of intent. It does not roll
back an OpenShift control plane.

For the first delivery, reuse the existing automatic preparation cleanup and
upgrade conditions. Keep customer intent on preparation failure so the customer
can correct it. Add a general customer cancellation action only as a separate,
reviewed API change.

Progressive rollout capacity applies throughout this flow. A delivery retry
reuses the same reservation; uncertainty or an upgrade error does not create a
free slot for another cluster.

## Evidence and assumptions

This proposal follows the user's clarification: revert before submission and
surface errors after submission. Jira authentication remains unavailable, so
the description, acceptance criteria, and discussion on
[GCP-1360](https://redhat.atlassian.net/browse/GCP-1360) have **not** been verified.
Reconcile this proposal with the ticket before treating its scope as settled.

The working checkout is older than the upgrade implementation. Code below was
read from the locally available `upstream/main` commit
`492bff6092b81b9c57417531ccfdd073ac1097f3`, dated 17 November 2026. No network
refresh or branch switch was performed. These are existing code observations,
not a claim about the newest upstream or a deployed environment:

- [Automatic preparation cleanup](https://github.com/openshift-online/gecko/blob/492bff6092b81b9c57417531ccfdd073ac1097f3/controllers/controlplaneupgrade/inline.go#L249)
  retains ownership, restores the observed version, then unlocks after a known
  pre-dispatch failure. Customer preparation failure leaves spec unchanged.
- [Installer dispatch boundary](https://github.com/openshift-online/gecko/blob/492bff6092b81b9c57417531ccfdd073ac1097f3/controllers/hc/upgrade.go#L30)
  persists `ControlPlaneUpgradeSubmitted=Unknown` before external writes, then
  sets it True after transport success. An error retains the uncertain boundary.
- [Transport Apply](https://github.com/openshift-online/gecko/blob/492bff6092b81b9c57417531ccfdd073ac1097f3/controllers/client/transport/firestore/client.go#L110)
  writes multiple Firestore desire documents and subsequently reads status.
  Its returned error does not prove that nothing was written.
- [Upgrade observation](https://github.com/openshift-online/gecko/blob/492bff6092b81b9c57417531ccfdd073ac1097f3/controllers/controlplaneupgrade/inline.go#L172)
  already maps an explicit release rejection to upgrade degradation.
  [Failure classification](https://github.com/openshift-online/gecko/blob/492bff6092b81b9c57417531ccfdd073ac1097f3/controllers/controlplaneupgrade/controlplaneupgrade_controller.go#L267)
  currently recognizes `ClusterVersionReleaseAccepted=False`; it deliberately
  does not treat every transient degradation as a terminal upgrade failure.
- [Release validation](https://github.com/openshift-online/gecko/blob/492bff6092b81b9c57417531ccfdd073ac1097f3/platform-api/api/private/v1/cluster_upgrade_validation.go#L133)
  allows resetting unapproved pending intent to the observed version, but locks
  accepted upgrades except for narrowly defined automatic cleanup.

## Minimal solution

### 1. Put the boundary before the transport write

The actual path is:

```text
Gecko prepares target
    -> persist dispatch-started boundary
    -> Firestore desires
    -> kube-applier updates HostedCluster
    -> HyperShift reconciles
    -> feedback returns to Gecko
```

The safe cancellation window ends at the durable dispatch-started transition.
It does not extend until HyperShift acknowledges the target. A pending desire
could still be delivered after Gecko reads an old HostedCluster version.

Use three operational outcomes:

1. **Known not dispatched:** preparation can stop. Restore an automatically
   selected version, or retain failed customer intent for correction.
2. **Dispatch started; result unknown:** keep the target locked, retry delivery
   of that same target, and reconcile feedback. Do not restore the old version.
3. **Delivery confirmed:** observe HyperShift progress, rejection, and completion.
   Do not restore the old version in response to a rollout error.

An absent Submitted condition alone is insufficient: check the current approved
attempt and any existing HyperShift rollout evidence, including legacy rollouts.

### 2. Handle failures according to ownership

**Before dispatch:** version resolution or manifest preparation can fail without
changing the control plane. For an automatic request, durably enter cancellation,
restore only the version owned by that automatic selection, and unlock only
after restoration succeeds. Preserve unrelated settings and the attempted target
and error for diagnosis. Do not turn failed automatic intent into customer intent
during recovery, or immediately select the same failed target in a retry loop.

For a customer request, keep `spec.release.version` as requested, report
`PreparationFailed`, and release only the approval lock after proving dispatch
never started. The customer can correct the request or reset it to the completed
version. Automatically overwriting customer intent would need an explicit product
decision. A temporary dependency failure should requeue with a waiting reason;
it should not automatically cancel an otherwise valid request.

**During transport:** a timeout, partial write, or status-read failure after Apply
begins is an uncertain outcome. Keep Submitted Unknown until confirmation is
recovered. Report that delivery could not be confirmed; do not call this a
HyperShift rejection. Retry idempotently against the same target.

**After delivery:** map current, target-correlated HyperShift feedback into the
existing public upgrade conditions. Keep observing even after an error is
reported: HyperShift may recover. A reported failure does not unlock a different
target or mark the attempt complete.

### 3. Reuse the existing condition types

The upgrade controller owns `ControlPlaneUpgradeAccepted`,
`ControlPlaneUpgradeProgressing`, `ControlPlaneUpgradeDegraded`, and
`status.controlPlaneUpgrade`. The HC installer owns Submitted, ResourcesApplied,
and the private HostedCluster feedback. Preserve one writer per condition.

Proposed condition behavior:

- **Preparation failed, cleanup complete:** Accepted=False,
  Progressing=False, Degraded=True; reason `PreparationFailed`. The automatic
  cleanup phase retains its existing lock until restoration completes.
- **Dispatch started:** Submitted=Unknown, reason `Dispatching`.
  A delivery error keeps this value and adds a safe message/reason such as
  `DispatchUnconfirmed`. Unknown means cancellation is unavailable.
- **Transport acknowledged:** Submitted=True, reason `Dispatched`. This means
  delivery through Gecko's transport, not that HyperShift accepted the release
  or that the upgrade succeeded.
- **HyperShift explicitly rejects the release:** Progressing=False,
  Degraded=True, reason `ReleaseNotAccepted`; retain the target and approval
  lock. Populate FailureReason/FailureMessage with the matching failure.
- **Feedback unavailable or uncorrelated:** Progressing=Unknown, reason
  `WaitingForHostedClusterFeedback`. Do not infer success or erase a known
  failure merely because the next read lacks feedback.
- **Recovery or completion:** update from affirmative matching feedback. Clear
  current failure fields and degradation when the reported failure has resolved.
  Mark completion only after the target completed and required health is known.

`ControlPlaneUpgradeAvailable` already means an upgrade opportunity, rather than
workload health. Keep actual availability on `HostedClusterAvailable`.

Publish a stable Gecko reason and a customer-safe summary of the source error.
Retain the original source condition/reason in private feedback or logs. Do not
copy arbitrary backend error strings, credentials, or internal addresses into
public messages.

### 4. Keep the first delivery small

Reuse Cluster, the existing controllers, and the current transport. No new
upgrade resource, rollback controller, or cancellation endpoint is needed for
the limited preparation-failure path. First determine which behavior is already
present on the refreshed implementation base; the remaining patch may mainly
cover uncertain delivery visibility, error recovery, and focused tests.

## Progressive upgrades and the maximum concurrent upgrades

Use the regional capacity contract in
[the regional rollout plan](regional-control-plane-rollout.md). This section
connects failure handling to that proposed coordinator; it does not claim the
coordinator is already implemented or enabled in this checkout.

- Reserve capacity before granting installation approval or starting dispatch.
  A request waiting for capacity remains pending and cannot dispatch. Automatic,
  customer, and supported administrative requests share the regional limit.
- Bind a reservation to the Cluster UID and upgrade attempt. Every retry of
  that attempt uses the same reservation. Counting HTTP calls, retries, worker
  threads, or only currently progressing HyperShift objects is insufficient.
- Once allocated, keep the slot through preparation, uncertain delivery,
  confirmed delivery, execution, and the agreed healthy completion rule. If a
  healthy soak is required by the regional contract, keep it through soak too.
- Release on proven pre-dispatch cancellation only after dispatch has been
  durably prevented and intent cleanup has finished. A preparation error before
  any reservation was allocated has no capacity to release.
- Keep the slot on a timeout, missing feedback, explicit release rejection, or
  stalled/degraded rollout after dispatch starts. An error condition reports a
  problem; it does not prove the attempt can no longer execute. Any later
  retirement requires the regional recovery protocol and proof that queued or
  delayed writes cannot restart it.
- Release exactly once after fresh, matching completion and affirmative health,
  or the proven pre-dispatch cancellation above. Then admit another eligible
  request using the existing fairness and source-specific eligibility rules.
- At zero capacity, or after lowering the limit below current occupancy, stop
  admitting new attempts. Keep observing and retrying already reserved attempts;
  they do not need another free slot. Never drop their reservations to fit the
  new limit.

For example, with a limit of **two** (illustrative, not a production default),
Cluster A awaiting delivery confirmation and Cluster B upgrading occupy both
slots. Cluster C waits. Retrying A still uses two slots in total. Reporting an
error for A still uses two. If B finishes healthy, its slot can be released and C
can start while A remains accounted for. A stuck attempt can therefore reduce
throughput; alert and recover it instead of silently exceeding the limit.

This limit bounds concurrency. Whether failures should also pause all new
admissions is a separate rollout policy decision; it is not implied by setting
the numeric maximum or by emitting a Cluster error condition.

## Detailed follow-up: cancellation of an accepted pending upgrade

If GCP-1360 requires a customer to cancel an already accepted upgrade before
dispatch, that extends the existing contract. Review the request representation
and validation before implementation. A version reset alone must not race the
installer or erase automatic source ownership.

Use the same Cluster as the serialization point:

```text
Prepared / approved
   | conditional transition       | conditional transition
   v                              v
Canceling                      DispatchStarted
   |                              |
restore automatic intent       same target only
or finalize requested cancel      |
   v                              v
Canceled                       Observing -> Complete
                                  |
                                  +-> Error reported -> Observing
```

Both transitions must compare the same persisted resource version and attempt.
Only one may win. A dispatcher that loses must re-read and must not Apply; a
cancel request that loses must report that dispatch has started. Prove the actual
storage backend enforces these conditional writes atomically; a cached read or
read-before-write check is insufficient.

For this expanded flow, add the minimum private attempt identity needed to bind
Cluster UID, source version, target version, channel/payload, and cancellation or
dispatch state. Preserve it across restarts. Conditions summarize the outcome;
they should not become an ambiguous replacement for attempt identity. Repeated
requests for the same version must not reuse old dispatch or completion evidence.

After DispatchStarted, do not retire or reuse the attempt on timeout. If future
requirements allow retirement while delayed external writers still exist, add
attempt/revision checks at the durable transport boundary before enabling it.
The current BulkWriter.Set path alone does not provide that guarantee.

Feedback should carry enough identity and freshness to distinguish the active
target/payload and HostedCluster incarnation from old status. Neither a recent
reconcile time nor LastTransitionTime alone proves freshness. Confirm target
completion with matching history and affirmative healthy/not-progressing
evidence; missing conditions are Unknown. Recovery must also clear stale
Degraded and FailureReason/FailureMessage consistently.

Keep transient health problems separate from explicit rejection. Surface useful
warnings without labeling all `Degraded=True` or `Succeeding=False` observations
as permanent failure. Any stall timeout needs a documented threshold and should
report a stall while retaining the target, rather than authorizing rollback.

## Delivery and acceptance

1. Refresh the implementation baseline and reconcile the ticket requirements.
   Review the limited behavior contract above and account for the catalog and
   dispatch-authorization changes in PR #664 before choosing the patch.
2. Complete the preparation/uncertain-delivery/condition path with focused tests.
   Include automatic versus customer intent, repeated reconciliation, and
   failure-to-recovery transitions.
3. Add broader customer cancellation only if required, with reviewed API
   semantics, actual conditional-write tests, and deterministic competing-worker
   tests. Do not claim it works merely because sequential unit tests pass.

Required scenarios include: known preparation failure with zero new-target
transport writes; cancellation versus dispatch where exactly one wins; crash
before and after the dispatch marker; transport success followed by a lost
acknowledgement; partial writes; stale previous-attempt feedback; explicit
HyperShift rejection; transient degradation; missing feedback; recovery clearing
an old error; and healthy completion. Release settings must stay locked through
uncertain delivery and post-dispatch failure.

Also test a full regional limit with one uncertain and one executing attempt:
retrying or reporting failure must not release or duplicate either reservation.
Proven pre-dispatch cancellation and healthy completion each release exactly
once. Zero/lowered limits block new admissions while existing retries continue.

For implementation, start with focused tests in `controllers/hc`,
`controllers/controlplaneupgrade`, and the transport. Add API validation and
generation checks if the contract changes. Run repository-wide formatting,
tests, lint, and whitespace checks before implementation handoff.

This design-only change does not run `make lint-fmt`, `make test`, or `make lint`:
no Go, generated API, chart, or runtime behavior was changed. Whitespace and
artifact checks are recorded in the accompanying handoff.
