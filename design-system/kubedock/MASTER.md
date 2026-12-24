# KubeDock Design System — Master Specification (`MASTER.md`)

> **Source of Truth**: Refined with `ui-ux-pro-max` + three-layer semantic token architecture.
> **Aesthetic Direction**: **Refined Cloud Craft (现代云原生工程美学 · Linear / Vercel / Raycast / Stripe 级精致度)**
> **Design Dials**: Density `8/10` (Dense Ops Console) · Motion `3/10` (Subtle `150–180ms`) · First-Class Dual Theme (`Obsidian Dark` + `Warm Paper Light`, WCAG AA `≥ 4.5:1`)

---

## 1. Three-Layer Token Architecture

### Layer 1: Primitives
| Token | Value | Role |
|---|---|---|
| `--kd-neutral-950` | `#0B0D12` | Dark obsidian canvas |
| `--kd-neutral-900` | `#11141B` | Dark primary surface |
| `--kd-neutral-850` | `#151923` | Dark elevated / modal surface |
| `--kd-neutral-50` | `#F7F8FA` | Light warm paper canvas |
| `--kd-neutral-0` | `#FFFFFF` | Light pure white floating surface |
| `--kd-cobalt-600` | `#2563EB` | Brand primary CTA (Cobalt Blue) |
| `--kd-cobalt-700` | `#1D4ED8` | Brand light hover / light accent text |
| `--kd-cobalt-500` | `#3B82F6` | Brand dark hover / focus ring |
| `--kd-indigo-600` | `#4F46E5` | Brand secondary accent (Indigo) |
| `--kd-emerald-600` | `#059669` | Healthy / Running semantic |
| `--kd-emerald-700` | `#047857` | Healthy light text (`≥ 5.4:1`) |
| `--kd-amber-600` | `#D97706` | Warning / Pending semantic |
| `--kd-amber-700` | `#B45309` | Warning light text (`≥ 5.0:1`) |
| `--kd-rose-600` | `#E11D48` | Danger / Destructive semantic |
| `--kd-rose-700` | `#BE123C` | Danger light text (`≥ 6.1:1`) |

### Layer 2: Semantic Tokens (Obsidian Dark vs. Warm Paper Light)
| Semantic Token | Dark (`data-theme="dark"`) | Light (`data-theme="light"`) |
|---|---|---|
| `--kd-bg` | `#0B0D12` (solid deep charcoal, zero muddy gradients) | `#F7F8FA` (clean neutral paper white) |
| `--kd-sidebar` | `#0E1117` | `#FFFFFF` |
| `--kd-topbar-bg` | `rgba(11, 13, 18, 0.86)` (`blur(12px)`) | `rgba(255, 255, 255, 0.88)` (`blur(12px)`) |
| `--kd-surface` | `#11141B` | `#FFFFFF` |
| `--kd-modal-surface` | `#151923` | `#FFFFFF` |
| `--kd-elevated` | `#161B24` | `#F9FAFB` |
| `--kd-input-bg` | `#0C0F15` | `#FFFFFF` |
| `--kd-subtle` | `rgba(255, 255, 255, 0.06)` | `#F3F4F6` |
| `--kd-hover` | `rgba(255, 255, 255, 0.045)` | `#F3F4F6` |
| `--kd-border` | `rgba(255, 255, 255, 0.08)` (1px hairline) | `#E5E7EB` (1px crisp gray) |
| `--kd-border-strong` | `rgba(255, 255, 255, 0.14)` | `#D1D5DB` |
| `--kd-fg` | `#F3F4F6` | `#111827` |
| `--kd-fg-secondary` | `#B8C0CC` | `#374151` |
| `--kd-fg-muted` | `#8B94A5` (`≥ 5.8:1` on `#11141B`) | `#5B6472` (`≥ 5.7:1` on `#FFFFFF`) |
| `--kd-fg-subtle` | `#6E7787` | `#6B7280` |
| `--kd-accent` | `#2563EB` | `#2563EB` |
| `--kd-accent-hover` | `#3B82F6` | `#1D4ED8` |
| `--kd-accent-soft` | `rgba(37, 99, 235, 0.14)` | `rgba(37, 99, 235, 0.08)` |
| `--kd-accent-border` | `rgba(59, 130, 246, 0.34)` | `rgba(37, 99, 235, 0.28)` |
| `--kd-code-bg` | `#0A0D13` | `#0F141D` |

---

## 2. Typography, Hierarchy & Micro-Craft
- **Fonts**: Clean geometric UI sans (`--font-sans`) + `JetBrains Mono` (`--font-mono`).
- **Numeric Precision**: All metrics, versions, replicas, quotas, IDs, percentages, and table numeric columns enforce `font-mono tabular-nums`.
- **Type Scale**:
  - Page Title: `text-xl font-semibold tracking-tight` (`20px`)
  - Section Title: `text-sm font-semibold tracking-tight` (`14px`)
  - Section / Table Eyebrow: `text-[11px] font-medium uppercase tracking-wider text-muted`
  - Body / Table Cell: `text-[13px]` / `text-xs`
- **Elevation Discipline**:
  - Dark mode communicates depth through crisp tonal steps (`#0B0D12` → `#11141B` → `#151923`) and `1px` hairline borders (`rgba(255,255,255,0.08)`), with subtle `inset 0 1px 0 rgba(255,255,255,0.04)` specular edge.
  - Light mode pairs `#F7F8FA` canvas with pure `#FFFFFF` cards, `#E5E7EB` hairlines, and restrained ambient shadows (`0 1px 2px rgba(15,23,42,0.04)`).
- **Accessibility**: Zero emojis as structural UI icons, universal `cursor: pointer` on interactive controls, WCAG 2.2 `2px` `:focus-visible` ring, and `prefers-reduced-motion` compliance.
