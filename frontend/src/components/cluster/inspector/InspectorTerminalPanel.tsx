import PodExecTerminal from "@/components/PodExecTerminal";
import { ClusterPodInfo } from "@/lib/types";

interface Props {
  clusterId: string;
  target: { kind: "Pod"; data: ClusterPodInfo; };
  container: string;
}

export default function InspectorTerminalPanel({ clusterId, target, container }: Props) {
  return (
    <PodExecTerminal
      clusterId={clusterId}
      namespace={target.data.namespace}
      podName={target.data.name}
      containers={target.data.containers}
      initialContainer={container}
      podPhase={target.data.phase}
    />
  );
}
