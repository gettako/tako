---
version: alpha
name: Tako
description: High-performance edge infrastructure, agent telemetry, and self-hosted control plane design system.
colors:
  primary: "#c7512f"
  on-primary: "#ffffff"
  primary-container: "#a93f22"
  primary-tint: "#fbeee9"
  primary-dark: "#e07856"
  secondary: "#171412"
  on-secondary: "#faf7f5"
  tertiary: "#2f7050"
  on-tertiary: "#ffffff"
  neutral: "#020617"
  neutral-light: "#ffffff"
  surface: "#faf7f5"
  surface-muted: "#0f172a"
  border: "#e7dfda"
  muted: "#6b625c"
  destructive: "#b42318"
  on-destructive: "#ffffff"
typography:
  headline-display:
    fontFamily: Plus Jakarta Sans
    fontSize: 48px
    fontWeight: 700
    lineHeight: 1.1
    letterSpacing: -0.03em
  headline-lg:
    fontFamily: Plus Jakarta Sans
    fontSize: 32px
    fontWeight: 600
    lineHeight: 1.2
    letterSpacing: -0.02em
  headline-md:
    fontFamily: Plus Jakarta Sans
    fontSize: 24px
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: -0.01em
  body-lg:
    fontFamily: Inter
    fontSize: 18px
    fontWeight: 400
    lineHeight: 1.6
  body-md:
    fontFamily: Inter
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.5
  body-sm:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.4
  label-caps:
    fontFamily: Iosevka
    fontSize: 12px
    fontWeight: 500
    lineHeight: 1
    letterSpacing: 0.08em
  telemetry-code:
    fontFamily: Iosevka
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.4
rounded:
  none: 0px
spacing:
  xs: 4px
  sm: 8px
  md: 16px
  lg: 24px
  xl: 32px
  2xl: 48px
  3xl: 64px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.none}"
    padding: 12px
    height: 40px
  button-primary-hover:
    backgroundColor: "{colors.primary-container}"
    textColor: "{colors.on-primary}"
  button-secondary:
    backgroundColor: "{colors.secondary}"
    textColor: "{colors.on-secondary}"
    rounded: "{rounded.none}"
    padding: 12px
    height: 40px
  button-destructive:
    backgroundColor: "{colors.destructive}"
    textColor: "{colors.on-destructive}"
    rounded: "{rounded.none}"
    padding: 12px
    height: 40px
  input-field:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.on-secondary}"
    rounded: "{rounded.none}"
    padding: 10px
    height: 40px
  telemetry-badge:
    backgroundColor: "{colors.surface-muted}"
    textColor: "{colors.tertiary}"
    rounded: "{rounded.none}"
    padding: 4px
  card-panel:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.on-secondary}"
    rounded: "{rounded.none}"
    padding: 24px
  card-ground-dark:
    backgroundColor: "{colors.neutral}"
    textColor: "{colors.on-secondary}"
    rounded: "{rounded.none}"
    padding: 24px
  card-ground-light:
    backgroundColor: "{colors.neutral-light}"
    textColor: "{colors.secondary}"
    rounded: "{rounded.none}"
    padding: 24px
  divider:
    backgroundColor: "{colors.border}"
    height: 1px
---

# Tako Design System

## Overview

Tako is a specialized self-hosted edge infrastructure and real-time agent telemetry platform. Designed for systems engineers, site reliability teams, and backend developers, the visual identity conveys high-precision engineering, calm operational focus, and uncompromised technical clarity.

The visual direction draws from the iconic Japanese Tako (octopus) vermilion coral signature, creating a distinctive, energetic identity that contrasts purposefully against dark carbon consoles and emerald telemetry streams. Both dark mode and light mode are first-class, fully supported environments built upon a unified OKLCH and semantic token foundation.

### Visual Dials (antislop calibration)

- **ENERGY (2/3):** Focused and intentional. The interface is clean, utilitarian, and composed without distracting glow effects, saturated full-page gradients, or trend-stacking decorations.
- **RHYTHM (2/3):** Structured geometric rhythm. Spatial relationships follow explicit 8px and 4px baseline increments, grouping telemetry maps, data grids, and control consoles into cohesive visual containers.
- **MOTION (1/3):** Restrained and purposeful. Animations are strictly reserved for state transitions, live telemetry pulse lines, and interactive modals. Floating background blobs and template bounce loops are omitted.

## Colors

Light is pure white with warm neutrals; dark is slate. Tako terracotta is used sparingly: the L corners on panels, the primary button, the active menu marker, links and the focus ring. It never fills large areas.

- **Light:** background and cards `#ffffff`, text `#171412`, muted text `#6b625c`, border `#e7dfda`, hover and table header surface `#faf7f5`.
- **Dark:** background `#020617` (slate-950), cards and panels `#0f172a` (slate-900), border `#1e293b` (slate-800), text `#f1f5f9`, muted text `#94a3b8`.
- **Tako:** `#c7512f`, hover `#a93f22`, in dark `#e07856`. The tint `#fbeee9` is only for active or selected states.
- **Status:** green (ok), yellow (warn) and red `#b42318` (danger) stay separate from Tako and are never swapped with it.

Text pairs meet WCAG AA (4.5:1, 3:1 for large text). The primary button uses dark text in dark mode because white on `#e07856` does not reach 4.5:1.

## Typography

Typography prioritizes legibility, tabular data alignment, and clear visual hierarchy across dense dashboards and configuration panels.

