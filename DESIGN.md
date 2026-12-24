---
version: alpha
name: Docs
description: |
  Tako's design system is a clean, minimalist documentation interface built on a
  neutral foundation with strong typographic hierarchy. The aesthetic emphasizes
  clarity and approachability, using sharp geometry (zero border radius
  throughout) and restrained use of colour to guide attention. The brand accent
  appears sparingly—primarily in the logo mark and strategic link
  highlights—allowing the content and typography to dominate. The system
  embraces negative space and relies on a carefully calibrated grey scale to
  establish depth and hierarchy without ornamentation. This is a working
  platform for developers, so the design prioritises readability, scannability,
  and a no-nonsense visual language that gets out of the way of technical
  documentation.
colors:
  primary: "#FFFFFF"
  link: "#DB3E1F"
  ink: "#1D1817"
  body: "#2C2726"
  muted: "#45403F"
  faint: "#565150"
  hairline: "#E4E4E7"
  neutral-1: "#F4EFEE"
  neutral-2: "#767170"
  neutral-3: "#000000"
typography:
  heading-md:
    fontFamily: Inter
    fontSize: 36px
    fontWeight: 600
    lineHeight: 1.11
    letterSpacing: -1.08px
  heading-sm:
    fontFamily: Inter
    fontSize: 24px
    fontWeight: 600
    lineHeight: 1.33
    letterSpacing: -0.72px
  heading-xs:
    fontFamily: Inter
    fontSize: 16px
    fontWeight: 600
    lineHeight: 1.5
    letterSpacing: -0.48px
  body-lg:
    fontFamily: Inter
    fontSize: 18px
    fontWeight: 400
    lineHeight: 1.56
    letterSpacing: 0px
  body-md:
    fontFamily: Inter
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.75
    letterSpacing: 0px
  body-md-strong:
    fontFamily: Inter
    fontSize: 16px
    fontWeight: 600
    lineHeight: 1.75
    letterSpacing: 0px
  body-sm:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.43
    letterSpacing: 0px
  body-sm-loose:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.71
    letterSpacing: 0px
  body-sm-strong:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 500
    lineHeight: 1.43
    letterSpacing: 0px
  button-md:
    fontFamily: Inter
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.5
    letterSpacing: 0px
  button-sm:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 600
    lineHeight: 1.71
    letterSpacing: -0.42px
  button-xs:
    fontFamily: Inter
    fontSize: 12px
    fontWeight: 600
    lineHeight: 1.33
    letterSpacing: 0px
  label:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 600
    lineHeight: 1.43
    letterSpacing: 0px
  caption:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.14
    letterSpacing: 0px
  code-md:
    fontFamily: "Geist Mono"
    fontSize: 14px
    fontWeight: 500
    lineHeight: 1.5
    letterSpacing: 0px
  code-sm:
    fontFamily: "Geist Mono"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 1.5
    letterSpacing: 0px
  code-xs:
    fontFamily: "Geist Mono"
    fontSize: 11px
    fontWeight: 500
    lineHeight: 1.82
    letterSpacing: 1.54px
    textTransform: uppercase
rounded:
  none: 0px
spacing:
  xxs: 4px
  xs: 8px
  sm: 12px
  md: 16px
  lg: 20px
  xl: 24px
  xxl: 28px
  xxxl: 32px
  section: 40px
  band: 48px
borderWidths:
  thin: 1px
shadows:
  sm: "oklab(0.70964 0.00517645 0.00311226 / 0.3) 0px 0px 0px 1px"
elevationStrategy: single-tier
themes:
  derived: dark   # the other theme is the site's measured palette
  light:
    bg: "#FFFFFF"
    surface: "#F7F7F7"
    surfaceRaised: "#EEEEEE"
    text: "#1D1817"
    textMuted: "#2C2726"
    border: "#E4E4E7"
    accent: "#DB3E1F"
    accentFg: "#000000"
    focusRing: "#DB3E1F"
    elevation: shadow
  dark:
    bg: "#140C0B"
    surface: "#221B1A"
    surfaceRaised: "#2E2726"
    text: "#FEF7F6"
    textMuted: "#A59E9D"
    border: "#3A3332"
    accent: "#E14B2D"
    accentFg: "#0B0B0C"
    focusRing: "#DB3E1F"
    elevation: "border+surface"
