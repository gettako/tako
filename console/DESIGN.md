---
version: alpha
name: Tako
description: Console for a self-hosted deploy platform, in the style of Midone. A slate frame holds one light, rounded sheet with framed white panels.
colors:
  primary: "#1d293d"
  on-primary: "#ffffff"
  primary-tint: "#e6eaf0"
  frame: "#1d293d"
  frame-glow: "#45556c"
  on-frame: "#cad5e2"
  page: "#edf0f3"
  panel: "#ffffff"
  panel-frame: "#f8fafc"
  strip: "#dfe3e8"
  surface: "#f4f6f9"
  line: "#dfe3e8"
  line-strong: "#cbd2db"
  text: "#314158"
  text-muted: "#566379"
  ok: "#2f7050"
  warn: "#8f6200"
  danger: "#b42318"
  on-danger: "#ffffff"
  brand: "#c25a3c"
  sketch-1: "#f8d47f"
  sketch-2: "#f3a27a"
  sketch-3: "#ff7a5a"
  dark:
    primary: "#cad5e2"
    on-primary: "#0f172b"
    primary-tint: "#2a3750"
    frame: "#0b1120"
    frame-glow: "#1d293d"
    on-frame: "#cad5e2"
    page: "#111a2c"
    panel: "#1a2438"
    panel-frame: "#151e31"
    strip: "#1a2438"
    surface: "#253149"
    line: "#2b3750"
    line-strong: "#45536d"
    text: "#f1f5f9"
    text-muted: "#a3b0c4"
    ok: "#6fb592"
    warn: "#d7a550"
    danger: "#f97066"
    on-danger: "#0f172b"
    brand: "#e8805f"
typography:
  figure:
    fontFamily: Inter
    fontSize: 24px
    fontWeight: 500
    lineHeight: 1.33
    letterSpacing: -0.6px
  heading-md:
    fontFamily: Inter
    fontSize: 20px
    fontWeight: 500
    lineHeight: 1.4
    letterSpacing: -0.4px
  heading-sm:
    fontFamily: Inter
    fontSize: 18px
    fontWeight: 500
    lineHeight: 1.56
    letterSpacing: 0.2px
  body-md:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.43
    letterSpacing: 0.2px
  table:
    fontFamily: Inter
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.54
    letterSpacing: 0.2px
  label:
    fontFamily: Inter
    fontSize: 12.5px
    fontWeight: 500
    lineHeight: 1.44
    letterSpacing: 0.2px
  code:
    fontFamily: Iosevka
    fontSize: 12.5px
    fontWeight: 400
    lineHeight: 1.44
    letterSpacing: 0px
rounded:
  sm: 7px
  md: 9px
  lg: 11px
  xl: 15px
  full: 9999px
spacing:
  xxs: 4px
  xs: 8px
  sm: 12px
  md: 16px
  lg: 20px
  xl: 24px
motion:
  fast:
    duration: 120ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
  base:
    duration: 180ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
  slow:
    duration: 240ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
