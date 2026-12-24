import Link from "next/link";
import { ArrowRight, KeyRound } from "lucide-react";
import Panel from "@/components/SettingsPanel";

const tabs = { registries: "镜像仓库", git: "Git 凭据", notifications: "通知渠道" };

export default async function Page({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  const { tab } = await searchParams;
  const section = tab && Object.hasOwn(tabs, tab) ? tab : "registries";
  return <div className="space-y-5">
    <h1 className="text-2xl font-semibold text-white">外部连接器</h1>

    {/* Identity Source Integration Callout */}
    <section
      aria-label="企业身份源接入引导"
      className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-sky-500/30 bg-sky-500/10 p-4"
    >
      <div className="flex items-start gap-3">
        <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-sky-500/20 text-sky-300">
          <KeyRound className="h-4.5 w-4.5" aria-hidden="true" />
        </div>
        <div>
          <h2 className="text-sm font-semibold text-white">
            需要对接企业 LDAP / AD 域、OA（飞书·钉钉·企微·SCIM）或 OIDC 单点登录？
          </h2>
          <p className="mt-0.5 text-xs text-slate-300">
            企业账号目录同步与 SSO 认证归属「身份与权限 (IAM) → 身份源与同步」统一管理，支持连接测试、Dry-Run 预览与离职自动禁用。
          </p>
        </div>
      </div>
      <Link
        href="/admin/iam/sources"
        className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-sky-400"
      >
        前往配置身份源
        <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
      </Link>
    </section>

    <nav className="flex flex-wrap gap-3" aria-label="连接器类型">
      {Object.entries(tabs).map(([key, label]) => <Link key={key} href={`?tab=${key}`}
        aria-current={section === key ? "page" : undefined}
        className={`rounded-lg px-3 py-2 text-sm ${section === key ? "bg-sky-500/20 text-sky-300" : "text-slate-400"}`}>{label}</Link>)}
    </nav>
    <Panel key={section} section={section} />
  </div>;
}
