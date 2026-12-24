"use client";

import { useEffect, useState } from "react";
import { rbacRequest } from "@/lib/api";
import type { ClusterConfig } from "@/lib/types";

export default function BuildClusterSelect({ value, onChange }: {
  value: number;
  onChange: (value: number) => void;
}) {
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  const [error, setError] = useState(false);
  useEffect(() => {
    rbacRequest<{ clusters: ClusterConfig[] }>("clusters")
      .then((data) => setClusters(data.clusters ?? []))
      .catch(() => setError(true));
  }, []);
  return (
    <label className="block text-xs text-slate-300">
      构建集群
      <select value={value} onChange={(event) => onChange(Number(event.target.value))}
        className="ml-2 rounded-lg border border-slate-700 bg-slate-900 p-2">
        <option value={0}>默认本机/主集群</option>
        {value !== 0 && !clusters.some((cluster) => cluster.id === value) && <option value={value}>集群 #{value}</option>}
        {clusters.map((cluster) => <option key={cluster.id} value={cluster.id}>{cluster.name}</option>)}
      </select>
      {error && <span className="ml-2 text-rose-400">无法加载构建集群</span>}
    </label>
  );
}