components:
  button-outline:
    typography: "{typography.button-md}"
    textColor: "{colors.faint}"
    border: "1px solid oklab(0.910331 0.00486711 0.00292403 / 0.7)"
    height: 34px
    padding: "8px 14px 8px 14px"
    backgroundColor: "oklab(0.999994 0.0000455678 0.0000200868 / 0.5)"
  button-icon:
    typography: "{typography.button-md}"
    textColor: "{colors.faint}"
    height: 20px
    backgroundColor: "oklab(0.910331 0.00486711 0.00292403 / 0.5)"
  button-text:
    typography: "{typography.body-sm-loose}"
    textColor: "{colors.neutral-2}"
    height: 36px
    padding: "0px 12px 0px 14px"
    boxShadow: "rgba(0, 0, 0, 0) 0px 0px 0px 0px, rgba(0, 0, 0, 0) 0px 0px 0px 0px, rgba(0, 0, 0, 0) 0px 0px 0px 0px, oklab(0.70964 0.00517645 0.00311226 / 0.3) 0px 0px 0px 1px, rgba(0, 0, 0, 0) 0px 0px 0px 0px"
    backgroundColor: "{colors.primary}"
  button-text-sm:
    typography: "{typography.button-sm}"
    textColor: "{colors.muted}"
    height: 24px
  button-icon-2:
    typography: "{typography.button-md}"
    textColor: "rgb(165, 160, 159)"
    height: 20px
  card:
    typography: "{typography.body-md}"
    textColor: "{colors.muted}"
    border: "1px solid {colors.hairline}"
    backgroundColor: "{colors.primary}"
  card-lg:
    typography: "{typography.body-md}"
    textColor: "{colors.muted}"
  navigation:
    typography: "{typography.button-md}"
    textColor: "{colors.neutral-2}"
  footer:
    typography: "{typography.button-md}"
    textColor: "{colors.neutral-2}"
    border: "1px solid {colors.neutral-1}"
    padding: "40px 0px 112px 0px"
  link:
    typography: "{typography.body-sm}"
    textColor: "{colors.neutral-2}"
  link-2:
    typography: "{typography.body-md-strong}"
    textColor: "oklch(0.21 0.034 264.665)"
states:
  link-focus:
    target: link
    state: focus
    outline: "rgb(22, 96, 243) solid 2px"
    outlineColor: "rgb(22, 96, 243)"
    outlineWidth: 2px
  link-hover:
    target: link
    state: hover
    opacity: 1
  nav-hover:
    target: nav
    state: hover
    borderColor: "rgba(255, 255, 255, 0.2)"
  other-hover:
    target: other
    state: hover
    backgroundColor: "oklab(0.923175 0.00169089 0.00192583 / 0.5)"
  button-hover:
    target: button
    state: hover
    textColor: "rgba(255, 255, 255, 0.6)"
  other-focus-visible:
    target: other
    state: focus-visible
    outlineWidth: 1px
breakpoints:
  - width: 375
    containerWidth: 311
    gridColumns: 1
    navLinksVisible: 1
    menuToggleVisible: false
    headingPx: 30
    bodyPx: 16
    sectionPaddingX: 0
  - width: 768
    containerWidth: 704
    gridColumns: 2
    navLinksVisible: 1
    menuToggleVisible: false
    headingPx: 36
    bodyPx: 16
    sectionPaddingX: 0
  - width: 1024
    containerWidth: 1024
    gridColumns: 2
    navLinksVisible: 22
    menuToggleVisible: false
    headingPx: 36
    bodyPx: 16
    sectionPaddingX: 0
  - width: 1280
    containerWidth: 1280
    gridColumns: 2
    navLinksVisible: 26
    menuToggleVisible: false
    headingPx: 36
    bodyPx: 16
    sectionPaddingX: 0
  - width: 1440
    containerWidth: 1440
    gridColumns: 2
    navLinksVisible: 26
    menuToggleVisible: false
    headingPx: 36
    bodyPx: 16
    sectionPaddingX: 0
coverage:
  statesFound: 61
  gradientsFound: 0
  rolesUnassigned: 3
  archetypesUnnamed: 0
  archetypesDetected: 0
  responsiveMeasured: true
  stylesheetsBlocked: false
  semanticRampDeclared: false
---

# Design System Inspired by Tako

---

**TOKENS**

