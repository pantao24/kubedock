import { ToastProvider } from "@/components/ui/ToastProvider";
import { ConfirmProvider } from "@/components/ui/ConfirmDialog";
import type { Metadata } from "next";
import "./globals.css";
import AppShell from "@/components/AppShell";
import { ThemeProvider } from "@/components/ThemeProvider";
import { GovernanceProvider } from "@/components/UserContext";

export const metadata: Metadata = {
  title: "KubeDock — Kubernetes-Native CI/CD Platform",
  description:
    "Lightweight Kubernetes-native CI/CD platform with visual DAG pipelines, real-time SSE logs, cluster ops console, and Rolling / Blue-Green / Canary deployments.",
};

const themeInitScript = `
(function() {
  try {
    var saved = localStorage.getItem('kubedock-theme');
    if (saved === 'light' || saved === 'dark') {
      document.documentElement.dataset.theme = saved;
    } else {
      var prefersLight = window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
      document.documentElement.dataset.theme = prefersLight ? 'light' : 'dark';
    }
  } catch (e) {
    document.documentElement.dataset.theme = 'dark';
  }
})();
`;

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html
      lang="zh-CN"
      data-theme="dark"
      suppressHydrationWarning
    >
      <head>
        <script dangerouslySetInnerHTML={{ __html: themeInitScript }} />
      </head>
      <body className="font-sans antialiased">
        <ThemeProvider>
          <GovernanceProvider>
            <ToastProvider><ConfirmProvider><AppShell>{children}</AppShell></ConfirmProvider></ToastProvider>
          </GovernanceProvider>
        </ThemeProvider>
      </body>
    </html>
  );
}
