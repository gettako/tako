---
version: alpha
name: Tako
description: Console for a self-hosted deploy platform. A navy frame holds one light, rounded sheet with framed white panels.
colors:
  primary: "#1c398e"
  on-primary: "#ffffff"
  primary-tint: "#e9ecf5"
  frame: "#172e73"
  on-frame: "#d5ddf2"
  page: "#edf0f3"
  panel: "#ffffff"
  panel-frame: "#f8fafc"
  line: "#dfe3e8"
  text: "#314158"
  text-muted: "#566379"
  ok: "#2f7050"
  warn: "#8f6200"
  danger: "#b42318"
  on-danger: "#ffffff"
  brand: "#ff552e"
  dark:
    primary: "#8ba4e0"
    on-primary: "#0b0b0c"
    primary-tint: "#262c3b"
    frame: "#0b1226"
    on-frame: "#b9c4e0"
    page: "#121316"
    panel: "#1c1d1f"
    panel-frame: "#17181a"
    line: "#343537"
    text: "#f5f6f6"
    text-muted: "#a6a7a9"
    ok: "#6fb592"
    warn: "#d7a550"
    danger: "#f97066"
typography:
  heading-md:
    fontFamily: Inter
    fontSize: 24px
    fontWeight: 500
    lineHeight: 1.33
    letterSpacing: -0.6px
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
  label:
    fontFamily: Inter
    fontSize: 12px
    fontWeight: 500
    lineHeight: 1.33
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
  button-destructive:
    textColor: "{colors.on-danger}"
    backgroundColor: "{colors.danger}"
  logo:
    backgroundColor: "{colors.brand}"
---

# Tako Design System

## Overview

The look follows Midone (demo.midone-ui.com/billing), chosen by the owner. A navy frame carries the navigation. The work happens on one light sheet with rounded corners, and panels on that sheet are white with a thin tinted frame around them.

Dials: ENERGY 2, RHYTHM 2, MOTION 1.

## Colors

Navy is for the frame, the primary button, links and the selected state. The orange of the logo stays in the logo and in the setup drawing.

Green, yellow and red mean ok, warning and danger, and nothing else. An operator has to see a failed service at a glance.

Text pairs meet WCAG AA in both themes.

## Typography

Inter for the interface, Iosevka for hosts, hashes and logs. The heaviest weight is 500; size and color carry the hierarchy. Labels are written in sentence case, never in spaced capitals.

## Layout

The sidebar is 240px on the navy frame, 68px collapsed. From 1024px the sheet floats 8px inside the frame. Below that it fills the screen, with a tab bar at the bottom.

## Elevation & Depth

A panel has a hairline border, a 5px tinted frame and a soft shadow. A panel inside a panel has the border only. Menus and dialogs use a larger shadow.

## Shapes

Controls 9px, panels 11px inside a 15px frame, chips 7px. Status dots, switches and avatars are round.

## Motion

Animation explains a change of state. Only opacity and transform move, and `prefers-reduced-motion` turns it off.

## Components

- **Setup card:** the first panel of the dashboard until the cluster is set up. Finished steps are crossed out, the next one is highlighted and has the only button. The drawing on the right shows what the next step switches on. Every step is read from the cluster; none is ticked by hand.
- **Focus:** a 2px outline outside the control.

## Do's and Don'ts

- Do show real figures, or say that there are none.
- Do give every view an empty, a loading and an error state.
- Don't use em dashes in interface text.
- Don't add a second line that repeats the first.
- Don't put a panel frame around a panel that is already inside one.
