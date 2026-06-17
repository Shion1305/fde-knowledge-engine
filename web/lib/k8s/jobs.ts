import type { V1Job, V1Pod } from "@kubernetes/client-node";
import { getK8s, k8sConfig, type K8sConfig } from "./client";

// Job orchestration for codex-driven research and device-code login.
//
// The web app launches one throwaway K8s Job per research request and per
// codex-login, mounting the shared CODEX_HOME PVC. Because that PVC is
// ReadWriteOnce (the cluster has no RWX storage), at most ONE Job that mounts it
// may be active at a time — otherwise a second Pod attaching the volume on (or
// even the same) node raises a Multi-Attach error. We enforce that here by
// refusing to create a new CODEX_HOME Job while another is still active
// (selected by the `LABEL_CODEX_HOME` label).

// Labels stamped on every Job we create.
export const LABEL_PART_OF = "app.kubernetes.io/part-of";
export const PART_OF = "fde-knowledge-engine";
// Marks a Job that mounts the CODEX_HOME PVC (the serialization key).
export const LABEL_CODEX_HOME = "fde.shion1305.com/codex-home";
// Distinguishes research vs codex-login Jobs.
export const LABEL_JOB_KIND = "fde.shion1305.com/job-kind";

export type JobKind = "research" | "codex-login";

const CODEX_HOME_PATH = "/codex-home";
// research can run long; codex-login is short but waits for human approval.
const TTL_AFTER_FINISHED_SECONDS = 1800; // 30m: leave logs around, then GC.
const ACTIVE_DEADLINE_RESEARCH = 1800; // 30m hard cap on a research run.
const ACTIVE_DEADLINE_LOGIN = 900; // 15m to approve the device code.

export interface JobSummary {
  name: string;
  kind: JobKind | null;
  // "pending" | "running" | "succeeded" | "failed" | "unknown"
  phase: JobPhase;
  startedAt?: string;
  completedAt?: string;
}

export type JobPhase =
  | "pending"
  | "running"
  | "succeeded"
  | "failed"
  | "unknown";

export class CodexHomeBusyError extends Error {
  constructor(public readonly active: JobSummary) {
    super(
      `a CODEX_HOME job is already active (${active.name}, ${active.phase}); ` +
        `research and codex-login run one at a time`,
    );
    this.name = "CodexHomeBusyError";
  }
}

// buildJob renders the V1Job for one task. `args` are the CLI args after the
// `fde-knowledge-engine` entrypoint, e.g. ["research", "<freetext>"] or
// ["codex-login"]. `name` must be a unique, DNS-1123 Job name.
export function buildJob(
  cfg: K8sConfig,
  name: string,
  kind: JobKind,
  args: string[],
): V1Job {
  const activeDeadline =
    kind === "codex-login" ? ACTIVE_DEADLINE_LOGIN : ACTIVE_DEADLINE_RESEARCH;
  return {
    apiVersion: "batch/v1",
    kind: "Job",
    metadata: {
      name,
      namespace: cfg.namespace,
      labels: {
        [LABEL_PART_OF]: PART_OF,
        [LABEL_CODEX_HOME]: "true",
        [LABEL_JOB_KIND]: kind,
      },
    },
    spec: {
      backoffLimit: 0, // do not retry; a failed research/login is surfaced as-is.
      ttlSecondsAfterFinished: TTL_AFTER_FINISHED_SECONDS,
      activeDeadlineSeconds: activeDeadline,
      template: {
        metadata: {
          labels: {
            [LABEL_PART_OF]: PART_OF,
            [LABEL_CODEX_HOME]: "true",
            [LABEL_JOB_KIND]: kind,
          },
        },
        spec: {
          restartPolicy: "Never",
          // The runner image is built amd64-only (the codex release we bundle is
          // x86_64-musl); pin the Job to an amd64 node so it cannot be scheduled
          // onto an incompatible node and fail at image pull/exec.
          nodeSelector: { "kubernetes.io/arch": "amd64" },
          // The PVC is provisioned on the ssd node; fsGroup makes the mounted
          // volume group-writable by the runner's non-root uid/gid (1001).
          securityContext: { fsGroup: 1001 },
          containers: [
            {
              name: "runner",
              image: cfg.runnerImage,
              imagePullPolicy: "Always",
              args,
              env: [
                {
                  name: "DATABASE_URL",
                  valueFrom: {
                    secretKeyRef: {
                      name: cfg.dbSecretName,
                      key: cfg.dbSecretKey,
                    },
                  },
                },
                { name: "CODEX_HOME", value: CODEX_HOME_PATH },
                // The Job/container IS the isolation boundary; a non-privileged
                // container cannot reliably create codex's nested OS sandbox
                // (bwrap/Landlock), so research runs codex with full access
                // inside it. codex-login does not run codex exec, but the value
                // is harmless there. See internal/research/codex.go.
                ...(kind === "research"
                  ? [{ name: "FDE_CODEX_SANDBOX_MODE", value: "danger-full-access" }]
                  : []),
              ],
              volumeMounts: [
                { name: "codex-home", mountPath: CODEX_HOME_PATH },
              ],
              resources: {
                requests: { cpu: "100m", memory: "256Mi" },
                limits: { cpu: "2", memory: "2Gi" },
              },
            },
          ],
          volumes: [
            {
              name: "codex-home",
              persistentVolumeClaim: { claimName: cfg.codexHomePvc },
            },
          ],
        },
      },
    },
  };
}

