"use client";
import { createPortal } from "react-dom";

import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Maximize2,
  Minimize2,
  PlugZap,
  RefreshCw,
  ShieldAlert,
  Terminal,
  Trash2,
  Unplug,
} from "lucide-react";
import "@xterm/xterm/css/xterm.css";
import ProductionApproval, { useToast } from "./ProductionApproval";
import type { ProductionChangeInput } from "@/lib/types";
import { apiFetch, requiresApproval } from "@/lib/api";
import { API_BASE } from "@/lib/types";

interface Props {
  clusterId: string;
  namespace: string;
  podName: string;
  containers: string[];
  initialContainer?: string;
  podPhase?: string;
}

type ConnState = "idle" | "connecting" | "connected" | "disconnected" | "error";

const PROTECTED_NS = new Set(["kube-system", "kube-public", "kube-node-lease"]);

function buildExecWebSocketURL(wsPath: string, ticket: string): string {
  const envBase = process.env.NEXT_PUBLIC_WS_BASE?.trim();
  const query = `?ticket=${encodeURIComponent(ticket)}`;
  if (envBase) {
    return `${envBase.replace(/\/$/, "")}${wsPath}${query}`;
  }
  if (typeof window === "undefined") {
    return `ws://localhost:8080${wsPath}${query}`;
  }
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  // Next.js dev server on :3000 proxies HTTP/SSE via rewrites() but does not upgrade WebSockets;
  // connect directly to the local Go API port :8080 using the short-lived single-use ticket.
  if (window.location.port === "3000" && (window.location.hostname === "localhost" || window.location.hostname === "127.0.0.1")) {
    return `${proto}//${window.location.hostname}:8080${wsPath}${query}`;
  }
  return `${proto}//${window.location.host}${wsPath}${query}`;
}