```yaml
colors:
  primary: "#FFFFFF"
  link: "#DB3E1F"
  ink: "#1D1817"
  body: "#2C2726"
  muted: "#45403F"
  faint: "#565150"
  hairline: "#E4E4E7"
  neutral-1: "#F4EFEE"
  neutral-2: "#767170"
  neutral-3: "#000000"

typography:
  heading-md:
    size: 36px
    weight: 600
    lineHeight: 1.11
    letterSpacing: -1.08px
  heading-sm:
    size: 24px
    weight: 600
    lineHeight: 1.33
    letterSpacing: -0.72px
  heading-xs:
    size: 16px
    weight: 600
    lineHeight: 1.5
    letterSpacing: -0.48px
  body-lg:
    size: 18px
    weight: 400
    lineHeight: 1.56
    letterSpacing: 0px
  body-md:
    size: 16px
    weight: 400
    lineHeight: 1.75
    letterSpacing: 0px
  body-md-strong:
    size: 16px
    weight: 600
    lineHeight: 1.75
    letterSpacing: 0px
  body-sm:
    size: 14px
    weight: 400
    lineHeight: 1.43
    letterSpacing: 0px
  body-sm-loose:
    size: 14px
    weight: 400
    lineHeight: 1.71
    letterSpacing: 0px
  body-sm-strong:
    size: 14px
    weight: 500
    lineHeight: 1.43
    letterSpacing: 0px
  button-md:
    size: 16px
    weight: 400
    lineHeight: 1.5
    letterSpacing: 0px
  button-sm:
    size: 14px
    weight: 600
    lineHeight: 1.71
    letterSpacing: -0.42px
  button-xs:
    size: 12px
    weight: 600
    lineHeight: 1.33
    letterSpacing: 0px
  caption:
    size: 14px
    weight: 400
    lineHeight: 1.14
    letterSpacing: 0px
  label:
    size: 14px
    weight: 600
    lineHeight: 1.43
    letterSpacing: 0px
  code-xs:
    size: 11px
    weight: 500
    lineHeight: 1.82
    letterSpacing: 1.54px
  code-sm:
    size: 12px
    weight: 500
    lineHeight: 1.5
    letterSpacing: 0px
  code-md:
    size: 14px
    weight: 500
    lineHeight: 1.5
    letterSpacing: 0px

spacing:
  xxs: 4px
  xs: 8px
  sm: 12px
  md: 16px
  lg: 20px
  xl: 24px
  xxl: 28px
  xxxl: 32px
  section: 40px
  band: 48px

rounded:
  none: 0px

shadows:
  sm: "rgba(0, 0, 0, 0) 0px 0px 0px 0px, rgba(0, 0, 0, 0) 0px 0px 0px 0px, rgba(0, 0, 0, 0) 0px 0px 0px 0px, oklab(0.70964 0.00517645 0.00311226 / 0.3) 0px 0px 0px 1px, rgba(0, 0, 0, 0) 0px 0px 0px 0px"

zIndex:
  dropdown: 10
  dropdownAlt: 20
  dropdownMax: 30
  modal: 45

breakpoints:
  mobile: 375px
  tablet: 768px
  desktop: 1024px
  wide: 1280px
  ultrawide: 1440px
```

---

## 1. Visual Theme & Atmosphere

Tako's design system is a clean, minimalist documentation interface built on a neutral foundation with strong typographic hierarchy. The aesthetic emphasizes clarity and approachability, using sharp geometry (zero border radius throughout) and restrained use of colour to guide attention. The brand accent appears sparingly—primarily in the logo mark and strategic link highlights—allowing the content and typography to dominate. The system embraces negative space and relies on a carefully calibrated grey scale to establish depth and hierarchy without ornamentation. This is a working platform for developers, so the design prioritises readability, scannability, and a no-nonsense visual language that gets out of the way of technical documentation.

**Key Characteristics**

- Sharp, square geometry—zero border radius on all interactive elements
- Neutral-dominant palette with intentional, sparsecolour accents
- Typography-led hierarchy with tight, negative letter-spacing on display sizes
- Monospace code styles for technical clarity
- Minimal elevation; flat design with thin borders instead of shadows
- Sidebar navigation model with clear section grouping
- High contrast text (`{colors.ink}` on white) for accessibility
- No decorative elements—every visual decision serves function

## 2. Color Palette & Roles

### Primary & Brand

- **Primary** (`{colors.primary}` — `#FFFFFF`): Reserved for primary interactive elements and the brand accent in logos; also serves as the dominant surface colour for all content areas.

### Interactive & Link

- **Link** (`{colors.link}` — `#DB3E1F`): Inline hyperlinks and focal call-to-action elements; warm terracotta that contrasts with the neutral palette.

### Neutral Scale (Text & Surfaces)