components:
  button-primary:
    typography: "{typography.body-md}"
    textColor: "{colors.on-primary}"
    backgroundColor: "{colors.primary}"
    rounded: "{rounded.md}"
    height: 36px
  button-primary-dark:
    textColor: "{colors.dark.on-primary}"
    backgroundColor: "{colors.dark.primary}"
  button-outline:
    textColor: "{colors.text}"
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.md}"
    height: 36px
  sidebar:
    textColor: "{colors.on-frame}"
    backgroundColor: "{colors.frame}"
    width: 240px
  sidebar-dark:
    textColor: "{colors.dark.on-frame}"
    backgroundColor: "{colors.dark.frame}"
  sidebar-glow:
    textColor: "{colors.on-primary}"
    backgroundColor: "{colors.frame-glow}"
  sidebar-glow-dark:
    textColor: "{colors.dark.on-frame}"
    backgroundColor: "{colors.dark.frame-glow}"
  table-row:
    typography: "{typography.table}"
    textColor: "{colors.text}"
    backgroundColor: "{colors.panel}"
  sketch-tile-1:
    textColor: "{colors.primary}"
    backgroundColor: "{colors.sketch-1}"
  sketch-tile-2:
    textColor: "{colors.primary}"
    backgroundColor: "{colors.sketch-2}"
  sketch-tile-3:
    textColor: "{colors.primary}"
    backgroundColor: "{colors.sketch-3}"
  page:
    textColor: "{colors.text-muted}"
    backgroundColor: "{colors.page}"
    rounded: "{rounded.xl}"
  page-dark:
    textColor: "{colors.dark.text-muted}"
    backgroundColor: "{colors.dark.page}"
  panel:
    textColor: "{colors.text}"
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.lg}"
  panel-dark:
    textColor: "{colors.dark.text}"
    backgroundColor: "{colors.dark.panel}"
  panel-frame:
    textColor: "{colors.text}"
    backgroundColor: "{colors.panel-frame}"
    rounded: "{rounded.xl}"
  panel-frame-dark:
    textColor: "{colors.dark.text}"
    backgroundColor: "{colors.dark.panel-frame}"
  selected:
    textColor: "{colors.primary}"
    backgroundColor: "{colors.primary-tint}"
  selected-dark:
    textColor: "{colors.dark.primary}"
    backgroundColor: "{colors.dark.primary-tint}"
  divider:
    backgroundColor: "{colors.line}"
    height: 1px
  divider-dark:
    backgroundColor: "{colors.dark.line}"
    height: 1px
  status-ok:
    textColor: "{colors.ok}"
    backgroundColor: "{colors.panel}"
  status-ok-dark:
    textColor: "{colors.dark.ok}"
    backgroundColor: "{colors.dark.panel}"
  status-warn:
    textColor: "{colors.warn}"
    backgroundColor: "{colors.panel}"
  status-warn-dark:
    textColor: "{colors.dark.warn}"
    backgroundColor: "{colors.dark.panel}"
  status-danger:
    textColor: "{colors.danger}"
    backgroundColor: "{colors.panel}"
  status-danger-dark:
    textColor: "{colors.dark.danger}"
    backgroundColor: "{colors.dark.panel}"
  tab-tray:
    textColor: "{colors.text}"
    backgroundColor: "{colors.strip}"
    rounded: "{rounded.lg}"
  tab-tray-dark:
    textColor: "{colors.dark.text}"
    backgroundColor: "{colors.dark.strip}"
  hover:
    textColor: "{colors.text}"
    backgroundColor: "{colors.surface}"
  hover-dark:
    textColor: "{colors.dark.text}"
    backgroundColor: "{colors.dark.surface}"
  field-border:
    backgroundColor: "{colors.line-strong}"
    height: 1px
  field-border-dark:
    backgroundColor: "{colors.dark.line-strong}"
    height: 1px
  button-destructive-dark:
    textColor: "{colors.dark.on-danger}"
    backgroundColor: "{colors.dark.danger}"
  button-destructive:
    textColor: "{colors.on-danger}"
    backgroundColor: "{colors.danger}"
  logo:
    backgroundColor: "{colors.brand}"
  logo-dark:
    backgroundColor: "{colors.dark.brand}"
---

# Tako Design System

## Overview

The look follows Midone (demo.midone-ui.com/billing), chosen by the owner, in slate instead of its navy so that the rust of the logo is the one strong color. A slate frame carries the navigation. The work happens on one light sheet with rounded corners, and panels on that sheet are white with a thin tinted frame around them.

**Taken from Midone**

- The dark frame with a soft glow behind the navigation, and the sheet that floats inside it.
- White panels with a second, tinted frame around them.
- Pill tabs in a tinted tray, dashed lines between metrics, and a timeline with halo dots.
- The setup card with a checklist on the left and a drawing on the right.
- Few filled buttons, soft shadows and small, quiet labels.

**Different on purpose**

- Slate, not navy. Rust belongs to the logo.
- The sign-in page has its own dotted map.
- Status colors only for status. Midone also uses color as decoration.
- No sample figures, faces or ratings. Everything on screen comes from the cluster.

Dials: ENERGY 2, RHYTHM 2, MOTION 1.

## Colors

Slate is for the frame, the primary button, links and the selected state. It is close to the text color, so a text link is always underlined. The rust of the logo stays in the logo and the map of the sign-in page. The logo is a maroon arch with two rust arms (gettako/tako-brand); on dark surfaces the arch turns cream and the rust lighter. The setup drawing has three warm tiles of its own, used nowhere else.

The frame is not flat: a soft glow of a lighter slate rises from its left edge.

Green, yellow and red mean ok, warning and danger, and nothing else. An operator has to see a failed service at a glance.

Text pairs meet WCAG AA in both themes.

## Typography

Inter for the interface, Iosevka for hosts, hashes and logs. The heaviest weight is 500; size and color carry the hierarchy. A page title is 20px, a dialog title 18px, a figure in a metric 24px, a panel title 14px and a table 13px. Labels are written in sentence case, never in spaced capitals.

## Layout