export default function PodExecTerminal({
  clusterId,
  namespace,
  podName,
  containers,
  initialContainer,
  podPhase,
}: Props) {
  const [container, setContainer] = useState(initialContainer || containers[0] || "");
  const [shell, setShell] = useState<"auto" | "sh" | "bash">("auto");
  const [state, setState] = useState<ConnState>("idle");
  const [approval, setApproval] = useState<ProductionChangeInput>();
  const { toast, notify } = useToast();
  const [execUntil, setExecUntil] = useState<number>();
  const [remaining, setRemaining] = useState(0);
  useEffect(() => {
    if (!execUntil) return;
    const update = () => setRemaining(Math.max(0, Math.ceil((execUntil - Date.now()) / 1000)));
    update();
    const timer = window.setInterval(update, 1000);
    return () => window.clearInterval(timer);
  }, [execUntil]);
  const [statusNote, setStatusNote] = useState("");
  const [fullscreen, setFullscreen] = useState(false);

  const hostRef = useRef<HTMLDivElement | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const termRef = useRef<import("@xterm/xterm").Terminal | null>(null);
  const fitRef = useRef<import("@xterm/addon-fit").FitAddon | null>(null);
  const sessionSeqRef = useRef(0);

  const isProtected = PROTECTED_NS.has(namespace);

  useEffect(() => {
    setContainer(initialContainer || containers[0] || "");
  }, [initialContainer, containers, namespace, podName]);

  const sendResize = useCallback(() => {
    const ws = wsRef.current;
    const term = termRef.current;
    const fit = fitRef.current;
    if (!term || !fit) return;
    try {
      fit.fit();
      if (ws && ws.readyState === WebSocket.OPEN && term.cols > 0 && term.rows > 0) {
        ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
      }
    } catch {
      // Ignore transient layout measurements while animating
    }
  }, []);

  const disconnect = useCallback((silent = false) => {
    sessionSeqRef.current += 1;
    if (wsRef.current) {
      const ws = wsRef.current;
      wsRef.current = null;
      try {
        ws.close();
      } catch {
        // ignore
      }
    }
    if (!silent) {
      setState("disconnected");
      setStatusNote("已主动断开终端会话");
      termRef.current?.writeln("\r\n\x1b[33m[KubeDock] 已断开容器终端连接\x1b[0m");
    }
  }, []);

  const connect = useCallback(async () => {
    if (isProtected) return;
    const mySeq = ++sessionSeqRef.current;

    if (wsRef.current) {
      try {
        wsRef.current.close();
      } catch {
        // ignore
      }
      wsRef.current = null;
    }

    setState("connecting");
    setStatusNote("正在申请 30s 一次性安全票据...");

    // Ensure xterm is initialized in DOM
    if (!termRef.current && hostRef.current) {
      const [{ Terminal: XTerm }, { FitAddon }] = await Promise.all([
        import("@xterm/xterm"),
        import("@xterm/addon-fit"),
      ]);
      if (mySeq !== sessionSeqRef.current || !hostRef.current) return;

      const term = new XTerm({
        cursorBlink: true,
        fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace',
        fontSize: 12.5,
        lineHeight: 1.35,
        scrollback: 3000,
        theme: {
          background: "#070b14",
          foreground: "#e2e8f0",
          cursor: "#38bdf8",
          cursorAccent: "#070b14",
          selectionBackground: "rgba(37, 99, 235, 0.35)",
          black: "#0f172a",
          red: "#fb7185",
          green: "#34d399",
          yellow: "#fbbf24",
          blue: "#38bdf8",
          magenta: "#c084fc",
          cyan: "#22d3ee",
          white: "#e2e8f0",
          brightBlack: "#475569",
          brightRed: "#fda4af",
          brightGreen: "#6ee7b7",
          brightYellow: "#fde68a",
          brightBlue: "#7dd3fc",
          brightMagenta: "#d8b4fe",
          brightCyan: "#67e8f9",
          brightWhite: "#f8fafc",
        },
      });
      const fit = new FitAddon();
      term.loadAddon(fit);
      term.open(hostRef.current);
      fit.fit();

      term.onData((data) => {
        const activeWs = wsRef.current;
        if (activeWs && activeWs.readyState === WebSocket.OPEN) {
          activeWs.send(JSON.stringify({ type: "input", data }));
        }
      });

      termRef.current = term;
      fitRef.current = fit;
    }

    const term = termRef.current;
    if (!term) return;
    term.clear();
    term.writeln(
      `\x1b[36m[KubeDock]\x1b[0m 正在连接 \x1b[1m${namespace}/${podName}\x1b[0m (容器: ${
        container || "默认"
      }, Shell: ${shell})...`
    );

    try {
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(
          podName
        )}/exec-ticket`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ container, shell }),
        }
      );
      const data = await res.json().catch(() => ({}));
      if (mySeq !== sessionSeqRef.current) return;
      setExecUntil(data.exec_until ? Date.parse(data.exec_until) : undefined);
      if (requiresApproval(res, data, "prod_exec")) {
        setState("error");
        setStatusNote(data.error || "生产终端需要审批");
        setApproval({ kind: "prod_exec", cluster_id: Number(clusterId), namespace, resource_name: podName, container });
        return;
      }
      if (!res.ok || !data.ticket || !data.ws_path) {
        const errMsg = data.error || "申请容器终端票据失败";
        setState("error");
        setStatusNote(errMsg);
        term.writeln(`\x1b[31m[错误] ${errMsg}\x1b[0m`);
        return;
      }

      setStatusNote("正在建立 WebSocket SPDY 终端通道...");
      const wsURL = buildExecWebSocketURL(data.ws_path, data.ticket);
      const ws = new WebSocket(wsURL);
      wsRef.current = ws;

      ws.onopen = () => {
        if (mySeq !== sessionSeqRef.current) {
          ws.close();
          return;
        }
        setState("connected");
        setStatusNote("终端已连接（空闲 15 分钟自动断开 · 全程审计）");
        sendResize();
        term.focus();
      };

      ws.onmessage = (evt) => {
        if (mySeq !== sessionSeqRef.current) return;
        try {
          const msg = JSON.parse(evt.data);
          if (msg.type === "output" && typeof msg.data === "string") {
            term.write(msg.data);
          } else if (msg.type === "ready") {
            term.writeln(
              `\x1b[32m[已连接]\x1b[0m 集群 ${msg.cluster} · 命名空间 ${msg.namespace} · Pod ${msg.pod}`
            );
            sendResize();
          } else if (msg.type === "error") {
            setState("error");
            setStatusNote(msg.message || "终端异常中断");
            term.writeln(`\r\n\x1b[31m[终端错误] ${msg.message || "执行失败"}\x1b[0m`);
          } else if (msg.type === "exit") {
            setState("disconnected");
            setStatusNote(msg.reason || "容器 Shell 已退出");
            term.writeln(`\r\n\x1b[33m[会话结束] ${msg.reason || "容器 Shell 已退出"}\x1b[0m`);
          }
        } catch {
          // ignore malformed frames
        }
      };

      ws.onerror = () => {
        if (mySeq !== sessionSeqRef.current) return;
        setState("error");
        setStatusNote("WebSocket 连接失败，请确认集群与后端服务运行正常");
        term.writeln("\r\n\x1b[31m[连接失败] 无法建立 WebSocket 通道\x1b[0m");
      };

      ws.onclose = () => {
        if (mySeq !== sessionSeqRef.current) return;
        setState((prev) => (prev === "error" ? prev : "disconnected"));
        wsRef.current = null;
      };
    } catch (err) {
      if (mySeq !== sessionSeqRef.current) return;
      const msg = err instanceof Error ? err.message : "网络请求失败";
      setState("error");
      setStatusNote(msg);
      term.writeln(`\x1b[31m[错误] ${msg}\x1b[0m`);
    }
  }, [clusterId, namespace, podName, container, shell, isProtected, sendResize]);

  // Auto-connect when Pod/container/shell changes (for non-protected running pods)
  useEffect(() => {
    if (isProtected) return;
    void connect();
    return () => {
      disconnect(true);
    };
  }, [connect, disconnect, isProtected]);

  // Dispose xterm cleanly on unmount
  useEffect(() => {
    return () => {
      disconnect(true);
      if (termRef.current) {
        termRef.current.dispose();
        termRef.current = null;
        fitRef.current = null;
      }
    };
  }, [disconnect]);

  // Auto-fit terminal whenever container resizes or fullscreen toggles
  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;
    // Switching the portal remounts the viewport, so move the existing xterm DOM with its live session.
    const terminal = termRef.current;
    if (terminal?.element && terminal.element.parentElement !== el) {
      el.appendChild(terminal.element);
      terminal.focus();
    }
    const ro = new ResizeObserver(() => {
      sendResize();
    });
    ro.observe(el);
    const t = setTimeout(sendResize, 60);
    return () => {
      clearTimeout(t);
      ro.disconnect();
    };
  }, [fullscreen, sendResize]);

  if (isProtected) {
    return (
      <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 p-5 text-xs text-amber-200">
        <div className="flex items-center gap-2 font-semibold kd-tone-warning">
          <ShieldAlert className="h-4 w-4 text-amber-400" />
          系统核心命名空间禁止 Web 终端接入
        </div>
        <p className="mt-2 leading-relaxed kd-tone-warning">
          当前 Pod 位于系统核心命名空间 <code className="kd-inline-code rounded px-1.5 py-0.5">{namespace}</code>。
          为保障集群控制面安全，KubeDock 禁止通过浏览器直接 Exec 进入控制面容器。
        </p>
      </div>
    );
  }

  const stateBadge =
    state === "connected" ? (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">
        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-400" />
        已连接
      </span>
    ) : state === "connecting" ? (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-sky-500/15 px-2.5 py-0.5 text-[11px] font-medium text-sky-300">
        <RefreshCw className="h-3 w-3 animate-spin" />
        连接中
      </span>
    ) : state === "error" ? (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-rose-500/15 px-2.5 py-0.5 text-[11px] font-medium text-rose-300">
        连接异常
      </span>
    ) : (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-slate-800 px-2.5 py-0.5 text-[11px] font-medium text-slate-300">
        已断开
      </span>
    );

  const terminalView = (
    <div
      className={
        fullscreen
          ? "fixed inset-0 z-[60] flex flex-col gap-3 rounded-2xl border border-slate-700 bg-[#0b1120] p-4 shadow-2xl"
          : "flex h-full flex-col gap-3"
      }
    >
      {toast}
      {execUntil && <p role="status" className="text-xs text-slate-400">
        {remaining > 0 ? `生产终端放行剩余 ${Math.floor(remaining / 60)} 分 ${remaining % 60} 秒` : "生产终端放行已过期"}
      </p>}
      {approval && <ProductionApproval input={approval} onClose={() => setApproval(undefined)} onSubmitted={(id) => {
        setApproval(undefined);
        notify(id);
      }} />}
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-900/70 px-3 py-2">
        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex items-center gap-1.5 text-xs font-medium text-white">
            <Terminal className="h-3.5 w-3.5 text-sky-400" />
            <span className="font-mono">{podName}</span>
          </div>
          {stateBadge}
          {containers.length > 1 && (
            <select
              value={container}
              onChange={(e) => setContainer(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-white"
            >
              {containers.map((c) => (
                <option key={c} value={c}>
                  容器: {c}
                </option>
              ))}
            </select>
          )}
          <select
            value={shell}
            onChange={(e) => setShell(e.target.value as "auto" | "sh" | "bash")}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-white"
          >
            <option value="auto">Shell: 自动 (bash/sh)</option>
            <option value="sh">Shell: /bin/sh</option>
            <option value="bash">Shell: /bin/bash</option>
          </select>
        </div>

        <div className="flex items-center gap-1.5">
          {state === "connected" ? (
            <button
              type="button"
              onClick={() => disconnect(false)}
              className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1 text-[11px] text-rose-300 hover:bg-rose-500/20"
            >
              <Unplug className="h-3 w-3" />
              断开
            </button>
          ) : (
            <button
              type="button"
              onClick={() => void connect()}
              className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-sky-400"
            >
              <PlugZap className="h-3 w-3" />
              重新连接
            </button>
          )}
          <button
            type="button"
            onClick={() => termRef.current?.clear()}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
            aria-label="清空终端屏幕"
            title="清屏"
          >
            <Trash2 className="h-3 w-3" />
            清屏
          </button>
          <button
            type="button"
            onClick={() => setFullscreen((v) => !v)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
            aria-label={fullscreen ? "退出终端全屏" : "全屏显示终端"}
            title={fullscreen ? "退出全屏" : "全屏终端"}
          >
            {fullscreen ? <Minimize2 className="h-3 w-3" /> : <Maximize2 className="h-3 w-3" />}
            {fullscreen ? "还原" : "全屏"}
          </button>
        </div>
      </div>

      {podPhase && podPhase !== "Running" && (
        <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200">
          提示：当前 Pod 状态为 <span className="font-mono font-semibold">{podPhase}</span>，仅 Running 状态的容器支持交互式终端。
        </div>
      )}

      {/* xterm.js viewport */}
      <div
        onClick={() => termRef.current?.focus()}
        className={`kd-code-surface relative ${fullscreen ? "min-h-0" : "min-h-[420px]"} flex-1 overflow-hidden rounded-xl border p-3 shadow-inner`}
      >
        <div ref={hostRef} className="h-full w-full" />
      </div>

      {/* Footer Security / Audit Status */}
      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-slate-400">
        <span>{statusNote || "基于 30s 一次性签名票据与 SPDY 加密通道"}</span>
        <span className="font-mono text-slate-500">
          {namespace}/{podName} · {container || "default"}
        </span>
      </div>
    </div>
  );
  return fullscreen ? createPortal(terminalView, document.body) : terminalView;
}
