---
version: alpha
name: Tako
description: Console for a self-hosted deploy platform. One background per theme, thin lines, and cards shaped like the arch of the logo.
colors:
  primary: "#1d293d"
  on-primary: "#ffffff"
  page: "#ffffff"
  panel: "#ffffff"
  surface: "#eef2f6"
  chip: "#ffffff"
  line: "#d6dde6"
  line-strong: "#718099"
  text: "#1d293d"
  text-muted: "#4f5d73"
  ok: "#26694a"
  warn: "#705b00"
  danger: "#b42318"
  on-danger: "#ffffff"
  brand: "#c25a3c"
  dark:
    primary: "#f1f5f9"
    on-primary: "#111a2c"
    page: "#111a2c"
    panel: "#111a2c"
    surface: "#1f2a40"
    chip: "#34435c"
    line: "#2b3750"
    line-strong: "#74839e"
    text: "#f1f5f9"
    text-muted: "#a3b0c4"
    ok: "#6fb592"
    warn: "#e0c25a"
    danger: "#f97066"
    on-danger: "#111a2c"
    brand: "#e8805f"
  madako:
    primary: "#4a2420"
    on-primary: "#ffffff"
    page: "#f3eee9"
    panel: "#ffffff"
    surface: "#e9e4df"
    chip: "#ffffff"
    line: "#dccfc8"
    line-strong: "#857169"
    text: "#2b1714"
    text-muted: "#6b5a55"
    ok: "#26694a"
    warn: "#705b00"
    danger: "#b42318"
    on-danger: "#ffffff"
    brand: "#c25a3c"
  madako-dark:
    primary: "#f4e7e1"
    on-primary: "#2b1714"
    page: "#2b1714"
    panel: "#3a221d"
    surface: "#472c26"
    chip: "#5a3b33"
    line: "#5a3b33"
    line-strong: "#a08579"
    text: "#f4e7e1"
    text-muted: "#c9b3ab"
    ok: "#7cc19e"
    warn: "#e0c25a"
    danger: "#ff8f85"
    on-danger: "#2b1714"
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
  sm: 4px
  md: 6px
  lg: 8px
  xl: 10px
  card: 20px 20px 8px 8px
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
    textColor: "{colors.text-muted}"
    backgroundColor: "{colors.page}"
    width: 240px
  sidebar-dark:
    textColor: "{colors.dark.text-muted}"
    backgroundColor: "{colors.dark.page}"
  table-row:
    typography: "{typography.table}"
    textColor: "{colors.text}"
    backgroundColor: "{colors.panel}"
  page:
    textColor: "{colors.text-muted}"
    backgroundColor: "{colors.page}"
  page-dark:
    textColor: "{colors.dark.text-muted}"
    backgroundColor: "{colors.dark.page}"
  panel:
    textColor: "{colors.text}"
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.card}"
  panel-dark:
    textColor: "{colors.dark.text}"
    backgroundColor: "{colors.dark.panel}"
  selected:
    textColor: "{colors.primary}"
    backgroundColor: "{colors.surface}"
  selected-dark:
    textColor: "{colors.dark.primary}"
    backgroundColor: "{colors.dark.surface}"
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
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.lg}"
  tab-tray-dark:
    textColor: "{colors.dark.text}"
    backgroundColor: "{colors.dark.surface}"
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

The console follows the Tako brand (gettako/tako-brand). Each theme has one background: the sidebar, the page and the cards share it, and a thin line sets them apart. One tint marks what is selected or pointed at. The logo is the strongest color on the screen.

A card stands like the arch of the mark, round at the top and close to square at its feet. In the navigation a rust line branches from the title of a group to the open page, like an arm of the mark.

Status colors are only for status. No sample figures, faces or ratings: everything on screen comes from the cluster.

Dials: ENERGY 2, RHYTHM 2, MOTION 1.

## Colors

There are three palettes, each with a light and a dark theme. A user picks one on the profile page; the browser keeps it. Light or dark follows the system until the toggle in the header is used.

- **Paper and Night:** the default. White, and the Night page of the brand, with slate for text and buttons.
- **Cream and Madako:** the warm pair of the brand, with maroon for text and buttons. Here a card is one step lighter than the page.
- **Slate:** the first look of the console, in the style of Midone. A dark slate frame holds a rounded sheet, panels have a tinted frame and a soft shadow, and the open tab is a raised pill. The rest of this document describes the other two.

A palette is CSS only: the default is in `globals.css`, each other one in its own file in `app/themes`, and its name and preview in `lib/palette.ts`. A component never asks which palette is on. A color written in a component does not follow the palette, so use a token.

Rust belongs to the logo, the line in the navigation and the map of the sign-in page. The logo is a maroon arch with two rust arms; on dark surfaces the arch turns cream and the rust lighter. The primary color is close to the text color, so a text link is always underlined.

Green, yellow and red mean ok, warning and danger, and nothing else. An operator has to see a failed service at a glance.

Text pairs meet WCAG AA in every theme.

## Typography

Inter for the interface, Iosevka for hosts, hashes and logs. The heaviest weight is 500; size and color carry the hierarchy. A page title is 20px, a dialog title 18px, a figure in a metric 24px, a panel title 14px and a table 13px. Labels are written in sentence case, never in spaced capitals.

## Layout

The sidebar is 240px, 68px collapsed, with a line on its right. Content is at most 1440px wide, except on the Live page. Below 1024px the sidebar gives way to a tab bar at the bottom. There a touch target is at least 44px and columns stack.

Cards are 24px apart in both directions, on every page and at every width.

One line, from edge to edge, separates the header of a panel from its content. The buttons in the header have a border; the filled one saves or confirms. A table runs to both edges and to the bottom of its panel; its first and last cells keep the padding of the header.

## Elevation & Depth

The page is flat: a panel has a line around it and no shadow. An empty, loading or error view that stands on the page is a panel like any other. Only what floats has a shadow: menus, dialogs, and the raised chip in a tray.

## Shapes

Panels and dialogs have the arch: 20px at the top, 8px at the bottom. A panel of one line, such as the backups on the dashboard, has 10px all round, because the arch makes it look like a tab. Controls and navigation items have 8px or 6px, small labels 4px. Status dots, switches and avatars are round.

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
- **Navigation:** the current item has the tint, a duotone icon and the rust line that leads to it. Counts sit in a small label at the end.
- **Tabs:** a tinted tray with the open section filled in the primary color. A switch between views, such as grid and table, has a raised chip instead. No underlines.
- **Metrics:** one panel with lines between the figures.
- **Meters:** round at both ends. The load of a node turns yellow above 60% and red above 80%. Progress and steps stay neutral.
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
- Don't add another background color to set something apart. Use a line or space.
