# KubeDock Design System — Master Specification (`MASTER.md`)

> **Source of Truth**: Generated with `ui-ux-pro-max` + `design-system` three-layer token architecture.
> **Aesthetic Direction**: **Precision Engineering (Swiss Minimal + Linear Evolved)**
> **Design Dials**: Density `8/10` (Dense Ops Dashboard) · Motion `3/10` (Subtle `150–200ms`) · Dual Theme (`Dark` default + `Light` pure paper, both WCAG AA `≥ 4.5:1`)

---

## 1. Three-Layer Token Architecture

### Layer 1: Primitives
| Token | Value | Role |
|---|---|---|
| `--kd-carbon-950` | `#08090a` | Dark canvas |
| `--kd-carbon-925` | `#0c0d10` | Dark sidebar rail |
| `--kd-carbon-900` | `#111216` | Dark surface card |
| `--kd-carbon-850` | `#16181e` | Dark elevated / input |
| `--kd-carbon-800` | `#1d2028` | Dark subtle pill / hover |
| `--kd-paper-50` | `#f8f9fb` | Light canvas |
| `--kd-paper-100` | `#f2f4f7` | Light sidebar rail |
| `--kd-paper-0` | `#ffffff` | Light surface card |
| `--kd-paper-150` | `#eef0f5` | Light subtle pill |
| `--kd-indigo-500` | `#5e6ad2` | Brand primary (dark) |
| `--kd-indigo-400` | `#7480e8` | Brand primary hover (dark) |
| `--kd-indigo-600` | `#4f46e5` | Brand primary (light) |
| `--kd-indigo-700` | `#4338ca` | Brand primary hover (light) |
| `--kd-emerald-500` | `#22c55e` | Healthy / Running semantic |
| `--kd-amber-500` | `#f59e0b` | Warning / Pending / Approval |
| `--kd-rose-500` | `#ef4444` | Danger / Failed / Destructive |

### Layer 2: Semantic Tokens (Dark vs. Light)
| Semantic Token | Dark (`data-theme="dark"`) | Light (`data-theme="light"`) |
|---|---|---|
| `--kd-bg` | `#08090a` | `#f8f9fb` |
| `--kd-sidebar` | `#0c0d10` | `#f2f4f7` |
| `--kd-surface` | `#111216` | `#ffffff` |
| `--kd-elevated` | `#16181e` | `#f5f6f9` |
| `--kd-subtle` | `#1d2028` | `#eceff4` |
| `--kd-border` | `rgba(255, 255, 255, 0.08)` | `rgba(15, 23, 42, 0.085)` |
| `--kd-border-strong` | `rgba(255, 255, 255, 0.15)` | `rgba(15, 23, 42, 0.16)` |
| `--kd-fg` | `#f4f5f7` | `#0f172a` |
| `--kd-fg-secondary` | `#c5cbd5` | `#334155` |
| `--kd-fg-muted` | `#878f9c` | `#64748b` |
| `--kd-accent` | `#5e6ad2` | `#4f46e5` |
| `--kd-accent-hover` | `#6e7ae2` | `#4338ca` |
| `--kd-accent-soft` | `rgba(94, 106, 210, 0.15)` | `rgba(79, 70, 229, 0.10)` |
| `--kd-ring` | `#818cf8` | `#4f46e5` |
| `--kd-code-bg` | `#0a0b0e` | `#111318` |

### Layer 3: Component Tokens
- `--kd-radius-sm`: `6px` (badges, kbd, compact controls)
- `--kd-radius-md`: `8px` (buttons, inputs, nav rows)
- `--kd-radius-lg`: `12px` (cards, tables, panels)
- `--kd-radius-xl`: `16px` (modals, dialogs)
- `--kd-topbar-h`: `48px`
- `--kd-sidebar-w`: `232px`

---

## 2. Typography & Tabular Precision
- **UI Sans**: `IBM Plex Sans` via `next/font/google` (`--font-sans`), fallback system sans
- **Code / Metrics Mono**: `JetBrains Mono` via `next/font/google` (`--font-mono`), fallback monospace
- **Tabular Numerals**: Always apply `font-variant-numeric: tabular-nums` to tables, KPI metrics, replica counts, CPU/Memory quotas, timestamps, and IDs.
- **Scale (Dense Dashboard 8/10)**:
  - Page Title (`h1`): `20px / 1.3`, `font-weight: 600`, `letter-spacing: -0.02em`
  - Section Title (`h2`): `14px / 1.4`, `font-weight: 600`
  - Body / Table Cell: `12px–13px / 1.5`
  - Micro Label / Column Header: `11px`, `font-weight: 500`, uppercase optional with subtle tracking

---

## 3. Interaction, Accessibility & Anti-Patterns
- **Zero Raw Emojis as UI Icons**: Use Lucide SVG icons (`14px–16px`, `strokeWidth={1.75}`) consistently across all pages, banners, and modals.
- **Pointer Affordance**: Every interactive control (`button`, `a[href]`, `select`, clickable card) must have `cursor: pointer`.
- **Keyboard Focus (WCAG 2.2)**: Crisp `2px solid var(--kd-ring)` with `outline-offset: 2px` on `:focus-visible`.
- **Reduced Motion**: Respect `@media (prefers-reduced-motion: reduce)`.
- **No Unnecessary Nesting**: Prefer crisp 1px hairlines over stacked shadows; keep code/terminal/YAML blocks consistently high-contrast dark (`--kd-code-bg`) in both themes.
- **Data Visualization**: Use clean SVG radial capacity gauges and hairline progress bars for cluster/node resource utilization rather than raw text-only blocks.
