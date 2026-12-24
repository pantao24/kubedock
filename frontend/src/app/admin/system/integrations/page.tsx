import Link from "next/link";
import Panel from "@/components/SettingsPanel";

const tabs = { registries: "镜像仓库", git: "Git 凭据", notifications: "通知渠道" };

export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  const { tab } = await searchParams;
  const section = tab && Object.hasOwn(tabs, tab) ? tab : "registries";
  return <div className="space-y-5">
    <h1 className="text-2xl font-semibold text-white">外部连接器</h1>
    <nav className="flex flex-wrap gap-3" aria-label="连接器类型">
      {Object.entries(tabs).map(([key, label]) => <Link key={key} href={`?tab=${key}`}
        aria-current={section === key ? "page" : undefined}
        className={`rounded-lg px-3 py-2 text-sm ${section === key ? "bg-sky-500/20 text-sky-300" : "text-slate-400"}`}>{label}</Link>)}
    </nav>
    <Panel key={section} section={section} />
  </div>;
}