- **Ink** (`{colors.ink}` — `#1D1817`): Headings and primary body text; near-black with slight warmth for approachability.
- **Body** (`{colors.body}` — `#2C2726`): Secondary body copy and default text; marginally lighter than ink for subtle visual hierarchy.
- **Muted** (`{colors.muted}` — `#45403F`): Captions, secondary labels, and placeholder text; mid-grey for de-emphasis.
- **Faint** (`{colors.faint}` — `#565150`): Tertiary text and subtle metadata; darker grey for minimal visual weight.

### Surface & Borders

- **Hairline** (`{colors.hairline}` — `#E4E4E7`): 1px dividers, borders on cards, and subtle section separation; very light neutral.
- **Neutral-1** (`{colors.neutral-1}` — `#F4EFEE`): Decorative surface tint; pale beige used for subtle background variation.

### Decorative Neutrals (No Assigned Role)

- **Neutral-2** (`{colors.neutral-2}` — `#767170`): Extracted but unassigned; mid-grey decorative element.
- **Neutral-3** (`{colors.neutral-3}` — `#000000`): Extracted but unassigned; pure black reserve.

## 3. Typography Rules

### Font Family

**Primary Font:** Inter  
Fallback stack: `Inter, system-ui, -apple-system, sans-serif`

**Code Font:** Geist Mono  
Fallback stack: `Geist Mono, ui-monospace, Menlo, monospace`

### Hierarchy

| Role | Font | Size | Weight | Line Height | Letter Spacing | Notes |
|---|---|---|---|---|---|---|
| Heading (Display) | Inter | 36px | 600 | 1.11 | -1.08px | `{typography.heading-md}`—used for page titles; tight negative tracking for impact |
| Heading (Large) | Inter | 24px | 600 | 1.33 | -0.72px | `{typography.heading-sm}`—section headers; reduced tracking vs. display |
| Heading (Small) | Inter | 16px | 600 | 1.5 | -0.48px | `{typography.heading-xs}`—subsections and callouts |
| Body (Large) | Inter | 18px | 400 | 1.56 | 0px | `{typography.body-lg}`—introductory or featured text |
| Body (Regular) | Inter | 16px | 400 | 1.75 | 0px | `{typography.body-md}`—default paragraph text |
| Body (Regular Strong) | Inter | 16px | 600 | 1.75 | 0px | `{typography.body-md-strong}`—bold inline or highlights |
| Body (Small) | Inter | 14px | 400 | 1.43 | 0px | `{typography.body-sm}`—secondary text, captions, links |
| Body (Small Loose) | Inter | 14px | 400 | 1.71 | 0px | `{typography.body-sm-loose}`—loose-set body for readability |
| Body (Small Strong) | Inter | 14px | 500 | 1.43 | 0px | `{typography.body-sm-strong}`—semi-bold secondary text |
| Button (Medium) | Inter | 16px | 400 | 1.5 | 0px | `{typography.button-md}`—primary button text |
| Button (Small) | Inter | 14px | 600 | 1.71 | -0.42px | `{typography.button-sm}`—compact button labels with tracking |
| Button (Extra Small) | Inter | 12px | 600 | 1.33 | 0px | `{typography.button-xs}`—tiny action labels |
| Caption | Inter | 14px | 400 | 1.14 | 0px | `{typography.caption}`—metadata and image captions |
| Label (Table Header) | Inter | 14px | 600 | 1.43 | 0px | `{typography.label}`—table column headings and form labels |
| Code (Extra Small) | Geist Mono | 11px | 500 | 1.82 | 1.54px (uppercase) | `{typography.code-xs}`—section labels in monospace; uppercase with letter-spacing |
| Code (Small) | Geist Mono | 12px | 500 | 1.5 | 0px | `{typography.code-sm}`—inline code snippets |
| Code (Medium) | Geist Mono | 14px | 500 | 1.5 | 0px | `{typography.code-md}`—code blocks and terminal output |

### Principles

- **Negative letter-spacing on display sizes** (`-1.08px` on 36px headings, `-0.72px` on 24px) creates visual weight and sophistication; never eliminate this tracking.
- **Line-height increases proportionally** as size decreases (11px code uses 1.82; 36px heading uses 1.11) to maintain comfortable reading rhythm across scales.
- **Weight hierarchy is subtle**: body text is 400, secondary strong is 500, and headings jump to 600—avoid introducing intermediate weights.
- **Monospace code is always mid-grey** (`{colors.muted}` or `{colors.faint}`) against white to signal technical content without overwhelming.
- **Inter is used for all UI text**; Geist Mono is reserved for code and technical labels only.

## 4. Component Stylings

### Buttons