- **Interface Sans (Inter):** Configured via Next.js Font Optimization as `--font-sans`. Used for body copy, table content, form labels, small labels, and interactive button text. Font weights are Regular (400), Medium (500), Semi-Bold (600), and Bold (700).
- **Headings (Plus Jakarta Sans):** Configured as `--font-heading`, weights 600 and 700, letter-spacing -0.02em. Used for page titles, panel and card titles, and large dashboard numbers, which also use tabular figures.
- **Telemetry Mono (Iosevka):** Configured as `--font-mono`, self-hosted Iosevka Regular (latin subset, `app/fonts`), never below 12px. Used for agent node IDs, latency readouts, timestamps, IP addresses, terminal logs, and system metrics. Tabular figures and fixed-pitch metrics ensure data tables remain aligned under dynamic updates.

Scale: page title Plus Jakarta Sans 20/28 700; card and panel title 14/20 600; large metric 28px tabular; body Inter 14/20; tables and sidebar Inter 13; meta Inter 12.5 muted; small uppercase label Iosevka 11, tracking 0.08em; log, hash and host Iosevka 12.5/18; buttons Inter 13.5 500. Icons are Lucide, stroke 1.5 up to 16px and 1.75 from 20px.

## Layout

Layout architecture combines fluid-responsive containment with structured modular grids.

- **Breakpoint Grid:** Fluid container adaptation spanning mobile (320px+), tablet (768px+), desktop (1024px+), and wide console monitors (1440px+).
- **Spacing Scale:** Built on an 8px base rhythm with a 4px micro-step (`xs: 4px`, `sm: 8px`, `md: 16px`, `lg: 24px`, `xl: 32px`, `2xl: 48px`, `3xl: 64px`).
- **Touch & Click Ergonomics:** All interactive buttons, inputs, and triggers satisfy the minimum 44px tap target on mobile and 40px standard target on desktop consoles.
- **Containment:** Telemetry nodes, topology graphs, and interactive forms reside in contained cards with consistent padding (16px to 24px) and subtle structural borders.

## Elevation & Depth

Everything is flat: no shadows, no gradients, no glow, no blur. Layers are told apart by tone and a 1px border.

## Shapes

No radius anywhere (`--tk-radius: 0`): cards, buttons, inputs, badges, dialogs, avatars and status dots are square. Spinners are the only circles.

- **Corner marks:** every card, panel and dialog (`.tk-card`) carries four L marks, 12x12px, 2px thick, in Tako, drawn over the 1px border by a pseudo-element that ignores the pointer and does not affect layout. They grow to 16px in 150ms on hover or focus inside. Never on chips, badges, table rows or buttons. Panels that clip or scroll their content keep the marks just inside the border.

## Motion

Animation explains a change of state and nothing else. One easing, `cubic-bezier(0.2, 0, 0, 1)`; durations 120ms (hover, focus, color), 180ms (dropdown, dialog, tab, panel entrance) and at most 240ms (page and chart transitions). Exit is faster than enter. Only opacity and transform animate. No bounce, spring, parallax or moving backgrounds.

- Panels enter with fade and 4px rise; stagger is 30ms and stops at the sixth.
- The active menu marker and tab underline slide to the selection.
- Running deploys pulse their status dot slowly; finished or failed stop and change color. Completed steps draw their check once, 200ms.
- Chart lines and bars ease over 240ms. Metric numbers show the real value with no count-up.
- `prefers-reduced-motion` disables all of it.

## Components

The system provides consistent token definitions for atomic UI primitives integrated with Tailwind CSS v4 and shadcn UI:

- **Button Primary (`button-primary`):** Tako terracotta background with high-contrast text, 40px height, 12px horizontal padding, and square corners.
- **Button Secondary (`button-secondary`):** Muted slate/surface background with neutral foreground, ideal for cancellation, secondary navigation, and filter toggles.
- **Button Destructive (`button-destructive`):** Deep crimson action surface for deleting nodes, dropping tokens, or terminating agent tunnels.
- **Input Field (`input-field`):** Dark/light adaptable surface with visible 1px borders, explicit focus rings (`outline-ring/50`), and consistent 40px height for keyboard navigation.
- **Telemetry Badge (`telemetry-badge`):** Compact status chip with emerald text for live heartbeat verification, latency reporting, and operational readiness.
- **Card Panel (`card-panel`):** Primary elevated container for metrics, geographic maps, and telemetry lists.
- **Divider (`divider`):** 1px structural boundary marker separating headers, rows, and navigation sections.

## Do's and Don'ts

### Do's

- Do use the Tako electric tangerine coral (`#ff552e`) for primary interactive controls and key action triggers.
- Do reserve emerald strictly for live telemetry health, active packet streams, and low-latency status.
- Do display real telemetry figures or explicit honest placeholders (`[LIVE METRIC]`, `[REAL DATA]`) rather than fabricated marketing statistics.
- Do ensure both light mode and dark mode are tested, fully readable, and verified for WCAG AA compliance.
- Do provide distinct empty, loading, and error states for all telemetry and data-driven views.
- Do keep copy concise, technical, and direct.

### Don'ts

- Don't use em dashes in UI text, headings, or error messages (use commas, colons, hyphens, or parentheses).
- Don't stack multiple decorative trends (avoid simultaneous glassmorphism, mesh gradients, glowing borders, and floating blur orbs).
- Don't create non-functional buttons or navigation links to unbuilt sections.
- Don't fabricate fake user testimonials, invented security badges, or unverified claims.
- Don't mix mismatched corner radiuses on adjacent components within the same card.