The sidebar is 240px on the slate frame, 68px collapsed. Content is at most 1440px wide, except on the Live page. From 1024px the sheet floats 8px inside the frame. Below that it fills the screen, with a tab bar at the bottom. There a touch target is at least 44px and columns stack.

Cards are 24px apart in both directions, on every page and at every width. Their frames take 6px on each side, so 12px of the page shows between them.

One line, from edge to edge, separates the header of a panel from its content. The buttons in the header have a border; the filled one saves or confirms. A table runs to both edges and to the bottom of its panel; its first and last cells keep the padding of the header.

## Elevation & Depth

A panel has a hairline border, a 5px tinted frame and a soft shadow. A panel inside a panel has the border only. An empty, loading or error view that stands on the page is a panel like any other. Menus and dialogs use a larger shadow.

## Shapes

Controls 9px, panels and navigation items 11px, the frame of a panel, the sheet and dialogs 15px, chips and small labels 7px. A check in a list or a step sits in a circle. Status dots, switches and avatars are round.

## Motion

Animation explains a change of state. Panels fade in and rise by 4px, and a check is drawn from left to right. `prefers-reduced-motion` turns all of it off.

Four things move by themselves:

- The drawing in the setup card floats by 6px.
- A ripple leaves the map of the sign-in page.
- A dot pulses where data is live.
- Heartbeats travel from each worker to the master, on the Live map and in the topology. They all have the same slow speed, so a nearer node arrives first.

## Components

- **Setup card:** the first panel of the dashboard until the cluster is set up. Finished steps are crossed out, the next one is highlighted and has the only button. The drawing on the right shows what the next step switches on. Every step is read from the cluster; none is ticked by hand.
- **Sign-in:** a dotted map on the left half, the form without a panel on the right half.
- **Buttons:** 36px, or 32px in a toolbar. One filled button in a view, the others have a border.
- **Fields:** an input and a select have the height of the button beside them: 36px with 14px text, 32px with 12px text in a toolbar or a table, 44px on the sign-in page. These are the sizes `default`, `sm` and `lg`; a page never sets its own height. On a phone the text is 16px, because iOS zooms in on anything smaller.
- **Navigation:** the current item has a lighter fill and a duotone icon. Counts sit in a small label at the end.
- **Tabs:** a tinted tray with the open section as a raised pill. No underlines.
- **Metrics:** one panel with dashed lines between the figures.
- **Meters:** round at both ends. The load of a node turns yellow above 60% and red above 80%. Progress and steps stay slate.
- **Icons:** Phosphor. Regular for small icons in buttons, tables and menus; duotone for the current item in a navigation and for icons of 20px and up, such as empty views; bold for a check inside a small shape. One library, never a mix.
- **Dialogs:** every title starts with a 16px icon, red when the action destroys something. What is always needed is visible; the rest is folded under Options, with its current values beside it. A run lists only the nodes that need a look.
- **Dashboard row:** up to four node cards, the ones of the nodes page without their actions, set the height. Recent activity is exactly as tall and scrolls. Backups are one line above it.
- **Status dot:** centered on its row, however many lines the row has.
- **Lists of accounts:** one line each, with the name and its one action. What affects all of them is in the menu of the panel.
- **Lists of deployments:** a status dot, a title, and a line below that starts with the status in words. The audit log has no dot: nearly every entry succeeded, so only a failure is named. Filters are one search field and one dropdown.
- **Charts:** metrics that explain each other show side by side with one time range, and the pointer marks the same moment in all of them.
- **Health:** one box for each hour and each day. A box takes the color of the worst state in it, and its tooltip says how long each state lasted.
- **Topology:** the master on the left, the workers on the right, and the services of each node in its card, grouped by project.
- **Live:** the map has the full width and the log lies under it, one request a line. The header of the log is one line: search, one filter button, and a menu for the rest.
- **Timeline:** a dot with a halo in the status color, a line down to the next event, then title, detail and time.
- **Toast:** says what a write did, after the server has answered. Errors stay beside their form.
- **Tooltip:** every `title` attribute is drawn as a tooltip of the console.
- **Focus:** 1px, never a thick ring. A field darkens its border, a button gets a 1px outline just outside it. The search field inside a dropdown shows only the text cursor.

## Do's and Don'ts

- Do show real figures, or say that there are none.
- Do give every view an empty, a loading and an error state.
- Don't use em dashes in interface text.
- Don't add a second line that repeats the first.
- Don't draw two lines with nothing between them, such as a divider under a header and another above the first row. The same goes for a dashed box inside a panel.
- Don't put a panel frame around a panel that is already inside one.