#### Button — Outline (Secondary)
- **Background**: `oklab(0.999994 0.0000455678 0.0000200868 / 0.5)` (semi-transparent white)
- **Text Color**: `{colors.muted}` (`#45403F`)
- **Font**: `{typography.button-md}` (16px, weight 400)
- **Padding**: `{spacing.xs}` 14px (`8px 14px 8px 14px`)
- **Border**: `1px solid oklab(0.910331 0.00486711 0.00292403 / 0.7)` (soft hairline)
- **Border Radius**: `{rounded.none}` (sharp corners)
- **Height**: 34px
- **Box Shadow**: none
- **Hover State**: Text color shifts (use `{colors.body}` for deeper emphasis)

#### Button — Icon
- **Background**: `oklab(0.910331 0.00486711 0.00292403 / 0.5)` (subtle surface tint)
- **Icon Color**: `{colors.muted}` (`#45403F`)
- **Size**: 20px × 20px
- **Padding**: none (`0px 0px 0px 0px`)
- **Border**: none
- **Border Radius**: `{rounded.none}`
- **Box Shadow**: none
- **Hover State**: Icon colour brightens to `{colors.body}`

#### Button — Text (Tertiary)
- **Background**: `{colors.primary}` (`#FFFFFF`)
- **Text Color**: `{colors.neutral-2}` (`#767170`)
- **Font**: `{typography.button-md}` (16px, weight 400)
- **Padding**: `0px 12px` (horizontal only)
- **Border**: `1px solid oklab(0.70964 0.00517645 0.00311226 / 0.3)` (subtle shadow outline via border)
- **Border Radius**: `{rounded.none}`
- **Height**: 36px
- **Box Shadow**: `{shadows.sm}` (1px border-based elevation only)
- **Hover State**: Background remains white; text colour deepens

#### Button — Text Small
- **Background**: transparent
- **Text Color**: `{colors.muted}` (`#45403F`)
- **Font**: `{typography.button-sm}` (14px, weight 600, letter-spacing -0.42px)
- **Padding**: none
- **Border**: none
- **Border Radius**: `{rounded.none}`
- **Height**: 24px
- **Hover State**: Text colour moves to `{colors.body}`

### Cards & Containers

#### Card — Default
- **Background**: `{colors.primary}` (`#FFFFFF`)
- **Border**: `1px solid {colors.hairline}` (`#E4E4E7`)
- **Border Radius**: `{rounded.none}` (sharp corners)
- **Padding**: none (content handles own spacing)
- **Text Color**: `{colors.muted}` (`#45403F`)
- **Font**: `{typography.body-md}` (16px, weight 400)
- **Line Height**: 1.75 (28px)
- **Dimensions**: typically 376px wide, 158px tall (measured)
- **Box Shadow**: none
- **Hover State**: Border colour may shift; no shadow lift

#### Card — Large (Full-Width Variant)
- **Background**: transparent
- **Border**: none
- **Border Radius**: `{rounded.none}`
- **Text Color**: `{colors.muted}` (`#45403F`)
- **Font**: `{typography.body-md}` (16px, weight 400)
- **Dimensions**: 768px wide, 348px tall (measured)
- **Box Shadow**: none
- **Use Case**: Wide content blocks or hero sections; relies on content hierarchy, not visual frame

### Inputs & Forms

No explicit form component data was extracted. Refer to Known Gaps. Use `{typography.body-md}` for input text and `{colors.hairline}` for borders; follow button patterns for submit actions.

### Navigation

#### Navigation — Sidebar
- **Background**: transparent
- **Text Color**: `{colors.neutral-2}` (`#767170`)
- **Font**: `{typography.body-md}` (16px, weight 400)
- **Border**: none (or `0px solid oklab(0.910331 0.00486711 0.00292403 / 0.7)` if section dividers are needed)
- **Border Radius**: `{rounded.none}`
- **Dimensions**: 272px wide (measured sidebar)
- **Padding**: none (child items handle spacing)
- **Box Shadow**: none
- **Hover State**: Text colour brightens to `{colors.body}` or `{colors.link}` for active items

#### Navigation — Links
- **Text Color** (default): `{colors.neutral-2}` (`#767170`)
- **Text Color** (active/on-page): `{colors.link}` (`#DB3E1F`)
- **Font**: `{typography.body-md}` (16px, weight 400) or `{typography.body-sm}` (14px for secondary items)
- **Underline**: none; use text colour shift to signal state
- **Hover State**: Text colour moves toward `{colors.link}`; focus outline is `2px solid rgb(22, 96, 243)` (from focus-visible rule)
- **Active State**: Text becomes `{colors.link}` without underline

