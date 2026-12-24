import { parse } from "yaml";
import type { ProductionChangeInput } from "@/lib/types";

type Container = {
  name: string;
  resources?: {
    requests?: Record<string, string | number>;
    limits?: Record<string, string | number>;
  };
  env?: ProductionChangeInput["env_vars"];
};

export function deploymentApproval(
  original: string,
  edited: string,
  target: Pick<ProductionChangeInput, "cluster_id" | "namespace" | "resource_name">,
  kind: "prod_edit_compute" | "prod_edit_env",
): ProductionChangeInput {
  const before = parse(original);
  const after = parse(edited);
  if (after?.kind !== "Deployment" || after.metadata?.name !== target.resource_name ||
      (after.metadata?.namespace || target.namespace) !== target.namespace) {
    throw new Error("请在原 Deployment 上修改配置，保留资源名称和命名空间。");
  }
  const oldContainers: Container[] = before?.spec?.template?.spec?.containers ?? [];
  const containers: Container[] = after.spec?.template?.spec?.containers ?? [];
  const fields = (container: Container) => kind === "prod_edit_env" ? { env_vars: container.env ?? [] } : {
    cpu_request: String(container.resources?.requests?.cpu ?? ""),
    cpu_limit: String(container.resources?.limits?.cpu ?? ""),
    memory_request: String(container.resources?.requests?.memory ?? ""),
    memory_limit: String(container.resources?.limits?.memory ?? ""),
  };
  const changed = containers.filter((container) => {
    const previous = oldContainers.find(({ name }) => name === container.name);
    return previous && JSON.stringify(fields(previous)) !== JSON.stringify(fields(container));
  });
  if (changed.length !== 1) throw new Error("每张工单需要修改一个现有容器的 CPU/内存配额或环境变量。");
  return { ...target, kind, container: changed[0].name, ...fields(changed[0]) };
}
