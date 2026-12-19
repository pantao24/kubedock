export type Strategy = "rolling" | "blue_green" | "canary";

export type StepStatus =
  | "pending"
  | "running"
  | "waiting_approval"
  | "succeeded"
  | "failed"
  | "rejected"
  | "skipped"
  | "canceled";

export interface StepState {
  key: string;
  name: string;
  type: "container" | "kaniko_build" | "approval" | "k8s_deploy";
  depends_on: string[];
  layer: number;
  status: StepStatus;
  error?: string;
  started_at?: string;
  finished_at?: string;
}

export interface EnvState {
  code: string;
  name: string;
  cluster: string;
  namespace: string;
  strategy: Strategy;
  active_color: string;
  current_image: string;
  replicas: number;
  require_approve: boolean;
}

export interface AppSummary {
  id: number;
  code: string;
  name: string;
  repo_url: string;
  default_branch: string;
  image_repository: string;
  registry_type: string;
  environments: EnvState[];
}

export interface Artifact {
  id: number;
  app_code: string;
  run_id: number;
  tag: string;
  full_image: string;
  digest: string;
  branch: string;
  commit: string;
  created_at: string;
}

export interface ReleaseRecord {
  id: number;
  app_code: string;
  environment: string;
  strategy: Strategy;
  action: "deploy" | "rollback";
  image: string;
  previous_image: string;
  active_color: string;
  status: string;
  rendered_yaml: string;
  created_at: string;
}

export interface PipelineRun {
  id: number;
  run_number: number;
  app_code: string;
  branch: string;
  commit: string;
  strategy: Strategy;
  status: string;
  steps: StepState[];
  artifact?: Artifact;
  rendered_yaml?: string;
  created_at: string;
  finished_at?: string;
}

export interface LogRecord {
  seq: number;
  level: string;
  message: string;
  timestamp: string;
}

export const API_BASE =
  process.env.NEXT_PUBLIC_API_BASE || "http://localhost:8080/api/v1";