## 5. Layout Principles

### Spacing System

Base unit: `{spacing.xs}` = 8px

**Scale in use:**
- `{spacing.xxs}` = 4px — micro spacing (between tight elements)
- `{spacing.xs}` = 8px — compact margins and padding
- `{spacing.sm}` = 12px — small section offsets
- `{spacing.md}` = 16px — standard padding and gaps
- `{spacing.lg}` = 20px — generous breathing room
- `{spacing.xl}` = 24px — large component spacing
- `{spacing.xxl}` = 28px — section breaks
- `{spacing.xxxl}` = 32px — major separation
- `{spacing.section}` = 40px — between major content blocks
- `{spacing.band}` = 48px — full-width section padding and footer offsets

**Usage context:**
- Card internal padding: typically `{spacing.md}` (16px)
- Section top/bottom padding: `{spacing.section}` (40px) on desktop
- Sidebar section gap: `{spacing.md}` or `{spacing.lg}`
- Button padding: horizontal `{spacing.sm}` to `{spacing.md}`; vertical `{spacing.xs}`

### Grid & Container

**Max width:** 1440px at the ultra-wide breakpoint (`{breakpoints.ultrawide}`)

**Content column widths (measured):**
- 375px mobile: 311px usable content
- 768px tablet: 704px usable content
- 1024px and above: full viewport (1024px, 1280px, 1440px respectively)

**Two-column layout on desktop:** sidebar (272px) + main content area. At tablet and below, sidebar stacks above or collapses into a toggle.

**Section pattern:** full-width sections with symmetric padding, typically `{spacing.band}` (48px) on sides at large breakpoints, reducing to `{spacing.md}` (16px) on mobile.

### Whitespace Philosophy

Negative space is a design tool here, not an oversight. The system avoids ornamentation and relies on breathing room between sections. Cards are bordered, not shadowed, to maintain a flat, approachable feel. Content should never feel cramped; use `{spacing.section}` generously between major topics and `{spacing.md}` between paragraphs. Headings sit with ample top margin (`1.5em` or `{spacing.lg}` minimum) to ensure they read as section breaks, not just bold text.

### Border Radius Scale

The entire system uses a single radius value:

- `{rounded.none}` = 0px — applied to all buttons, cards, images, and interactive elements

This hard-edged, geometric aesthetic is fundamental to Tako's visual identity. No pill-shaped or rounded variants exist. Every corner is sharp.

### Border Widths

- **Thin** (`1px`): used on card borders, button outlines, and dividers (`{colors.hairline}` and soft grey strokes)

Buttons rarely use visible borders; when present, they are `1px` with a soft shadow-like oklab color to suggest depth without elevation.

## 6. Depth & Elevation

| Level | Treatment | Use |
|---|---|---|
| Flat | No shadow; solid background or border only | Cards with hairline borders; most UI elements |
| Subtle | `{shadows.sm}` (1px border in soft shadow colour) | Button outlines; mild lift suggestion |

**Shadow Philosophy:**

The system avoids traditional drop shadows. Depth comes from colour blocking (white vs. tinted surfaces) and hairline borders using soft grey (`oklab(0.70964 0.00517645 0.00311226 / 0.3)`). The single shadow value—`{shadows.sm}`—is primarily a visual accent on button outlines, not an elevation tool. This keeps the design flat and approachable, appropriate for documentation that should feel straightforward and unintimidating.

### Opacity Levels

No explicit opacity ramp was extracted from the site's core styles. Buttons and overlays use semi-transparent backgrounds (e.g., `oklab(0.999994 0.0000455678 0.0000200868 / 0.5)` for a faint white tint), but these are component-specific rather than a semantic opacity scale. See Known Gaps.

### Z-index / Layering

- **Base / Default**: 0
- **Dropdown / Popover** (tier 1): `{zIndex.dropdown}` = 10
- **Dropdown / Popover** (tier 2): 20
- **Dropdown / Popover** (tier 3): 30
- **Modal / Critical Overlay**: `{zIndex.modal}` = 45

The layering strategy is minimal and explicitly tiered for predictable stacking. Only modals and critical overlays exceed z-index 30.

## 7. Do's and Don'ts

### Do