// jobPhase derives a coarse phase from a V1Job's status.
export function jobPhase(job: V1Job): JobPhase {
  const s = job.status;
  if (!s) return "pending";
  if (s.succeeded && s.succeeded > 0) return "succeeded";
  if (s.failed && s.failed > 0) return "failed";
  if (s.active && s.active > 0) return "running";
  // No active/succeeded/failed yet: the Job exists but no Pod is running.
  return "pending";
}

function toSummary(job: V1Job): JobSummary {
  const labels = job.metadata?.labels ?? {};
  return {
    name: job.metadata?.name ?? "",
    kind: (labels[LABEL_JOB_KIND] as JobKind) ?? null,
    phase: jobPhase(job),
    startedAt: job.status?.startTime
      ? new Date(job.status.startTime).toISOString()
      : undefined,
    completedAt: job.status?.completionTime
      ? new Date(job.status.completionTime).toISOString()
      : undefined,
  };
}

// activeCodexHomeJob returns the currently-active CODEX_HOME Job, or null. A Job
// is "active" if it is pending or running (i.e. not yet succeeded/failed).
export async function activeCodexHomeJob(): Promise<JobSummary | null> {
  const cfg = k8sConfig();
  const { batch } = getK8s();
  const res = await batch.listNamespacedJob({
    namespace: cfg.namespace,
    labelSelector: `${LABEL_CODEX_HOME}=true`,
  });
  for (const job of res.items) {
    const phase = jobPhase(job);
    if (phase === "pending" || phase === "running") {
      return toSummary(job);
    }
  }
  return null;
}

// LOCK_LEASE_NAME is the fixed-name Lease that serializes CODEX_HOME Jobs. The
// API server makes `create` of a fixed name atomic — the second concurrent
// create gets 409 AlreadyExists — so it is a true mutex, unlike a
// list-then-create check (which has a TOCTOU window where two requests both see
// "no active job" and both create a Job that then Multi-Attach the RWO PVC).
const LOCK_LEASE_NAME = "codex-home-lock";

// createCodexHomeJob creates a research/codex-login Job under an atomic lock so
// at most one CODEX_HOME Job exists at a time (the PVC is ReadWriteOnce).
// Returns the created Job's name. Throws CodexHomeBusyError if another Job holds
// the lock.
export async function createCodexHomeJob(
  name: string,
  kind: JobKind,
  args: string[],
): Promise<string> {
  const cfg = k8sConfig();
  const { batch } = getK8s();

  // Acquire the lock first (atomic create-or-409). The lock holder is this Job.
  await acquireCodexHomeLock(name);

  try {
    const body = buildJob(cfg, name, kind, args);
    const created = await batch.createNamespacedJob({
      namespace: cfg.namespace,
      body,
    });
    const jobName = created.metadata?.name ?? name;
    // Tie the lock's lifetime to the Job: when the Job is GC'd
    // (ttlSecondsAfterFinished) the Lease is cascade-deleted, releasing the lock.
    await ownLockByJob(created).catch(() => {
      // Non-fatal: if we cannot set the owner ref, the next acquire reclaims the
      // lock as stale (its holder Job will be gone). The Job still ran.
    });
    return jobName;
  } catch (err) {
    // Job create failed — release the lock so the namespace is not wedged.
    await releaseCodexHomeLock().catch(() => {});
    throw err;
  }
}

