# KubeDock Design System — Master Specification (`MASTER.md`)

> **Source of Truth**: Generated with `ui-ux-pro-max` + `design-system` three-layer token architecture.
> **Aesthetic Direction**: **Modern Cloud Glass (现代云原生微玻璃风 · Cloud Glass + Royal Blue)**
> **Design Dials**: Density `8/10` (Dense Ops Dashboard) · Motion `3/10` (Subtle `150–200ms`) · Dual Theme (`Dark Aurora Glass` + `Light Airy Sky Glass`, both WCAG AA `≥ 4.5:1`)

---

## 1. Three-Layer Token Architecture

### Layer 1: Primitives
| Token | Value | Role |
|---|---|---|
| `--kd-navy-950` | `#081022` | Dark aurora canvas |
| `--kd-sky-50` | `#eef4ff` | Light airy canvas |
| `--kd-blue-600` | `#2563eb` | Brand Royal Blue CTA |
| `--kd-blue-700` | `#1d4ed8` | Brand Royal Blue Hover / Light text |
| `--kd-cyan-500` | `#0ea5e9` | Cloud Cyan metric secondary |
| `--kd-cyan-400` | `#38bdf8` | Cloud Cyan dark highlight |
| `--kd-emerald-500` | `#22c55e` | Healthy / Running semantic |
| `--kd-amber-500` | `#f59e0b` | Warning / Pending semantic |
| `--kd-rose-500` | `#ef4444` | Danger / Destructive semantic |

### Layer 2: Semantic Tokens (Dark Aurora Glass vs. Light Sky Glass)
| Semantic Token | Dark (`data-theme="dark"`) | Light (`data-theme="light"`) |
|---|---|---|
| `--kd-bg` | `#081022` + subtle multi-point blue/cyan radial ambient mesh | `#eef4ff` + soft airy sky/indigo radial ambient mesh |
| `--kd-sidebar` | `rgba(11, 19, 38, 0.72)` (`blur(18px)`) | `rgba(255, 255, 255, 0.72)` (`blur(18px)`) |
| `--kd-surface` | `rgba(17, 27, 50, 0.62)` (`blur(14px)`) | `rgba(255, 255, 255, 0.76)` (`blur(14px)`) |
| `--kd-modal-surface` | `rgba(13, 22, 43, 0.90)` (`blur(20px)`) | `rgba(255, 255, 255, 0.94)` (`blur(20px)`) |
| `--kd-elevated` | `rgba(255, 255, 255, 0.055)` | `rgba(255, 255, 255, 0.86)` |
| `--kd-subtle` | `rgba(255, 255, 255, 0.09)` | `rgba(226, 236, 252, 0.72)` |
| `--kd-border` | `rgba(148, 197, 255, 0.14)` | `rgba(37, 99, 235, 0.13)` |
| `--kd-border-strong` | `rgba(148, 197, 255, 0.24)` | `rgba(37, 99, 235, 0.22)` |
| `--kd-fg` | `#f8fafc` | `#0f172a` |
| `--kd-fg-secondary` | `#d8e4f8` | `#334155` |
| `--kd-fg-muted` | `#94a9c9` | `#52647e` |
| `--kd-accent` | `#2563eb` | `#2563eb` |
| `--kd-accent-hover` | `#3b82f6` | `#1d4ed8` |
| `--kd-ring` | `#60a5fa` | `#2563eb` |
| `--kd-code-bg` | `#070d1b` | `#0f172a` |

---

## 2. Typography, Glass Craft & Accessibility
- **Fonts**: Self-hosted `IBM Plex Sans` (`--font-sans`) + `JetBrains Mono` (`--font-mono`) via `next/font/google`, `tabular-nums` everywhere numeric.
- **Glass Specular Rim**: Every glass surface carries a crisp top-edge specular reflection (`inset 0 1px 0 rgba(255,255,255,0.12)` in dark, `rgba(255,255,255,0.92)` in light) and soft ambient depth shadow.
- **Modal Readability Rule**: Dialogs and overlays increase surface opacity (`0.90–0.94`) with `blur(20px)` so background content never compromises text contrast.
- **Zero Raw Emojis as UI Icons**, universal `cursor: pointer`, WCAG 2.2 `2px` `:focus-visible` ring, and `prefers-reduced-motion` support.