- **Use `{colors.ink}` for all headings** (`#1D1817`). It is the established text hierarchy anchor.
- **Maintain negative letter-spacing on display type**: -1.08px on 36px, -0.72px on 24px. This is signature to the system.
- **Apply `{rounded.none}` to every button, card, and form input**. Sharp corners are non-negotiable.
- **Layer depth with borders and colour, not shadows**. Use `{colors.hairline}` (`#E4E4E7`) for card borders and `{colors.link}` (`#DB3E1F`) for accent strokes.
- **Reserve `{colors.link}` (`#DB3E1F`) for hyperlinks and primary CTA buttons only**. It is the colour accent and must remain focal.
- **Use the full spacing scale**: lean on `{spacing.section}` and `{spacing.band}` for breathing room between major sections.
- **Keep type hierarchy subtle**: 400 for body, 500 for secondary strong, 600 for headings. Do not introduce intermediate weights.
- **Respect the sidebar navigation model** on desktop. Keep nav links at `{typography.body-md}` or `{typography.body-sm}` and use colour (not underlines) to signal active state.
- **Test focus states on links and buttons**: blue outline (`rgb(22, 96, 243)`) is the browser default and is acceptable.

### Don't

- **Do not round any interactive element**. Avoid `border-radius` > 0 on buttons, cards, or inputs.
- **Do not add drop shadows** to general UI. Shadows are reserved for edge cases; use borders and colour shifts instead.
- **Do not use decorative colors** (`{colors.neutral-2}`, `{colors.neutral-3}`) as primary text. They are extracted but have no assigned role; stick to `{colors.ink}`, `{colors.body}`, and `{colors.muted}`.
- **Do not override the established heading letter-spacing**. Negative tracking is deliberate and signals hierarchy.
- **Do not apply `{colors.link}` to non-interactive text**. Reserve it for links, buttons, and critical CTAs.
- **Do not use small font sizes** (`11px` or `12px`) for body text. Code can be `{typography.code-sm}` (12px), but paragraphs must be `{typography.body-md}` (16px) minimum.
- **Do not introduce new semantic colors**. The site has no error/success/warning palette; use `{colors.link}` or `{colors.muted}` for all state messaging.
- **Do not embed content inside padded containers without explicit spacing**. Cards have no internal padding; content must manage its own margins.
- **Do not hide navigation elements on desktop**. The sidebar remains visible at breakpoints `{breakpoints.desktop}` (1024px) and above.

## 8. Responsive Behavior

### Breakpoints

| Viewport | Breakpoint | Key Changes |
|---|---|---|
| Mobile | `{breakpoints.mobile}` = 375px | 1-column layout; content width 311px; heading size 30px (smaller than desktop); nav menu is hidden or collapsible |
| Tablet | `{breakpoints.tablet}` = 768px | Content width 704px; 2-column grid possible; heading remains 30px; nav may show toggle |
| Desktop | `{breakpoints.desktop}` = 1024px | Sidebar (272px) + main content (752px); heading size 36px; all nav links visible; full-size buttons |
| Wide | `{breakpoints.wide}` = 1280px | Full-width content (1280px); sidebar remains 272px; no layout change but typography remains at 36px |
| Ultra-Wide | `{breakpoints.ultrawide}` = 1440px | Max usable width (1440px); sidebar + main; typography unchanged |

**Specific changes:**
- **Largest heading size:** 30px at mobile; 36px at tablet and above (`{typography.heading-md}` only applies at desktop+)
- **Body text:** Consistent at 16px (`{typography.body-md}`) across all breakpoints
- **Section padding-x:** 0px measured at all breakpoints (content margin is handled by container or parent grid, not section direct padding)
- **Sidebar visibility:** Hidden on mobile (<768px), visible on tablet (768px+), remains visible on desktop and above

### Touch Targets

No explicit touch target data was extracted. Recommended minimums based on measured component heights:
- **Buttons**: 36px height minimum (`{typography.button-md}` with padding)
- **Link/clickable text**: 24px line-height minimum
- **Sidebar nav items**: 36–40px height for touch comfort (pad list items accordingly)

Apply `{spacing.sm}` (12px) or `{spacing.md}` (16px) padding around icon buttons to reach at least 36×36px.

### Collapsing Strategy

**Mobile (< 768px):**
- Sidebar navigation collapses into a hamburger menu or stacks above main content
- Content width reduces to 311px usable space
- Two-column grids collapse to single column
- Headings remain readable at smaller sizes (measured 30px on 375px)

**Tablet (768px):**
- Sidebar may appear as a drawer or remain collapsed
- Content width expands to 704px
- Two-column layout becomes possible for card grids
- Heading size increases to 36px