// acquireCodexHomeLock creates the lock Lease, recording `holder` (the Job name)
// as its holderIdentity. If the Lease already exists it reclaims it when the
// holder Job is gone/finished, otherwise throws CodexHomeBusyError.
async function acquireCodexHomeLock(holder: string): Promise<void> {
  // First attempt. If it conflicts, try to reclaim a stale lock and retry once.
  // The retry can ALSO conflict (a concurrent request reclaimed+created in the
  // gap); in that case the lock is genuinely held now, so report busy rather
  // than leaking a raw ApiException.
  if (await tryCreateLock(holder)) return;

  const reclaimed = await reclaimStaleLock();
  if (!reclaimed) throw await busyError();

  if (await tryCreateLock(holder)) return;
  // Lost the reclaim race to another request — it now holds the lock.
  throw await busyError();
}

// tryCreateLock attempts to create the lock Lease. Returns true on success,
// false if it already exists (409). Other errors propagate.
async function tryCreateLock(holder: string): Promise<boolean> {
  const cfg = k8sConfig();
  const { coordination } = getK8s();
  try {
    await coordination.createNamespacedLease({
      namespace: cfg.namespace,
      body: {
        metadata: {
          name: LOCK_LEASE_NAME,
          namespace: cfg.namespace,
          labels: { [LABEL_PART_OF]: PART_OF },
        },
        spec: { holderIdentity: holder },
      },
    });
    return true;
  } catch (err) {
    if (isConflict(err)) return false;
    throw err;
  }
}

// busyError builds a CodexHomeBusyError naming the active Job when one is found.
async function busyError(): Promise<CodexHomeBusyError> {
  const active = await activeCodexHomeJob();
  return new CodexHomeBusyError(
    active ?? { name: LOCK_LEASE_NAME, kind: null, phase: "running" },
  );
}

// reclaimStaleLock deletes the lock Lease if its holder Job no longer exists or
// has finished (so a crashed/never-created Job does not wedge the namespace).
// Returns true if it deleted a stale lock, false if the lock is still held.
async function reclaimStaleLock(): Promise<boolean> {
  const cfg = k8sConfig();
  const { coordination } = getK8s();
  let lease;
  try {
    lease = await coordination.readNamespacedLease({
      name: LOCK_LEASE_NAME,
      namespace: cfg.namespace,
    });
  } catch (err) {
    if (isNotFound(err)) return true; // already gone
    throw err;
  }
  const holder = lease.spec?.holderIdentity;
  if (holder) {
    const job = await getJob(holder);
    if (job && (job.phase === "pending" || job.phase === "running")) {
      return false; // genuinely held
    }
  }
  // Stale (no holder, or holder Job missing/finished) — release it.
  await releaseCodexHomeLock();
  return true;
}

// ownLockByJob sets the lock Lease's ownerReference to the given Job so the
// Lease is cascade-deleted when the Job is removed.
async function ownLockByJob(job: V1Job): Promise<void> {
  const cfg = k8sConfig();
  const { coordination } = getK8s();
  const uid = job.metadata?.uid;
  const name = job.metadata?.name;
  if (!uid || !name) return;
  const lease = await coordination.readNamespacedLease({
    name: LOCK_LEASE_NAME,
    namespace: cfg.namespace,
  });
  lease.metadata = lease.metadata ?? {};
  lease.metadata.ownerReferences = [
    {
      apiVersion: "batch/v1",
      kind: "Job",
      name,
      uid,
      controller: false,
      blockOwnerDeletion: false,
    },
  ];
  await coordination.replaceNamespacedLease({
    name: LOCK_LEASE_NAME,
    namespace: cfg.namespace,
    body: lease,
  });
}

