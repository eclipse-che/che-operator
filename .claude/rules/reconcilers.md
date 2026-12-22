# Reconciler Rules

- Every component reconciler implements the `Reconcilable` interface (`pkg/reconciler/reconcile_manager.go`):
  `Reconcile()` and `Finalize()`. Component reconcilers live in `pkg/reconciler/<component>/`.
- `Reconcile()` returns `(result, done, err)` — return `done=true` only when the component is fully reconciled.
  The pipeline stops at the first `done=false`. Set `RequeueAfter` in `result` only together with a nil error
  (e.g. `done=false` while waiting for an object to become ready): controller-runtime ignores `result` when an
  error is returned and requeues with exponential backoff instead.
- The CheCluster controller watches operator-managed `ClusterRole`s and `ClusterRoleBinding`s (labeled
  `app.kubernetes.io/part-of=che.eclipse.org` and `app.kubernetes.io/managed-by=<flavor>-operator`), so a change
  or deletion triggers a reconcile even though they cannot be owned by the CheCluster. Label new cluster-scoped
  objects with `chelabels.GetStandardLabels(component)` and add a watch in `SetupWithManager` for any other
  cluster-scoped kind.
- Structure `Reconcile()` as a thin wrapper over a `syncAll(cheCtx)` method that calls one `sync<Resource>` method
  per resource, and `Finalize()` as a wrapper over `deleteAll(cheCtx)` — see
  `pkg/reconciler/dashboard/dashboard_reconciler.go` for an example.
- `Finalize()` returns only `error` — return `nil` when cleanup succeeded. `FinalizeAll` runs all finalizers even
  if one fails and joins the errors; failed finalizers are retried on the next reconcile, so `Finalize` must be
  idempotent.
- Registration order in `controllers/che/checluster_controller.go` matters — reconcilers run sequentially and may
  depend on earlier ones having completed.
- All reconcilers receive `CheContext` (`pkg/common/chetypes/types.go`) — use its `ClusterAPI` clients for k8s
  operations, not standalone clients.
- Some reconcilers are OpenShift-only (consolelink, container-capabilities) — guard with
  `infrastructure.IsOpenShift()`.
- The usernamespace controller (`controllers/usernamespace/`) is a separate controller, not a `Reconcilable` — it
  has its own `Reconcile(ctx, req)` method and manages per-user namespace resources.