**Desktop (≥1024px):**
- Sidebar remains permanently visible (272px fixed or sticky on left)
- Main content area expands to fill remaining space
- Multi-column grids and layouts fully available
- Heading size is full 36px; body text is comfortable at 16px

## 9. Agent Prompt Guide

### Quick Color Reference

- **Primary CTA / Links**: `{colors.link}` (`#DB3E1F`) — warm terracotta, reserved for navigation and focal actions
- **Headings / Primary Text**: `{colors.ink}` (`#1D1817`) — near-black with warmth
- **Body Copy**: `{colors.body}` (`#2C2726`) — marginally lighter than ink for hierarchy
- **Secondary / Muted Text**: `{colors.muted}` (`#45403F`) — mid-grey for captions and labels
- **Tertiary Text**: `{colors.faint}` (`#565150`) — darker grey for minimal emphasis
- **Borders / Dividers**: `{colors.hairline}` (`#E4E4E7`) — very light grey for 1px rules
- **Backgrounds**: `{colors.primary}` (`#FFFFFF`) — white; dominant surface colour
- **Surface Tints**: `{colors.neutral-1}` (`#F4EFEE`) — pale beige for subtle variation (decorative only)

### Iteration Guide

1. **All corners are sharp**: apply `border-radius: 0px` (or omit the property) to every button, card, input, and interactive element. This is non-negotiable.

2. **Display typography has negative tracking**: use `letter-spacing: -1.08px` on 36px headings, `-0.72px` on 24px, and `-0.48px` on 16px headings. Never round these to 0.

3. **Depth comes from borders and colour, not shadows**: use `1px solid {colors.hairline}` for card borders and soft oklab shadow colors on button outlines. Avoid `box-shadow: 0 4px 12px rgba(...)` patterns.

4. **Link color is the system's only warm accent**: use `{colors.link}` (#DB3E1F) on hyperlinks, active nav items, and primary buttons. Everything else stays neutral grey or white.

5. **Text hierarchy is built on weight, not size**: body is 400, secondary strong is 500, headings are 600. Do not introduce weights like 300 or 700.

6. **Use the spacing scale consistently**: apply `{spacing.section}` (40px) or `{spacing.band}` (48px) for major section breaks, `{spacing.md}` (16px) for component padding, and `{spacing.xs}` (8px) for tight element gaps.

7. **Sidebar navigation is permanent on desktop** (≥1024px): keep it 272px wide, left-aligned, with link text in `{typography.body-md}` and color-based active state (no underlines).

8. **Mobile collapsing strategy**: below 768px, sidebar hides or becomes a toggle menu, content width reduces to 311px usable, single-column layout, heading size steps down to 30px.

9. **Font families are limited**: Inter for all UI/text; Geist Mono for code only. Maintain this split strictly.

10. **No semantic status colors exist**: the site has no error/success/warning palette. Use `{colors.link}` for critical messages and `{colors.muted}` for neutral metadata.

## 10. Known Gaps

- **No explicit form/input component data** was extracted. The design system shows buttons and navigation but does not define input fields, checkboxes, or radio buttons. Apply `{typography.body-md}` for input text and `{colors.hairline}` borders; assume sharp corners and no shadow.
- **No interactive state data** beyond `:hover` and `:focus` was provided. `:active`, `:disabled`, and other states are not documented; assume text colour shifts and no visual lift on hover.
- **No semantic status colour ramp** (error red, success green, warning yellow, etc.) was found. The site does not expose these roles in its markup. Use `{colors.link}` or `{colors.muted}` for all contextual messaging.
- **No opacity scale** was extracted. Component backgrounds use specific oklab semi-transparent values (e.g., `oklab(0.999994 0.0000455678 0.0000200868 / 0.5)`), but there is no reusable opacity system (e.g., 0.1, 0.5, 0.8). These are component-specific.
- **Three extracted colours have no assigned role** (`{colors.neutral-2}`, `{colors.neutral-3}`, and `{colors.neutral-1}` is decorative only). They are listed here for completeness but are not part of the active design system.
- **No dark mode or theme switching** was observed. This extraction covers the light theme only. Any dark-mode variant would require a separate measurement.
- **No gradients or decorative meshes** were found in the system.
- **Limited component coverage**: only buttons, cards, navigation, and links were fully extracted. Modals, tabs, tooltips, and other patterns may exist but were not measured on the captured page.
- **Authentication/protected surfaces** were not visited during extraction. Admin panels, user dashboards, or logged-in areas may have different styling.
- **One page analysed**: this DESIGN.md is based on a single page. Other sections of the site may introduce new components, colours, or layout patterns not covered here.