// releaseCodexHomeLock deletes the lock Lease (no-op if already gone).
async function releaseCodexHomeLock(): Promise<void> {
  const cfg = k8sConfig();
  const { coordination } = getK8s();
  try {
    await coordination.deleteNamespacedLease({
      name: LOCK_LEASE_NAME,
      namespace: cfg.namespace,
    });
  } catch (err) {
    if (!isNotFound(err)) throw err;
  }
}

// getJob fetches one Job's summary, or null if it no longer exists (e.g. GC'd).
export async function getJob(name: string): Promise<JobSummary | null> {
  const cfg = k8sConfig();
  const { batch } = getK8s();
  try {
    const job = await batch.readNamespacedJob({ name, namespace: cfg.namespace });
    return toSummary(job);
  } catch (err) {
    if (isNotFound(err)) return null;
    throw err;
  }
}

// listJobs returns recent research/codex-login Jobs (newest first by start time).
export async function listJobs(kind?: JobKind): Promise<JobSummary[]> {
  const cfg = k8sConfig();
  const { batch } = getK8s();
  const selector = kind
    ? `${LABEL_PART_OF}=${PART_OF},${LABEL_JOB_KIND}=${kind}`
    : `${LABEL_PART_OF}=${PART_OF}`;
  const res = await batch.listNamespacedJob({
    namespace: cfg.namespace,
    labelSelector: selector,
  });
  return res.items
    .map(toSummary)
    .sort((a, b) => (b.startedAt ?? "").localeCompare(a.startedAt ?? ""));
}

// podForJob finds the Pod a Job spawned (Jobs label their Pods job-name=<name>).
async function podForJob(jobName: string): Promise<V1Pod | null> {
  const cfg = k8sConfig();
  const { core } = getK8s();
  const res = await core.listNamespacedPod({
    namespace: cfg.namespace,
    labelSelector: `job-name=${jobName}`,
  });
  // Newest Pod (backoffLimit=0 means there is normally exactly one).
  const pods = res.items.sort((a, b) =>
    (b.metadata?.creationTimestamp
      ? new Date(b.metadata.creationTimestamp).getTime()
      : 0) -
    (a.metadata?.creationTimestamp
      ? new Date(a.metadata.creationTimestamp).getTime()
      : 0),
  );
  return pods[0] ?? null;
}

// jobLogs returns the runner Pod's stdout for a Job, or "" if the Pod is not yet
// scheduled. `tailLines` caps the volume; omit for the whole log.
export async function jobLogs(
  jobName: string,
  tailLines?: number,
): Promise<string> {
  const cfg = k8sConfig();
  const { core } = getK8s();
  const pod = await podForJob(jobName);
  const podName = pod?.metadata?.name;
  if (!podName) return "";
  try {
    const log = await core.readNamespacedPodLog({
      name: podName,
      namespace: cfg.namespace,
      container: "runner",
      tailLines,
    });
    // The client returns the body as a string.
    return typeof log === "string" ? log : String(log ?? "");
  } catch (err) {
    // 404: pod gone. 400: pod not started yet ("container is waiting to start:
    // ContainerCreating"). Both mean "no logs yet", not a real error — the
    // device-code poller hits the 400 case for the first few seconds.
    if (isNotFound(err) || isBadRequest(err)) return "";
    throw err;
  }
}

// httpStatus extracts the HTTP status from a thrown client error. In
// @kubernetes/client-node v1.x an ApiException carries it as `.code`; older
// shapes used `.statusCode` or a nested `.body.code`, all of which we tolerate.
function httpStatus(err: unknown): number | undefined {
  const e = err as {
    code?: number;
    statusCode?: number;
    body?: { code?: number };
  };
  return e?.code ?? e?.statusCode ?? e?.body?.code;
}

function isNotFound(err: unknown): boolean {
  return httpStatus(err) === 404;
}

function isConflict(err: unknown): boolean {
  return httpStatus(err) === 409;
}

// isBadRequest detects the 400 readNamespacedPodLog returns while a pod is still
// ContainerCreating. Some client/transport paths surface the 400 only in the
// error message body rather than as a numeric code, so we check both.
function isBadRequest(err: unknown): boolean {
  if (httpStatus(err) === 400) return true;
  const msg = err instanceof Error ? err.message : String(err);
  return (
    msg.includes("HTTP-Code: 400") ||
    msg.includes("ContainerCreating") ||
    msg.includes("waiting to start")
  );
}
