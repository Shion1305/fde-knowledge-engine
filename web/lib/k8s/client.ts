import {
  KubeConfig,
  BatchV1Api,
  CoreV1Api,
  CoordinationV1Api,
} from "@kubernetes/client-node";

// Kubernetes client singletons for the web app's Job orchestration.
//
// The web Pod runs with the `web-job-creator` ServiceAccount (see
// k8s-GitOps/fde-knowledge-engine/rbac.yaml), so we load the in-cluster config
// (the mounted SA token + CA). In local dev (outside a cluster) we fall back to
// the default kubeconfig so the routes can be exercised against a dev cluster;
// callers that have no cluster at all will get a clear error from the API call.
//
// The clients are cached on globalThis to survive Next.js hot-reload and to
// avoid rebuilding the TLS config on every request (same pattern as
// lib/db/index.ts).

declare global {
  // eslint-disable-next-line no-var
  var __fdeK8s: K8sClients | undefined;
}

export interface K8sClients {
  batch: BatchV1Api;
  core: CoreV1Api;
  coordination: CoordinationV1Api;
}

export function getK8s(): K8sClients {
  if (globalThis.__fdeK8s) return globalThis.__fdeK8s;

  const kc = new KubeConfig();
  // Prefer in-cluster (the SA token); loadFromDefault handles that AND a local
  // kubeconfig, so it works both in the Pod and in dev.
  kc.loadFromDefault();

  const clients: K8sClients = {
    batch: kc.makeApiClient(BatchV1Api),
    core: kc.makeApiClient(CoreV1Api),
    coordination: kc.makeApiClient(CoordinationV1Api),
  };
  globalThis.__fdeK8s = clients;
  return clients;
}

// k8sConfig resolves the Job-orchestration settings from the environment. These
// are set on the web Deployment (k8s-GitOps/fde-knowledge-engine/deployment.yaml)
// so the names are never hardcoded across repos.
export interface K8sConfig {
  namespace: string;
  runnerImage: string;
  codexHomePvc: string;
  dbSecretName: string;
  dbSecretKey: string;
}

export function k8sConfig(): K8sConfig {
  const namespace = process.env.FDE_JOB_NAMESPACE;
  const runnerImage = process.env.FDE_RUNNER_IMAGE;
  if (!namespace || !runnerImage) {
    throw new Error(
      "Job orchestration is not configured: set FDE_JOB_NAMESPACE and " +
        "FDE_RUNNER_IMAGE (these are provided by the web Deployment in-cluster).",
    );
  }
  return {
    namespace,
    runnerImage,
    codexHomePvc: process.env.FDE_CODEX_HOME_PVC ?? "codex-home",
    dbSecretName: process.env.FDE_DB_SECRET_NAME ?? "fde-knowledge-engine-db-credentials",
    dbSecretKey: process.env.FDE_DB_SECRET_KEY ?? "DATABASE_URL",
  };
}
