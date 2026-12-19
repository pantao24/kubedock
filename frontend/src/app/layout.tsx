import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "KubeDock — K8s Native CI/CD Platform",
  description: "Lightweight Kubernetes-native CI/CD console with visual DAG pipelines and Blue-Green / Canary deployments.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="zh-CN" className="dark">
      <body className="min-h-screen antialiased">{children}</body>
    </html>
  );
}
