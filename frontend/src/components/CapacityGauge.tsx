"use client";

import React from "react";

interface CapacityGaugeProps {
  percent: number;
  label: string;
  usedText: string;
  totalText: string;
  subText?: string;
  tone?: "accent" | "cyan" | "emerald" | "amber" | "rose";
  icon?: React.ReactNode;
}

const TONE_STROKE: Record<NonNullable<CapacityGaugeProps["tone"]>, string> = {
  accent: "var(--kd-accent)",
  cyan: "var(--kd-cyan-500)",
  emerald: "#22c55e",
  amber: "#f59e0b",
  rose: "#ef4444",
};

export default function CapacityGauge({
  percent,
  label,
  usedText,
  totalText,
  subText,
  tone = "accent",
  icon,
}: CapacityGaugeProps) {
  const clamped = Math.max(0, Math.min(100, Math.round(percent)));
  const resolvedTone =
    clamped >= 85 ? "rose" : clamped >= 70 ? "amber" : tone;
  const r = 21;
  const circumference = 2 * Math.PI * r;
  const dashOffset = circumference * (1 - clamped / 100);

  return (
    <div className="flex items-center justify-between gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-4">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5 text-xs text-slate-400">
          {icon}
          <span className="truncate">{label}</span>
        </div>
        <div className="kd-num mt-1.5 whitespace-nowrap text-lg font-semibold tracking-tight text-white">
          {usedText}
        </div>
        <div className="kd-num mt-0.5 truncate font-mono text-[11px] text-slate-400">
          / {totalText}
        </div>
        {subText && (
          <div className="kd-num mt-1 truncate text-[11px] text-slate-500">
            {subText}
          </div>
        )}
      </div>

      <div className="relative flex h-13 w-13 shrink-0 items-center justify-center">
        <svg className="h-13 w-13 -rotate-90" viewBox="0 0 52 52" aria-hidden="true">
          <circle
            cx="26"
            cy="26"
            r={r}
            fill="none"
            stroke="var(--kd-border-strong)"
            strokeWidth="4"
          />
          <circle
            cx="26"
            cy="26"
            r={r}
            fill="none"
            stroke={TONE_STROKE[resolvedTone]}
            strokeWidth="4"
            strokeLinecap="round"
            strokeDasharray={circumference}
            strokeDashoffset={dashOffset}
            style={{ transition: "stroke-dashoffset 280ms ease" }}
          />
        </svg>
        <span className="kd-num absolute font-mono text-[11px] font-semibold text-white">
          {clamped}%
        </span>
      </div>
    </div>
  );
}
