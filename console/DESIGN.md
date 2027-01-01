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
  brand-text: "#a84b2e"
  warn-fill: "#c48a00"
  cpu: "#c25a3c"
  memory: "#3862b5"
  network: "#129aa4"
  disk: "#7a3a74"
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
    brand-text: "#e8805f"
    warn-fill: "#e0c25a"
    cpu: "#e8805f"
    memory: "#5b86e0"
    network: "#3db3a2"
    disk: "#a8579a"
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

The console follows the Tako brand (tako/ in gettako/brand). Each theme has one background: the sidebar, the page and the cards share it, and a thin line sets them apart. One tint marks what is selected or pointed at. The logo gives the interface its two colors: the slate of its arch for text and buttons, the rust of its arms for lines.

A card stands like the arch of the mark, round at the top and close to square at its feet. In the navigation a rust line branches from the title of a group to the open page, like an arm of the mark.

Status colors are only for status. No sample figures, faces or ratings: everything on screen comes from the cluster.

Dials: ENERGY 2, RHYTHM 2, MOTION 1.

## Colors

The theme is Paper and Night: white in light, the Night page of the brand in dark, with slate for text and buttons. Light or dark follows the system until the toggle in the header is used. There is no choice of other themes.

Rust draws lines, as the arms do in the logo: the line in the navigation and the icon it leads to, the links between the master and its workers in the topology and on the Live map, the line under a text link, and the map of the sign-in page. It never fills a button, a label or a meter, where it could pass for a warning. Small text in rust uses `brand-text`. The logo is a slate arch, the color of the text, with two rust arms; on dark surfaces the arch turns off-white and the rust lighter. The primary color is close to the text color, so a text link is always underlined.

Green, yellow and red mean ok, warning and danger, and nothing else. An operator has to see a failed service at a glance. A yellow dot or bar uses `warn-fill`, because the yellow for text looks brown as a fill. An environment, a role or a type of service is no status, so it stays neutral.

In a chart, each metric keeps one color on every page: CPU rust, memory blue, network teal, disk plum. The four stay apart for color-blind readers in light and dark (every pair was checked in a simulation of color blindness). The name of the metric is always written beside them. A second line in the same chart, such as outgoing traffic, is slate and dashed.

Backgrounds are flat: no gradient, glow, dots or texture behind content, also under the line of a chart.

Text pairs meet WCAG AA in light and dark.

## Typography

Inter for the interface, Iosevka for hosts, hashes and logs. The heaviest weight is 500; size and color carry the hierarchy. A page title is 20px, a dialog title 18px, a figure in a metric 24px, a panel title 14px and a table 13px. Everything short that names a place, a figure or an action has a capital on every word, except small words inside it: titles, tabs, section headings, labels of figures and table column headers, such as "Disk Allocation" and "Requests per Hour". Sentences, values, status words and the labels of form fields are written in sentence case. Nothing is in spaced capitals.

## Layout

The sidebar is 240px, 68px collapsed, with a line on its right. Content is at most 1440px wide, except on the Live page. Below 1024px the sidebar gives way to a tab bar at the bottom. There a main control is 44px high and columns stack.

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
- **Buttons:** 36px, or 32px in a toolbar, a card or a table. On a phone the main ones, tabs and filters are 44px and the rest 36px. No other size, and a page never sets its own height. One filled button in a view, the others have a border. A page header on a phone shows the main action, and a menu holds the rest.
- **Fields:** an input and a select have the height of the button beside them: 36px with 14px text, 32px with 12px text in a toolbar or a table, 44px on the sign-in page. These are the sizes `default`, `sm` and `lg`; on a phone they grow like the buttons. On a phone the text is 16px, because iOS zooms in on anything smaller.
- **Navigation:** the current item has the tint, a duotone icon and the rust line that leads to it. Counts sit in a small label at the end.
- **Tabs:** a tinted tray with the open section filled in the primary color. A switch between views, such as grid and table, has a raised chip instead (`Segmented`). No underlines. Tabs that do not fit fade out at the edge. The sections of the settings are one dropdown below 1024px.
- **Metrics:** one panel with lines between the figures.
- **Details of a figure:** a figure stays one glance, so a card in the row has no list that makes the others taller. What it is made of opens from an info button in its top right corner, on a click, with the largest part first.
- **Meters:** round at both ends, with the value beside them. Load is green, yellow above 60% and red above 80%, on every page. Progress is green.
- **Icons:** Phosphor. Regular for small icons in buttons, tables and menus; duotone for the current item in a navigation and for icons of 20px and up, such as empty views; bold for a check inside a small shape. One library, never a mix.
- **Dialogs:** every title starts with a 16px icon, red when the action destroys something. What is always needed is visible; the rest is folded under Options, with its current values beside it. The X closes a form, so it has no Cancel; only a question about something risky does. A run lists only the nodes that need a look.
- **Dashboard row:** up to four node cards, the ones of the nodes page without their actions, set the height. Recent activity is exactly as tall and scrolls. Backups are one line above it.
- **Status dot:** centered on its row, however many lines the row has.
- **Lists of accounts:** one line each, with the name and its one action. What affects all of them is in the menu of the panel.
- **Lists of deployments:** a status dot, a title, and a line below that starts with the status in words. The audit log has no dot: nearly every entry succeeded, so only a failure is named. Filters are one search field and one dropdown.
- **Tables:** a small screen hides the less important columns and never scrolls sideways. A row takes at most two lines and cuts off long text.
- **Logs:** one line an entry. On a phone the message has the full width, with its stage or time above it.
- **Charts:** metrics that explain each other show side by side with one time range, and the pointer marks the same moment in all of them. The area under a line is one flat tone of its color.
- **Health:** one box for each hour and each day. A box takes the color of the worst state in it, and its tooltip says how long each state lasted.
- **Topology:** the master on the left, the workers on the right, and the services of each node in its card, grouped by project. A rust line links them, a heartbeat on it is green, and a broken link is red and dashed.
- **Live:** the map has the full width and the log lies under it, one request a line. The header of the log is one line: search, one filter button, and a menu for the rest.
- **Timeline:** a dot with a halo in the status color, a line down to the next event, then title, detail and time.
- **Toast:** says what a write did, after the server has answered. Errors stay beside their form.
- **Tooltip:** every `title` attribute is drawn as a tooltip of the console.
- **Search and filters:** a search field has the thin line of a card, also in the header, and so do the filters beside it. They stand in one row (`FilterBar`). On a phone the filters are behind one button that counts the active ones. The fields of a form keep the stronger line.
- **Focus:** 1px, never a thick ring. A field darkens its border, a button gets a 1px outline just outside it. The search field inside a dropdown shows only the text cursor.

## Do's and Don'ts

- Do show real figures, or say that there are none.
- Do give every view an empty, a loading and an error state.
- Don't use em dashes in interface text.
- Don't add a second line that repeats the first.
- Don't draw two lines with nothing between them, such as a divider under a header and another above the first row. The same goes for a dashed box inside a panel.
- Don't add another background color to set something apart. Use a line or space.
