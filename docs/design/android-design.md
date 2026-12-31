---
name: "Zeta Android · HyperOS 4.0"
description: "Xiaomi HyperOS 4.0 and Miuix lightweight translucent ceramic-surface design system for Zeta Android (120Hz zero-blur SolidSurface protocol across Light and True OLED Dark modes)."
---

## Overview

**Zeta Android · HyperOS 4.0** is the canonical design-system specification for Zeta's Jetpack Compose / Miuix (`0.9.5-rc07`) Android client across **Light** and **True OLED Dark** modes. Machine-extracted token blocks inside `designsync` markers are synchronized from live Kotlin source and pinned Miuix `0.9.5-rc07` bytecode via `tools/designsync`. Mechanical Compose/token lint rules live in `scripts/source-rules.sh` and `tools/uidlint/` + `scripts/uidlint-budget.txt` rather than being duplicated here.

Built for **120Hz scrolling**, the system strictly bans real-time CSS backdrop blur and upstream blur-sampling APIs (`miuix-glass`, `miuix-blur`, `ClearGlass`, `rememberLayerBackdrop`, `layerBackdrop`, `drawBackdrop`). Ceramic depth comes from four zero-blur primitives:

1. **Calibrated High-Opacity Translucency (`94%–98%`)**: Floating capsules, composer islands, and detached sheets stay translucent enough for subtle depth while preserving legibility; secondary stacked popups stay `100%` opaque to prevent double-ghosting.
2. **Directional Ceramic Rim (`SolidSurface.specularRimBrush()`)**: A `0.75dp` vertical gradient border (`ZetaStroke.Rim`, subtle cool grey in Light mode and top-lit catchlight in Dark mode) paired with a subtle vertical ceramic surface sheen (`floatSheenBrush`) gives floating surfaces crisp edge separation without blur.
3. **Smoothstep Edge Fade Scrim (`TopBarBand`)**: `PageTopBar` and `PaneChrome` render a subtle translucent header band (`0.98 → 0.92` across the bar height) followed by a **16-step quintic smoothstep** fade (`TopBarBandSteps = 16`, `TopBarBandOverhang = 24dp`, `TopBarBandFadeInset = 8dp`) that melts scrolled content smoothly under floating header controls; horizontal scroll containers never use edge fade masks.
4. **Compile-Time Value-Class Tokens**: `ZetaElevation`, `ZetaStroke`, and `ZetaCorner` are `@JvmInline value class` types with private constructors, rejecting arbitrary raw `Dp` values at compile time across `Surfaces.kt` and `Dividers.kt`.

## Colors

Upstream Miuix `0.9.5-rc07` base tokens (`primary` `#3482FF` Light / `#277AF7` Dark, `surface` `#F7F7F7` Light / `#000000` True OLED Dark) are pinned in `tools/designsync/android.go` and verified against `gradle/libs.versions.toml` on every check. Zeta-owned semantic colors (`success`, `warning`, `accentPurple`, `userBubble`, `diffAdded`, `diffRemoved`, 7 `syntax-*`, 6 `solid-*`, specular rims, ceramic sheen, and media scrims) are extracted live from `ZetaColors.kt` and `StatusTone.kt` and calibrated for WCAG AA contrast (verified by `ZetaColorsContrastTest` — graphic tones `>= 3.0:1`, text and syntax tones on `fill8` / tinted / Diff line & word-highlight surfaces `>= 4.5:1`).

- **Dark True OLED Surface Ladder**: `#000000` (`surface`) < `solidPanelFill` (`#1C1C1EF5`) < `solidCapsuleFill` / `solidFloatPanelFill` (`#242426F0`) < `solidPanelCardFill` (`#2C2C2E`) < `solidSearchCapsuleFill` (`#363638F0`).
- **Secondary Stacked Popups** (`solidSecondaryPopupFill`): `#FFFFFF` Light / `#2C2C2E` Dark (`100%` opaque).
- **Directional Rim (`0.75dp` `specularRimTop` → `specularRimBottom`)**: Light `rgba(0,0,0,0.08)` → `rgba(0,0,0,0.15)` · Dark `rgba(255,255,255,0.22)` → `rgba(255,255,255,0.06)`.
- **Media Overlays**: `mediaScrim` (`#000000` with `ZetaAlpha.Backing = 0.48`) and `onMediaScrim` (`#FFFFFF`).

<!-- designsync:begin android-colors -->
```yaml
colors:
  light:
    primary: "#3482FF"
    on-primary: "#FFFFFF"
    primary-container: "#5D9BFF"
    on-primary-container: "#FFFFFF"
    secondary: "#E6E6E6"
    on-secondary: "#FFFFFF"
    secondary-container: "#F0F0F0"
    on-secondary-container: "#A9A9A9"
    tertiary-container: "#EAF2FF"
    on-tertiary-container: "#3482FF"
    background: "#FFFFFF"
    on-background: "#000000"
    surface: "#F7F7F7"
    on-surface: "#000000"
    surface-container: "#FFFFFF"
    surface-container-high: "#F0F0F0"
    surface-container-highest: "#E8E8E8"
    outline: "#D9D9D9"
    divider-line: "#E0E0E0"
    error: "#E94634"
    on-error: "#FFFFFF"
    error-container: "#FDF6F4"
    on-error-container: "#410002"
    window-dimming: "#0000004D"
    success: "#1E8E3E"
    success-text: "#137333"
    warning: "#C86500"
    warning-text: "#8C4D00"
    accent-purple: "#6B38D4"
    user-bubble: "#EEF2FA"
    diff-added: "#137333"
    diff-removed: "#C5221F"
    syntax-keyword: "#821E9E"
    syntax-string: "#1E6322"
    syntax-comment: "#4F5662"
    syntax-number: "#8C4200"
    syntax-type: "#094FA8"
    syntax-function: "#005E52"
    syntax-annotation: "#6E4900"
    solid-capsule-fill: "#FFFFFFF5"
    solid-search-capsule-fill: "#ECEEEFF5"
    solid-float-panel-fill: "#FFFFFFF5"
    solid-secondary-popup-fill: "#FFFFFF"
    solid-panel-fill: "#F2F3F5FA"
    solid-panel-card-fill: "#FFFFFFF2"
    specular-rim-top: "#00000014"
    specular-rim-bottom: "#00000026"
    surface-sheen-top: "#FFFFFFFA"
    surface-sheen-bottom: "#F7F8FAF2"
    media-scrim: "#000000"
    on-media-scrim: "#FFFFFF"
  dark:
    primary: "#277AF7"
    on-primary: "#FFFFFF"
    primary-container: "#338FE4"
    on-primary-container: "#FFFFFF"
    secondary: "#505050"
    on-secondary: "#FFFFFF"
    secondary-container: "#434343"
    on-secondary-container: "#7C7C7C"
    tertiary-container: "#2B3B54"
    on-tertiary-container: "#4788FF"
    background: "#242424"
    on-background: "#FFFFFFE6"
    surface: "#000000"
    on-surface: "#F2F2F2"
    surface-container: "#242424"
    surface-container-high: "#292929"
    surface-container-highest: "#2D2D2D"
    outline: "#404040"
    divider-line: "#393939"
    error: "#F12522"
    on-error: "#FFFFFF"
    error-container: "#2E0603"
    on-error-container: "#FFDAD6"
    window-dimming: "#00000099"
    success: "#5BC27A"
    success-text: "#5BC27A"
    warning: "#FF8A00"
    warning-text: "#FF8A00"
    accent-purple: "#B49CFC"
    user-bubble: "#202634"
    diff-added: "#5BC27A"
    diff-removed: "#F27B72"
    syntax-keyword: "#D4A8F0"
    syntax-string: "#A3CE84"
    syntax-comment: "#ABB5C4"
    syntax-number: "#EEB078"
    syntax-type: "#7CC0F5"
    syntax-function: "#6EC7D2"
    syntax-annotation: "#E5C07B"
    solid-capsule-fill: "#242426F0"
    solid-search-capsule-fill: "#363638F0"
    solid-float-panel-fill: "#242426F0"
    solid-secondary-popup-fill: "#2C2C2E"
    solid-panel-fill: "#1C1C1EF5"
    solid-panel-card-fill: "#2C2C2E"
    specular-rim-top: "#FFFFFF38"
    specular-rim-bottom: "#FFFFFF0F"
    surface-sheen-top: "#2C2C2EF2"
    surface-sheen-bottom: "#242426F0"
    media-scrim: "#000000"
    on-media-scrim: "#FFFFFF"
```
<!-- designsync:end android-colors -->

## Typography

On-device Android renders **MiSans** (mapped to **Noto Sans SC** for web/Stitch Canvas previews) paired with bundled **JetBrains Mono NL** (`tabular-nums` for metrics, captions, diff gutters, and code blocks). All **9-role `ZetaType`** definitions use strictly integer `.sp` values (`ZetaType.kt`), and semantic font weights come exclusively from the 12-role `ZetaFontWeight` table (`ZetaFonts.kt`).

<!-- designsync:begin android-typography -->
```yaml
typography:
  title:
    fontFamily: "Noto Sans SC"
    fontSize: 18px
    fontWeight: 400
    lineHeight: 26px
  body-large:
    fontFamily: "Noto Sans SC"
    fontSize: 16px
    fontWeight: 400
    lineHeight: 24px
  body:
    fontFamily: "Noto Sans SC"
    fontSize: 15px
    fontWeight: 400
    lineHeight: 22px
  body-medium:
    fontFamily: "Noto Sans SC"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 20px
  label:
    fontFamily: "Noto Sans SC"
    fontSize: 13px
    fontWeight: 400
    lineHeight: 18px
  caption:
    fontFamily: "Noto Sans SC"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 16px
    fontFeature: "'tnum' 1"
  micro:
    fontFamily: "Noto Sans SC"
    fontSize: 11px
    fontWeight: 400
    lineHeight: 14px
    fontFeature: "'tnum' 1"
  code-compact:
    fontFamily: "JetBrains Mono"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 17px
  metric:
    fontFamily: "Noto Sans SC"
    fontSize: 13px
    fontWeight: 600
    fontFeature: "'tnum' 1"
```

| Role | Source Weight | Value |
|---|---|---|
| `ZetaFontWeight.Body` | Regular | `400` |
| `ZetaFontWeight.Action` | Medium | `500` |
| `ZetaFontWeight.Label` | Medium | `500` |
| `ZetaFontWeight.ItemTitle` | Medium | `500` |
| `ZetaFontWeight.Selected` | SemiBold | `600` |
| `ZetaFontWeight.PageTitle` | SemiBold | `600` |
| `ZetaFontWeight.DialogTitle` | SemiBold | `600` |
| `ZetaFontWeight.SectionTitle` | SemiBold | `600` |
| `ZetaFontWeight.Metric` | SemiBold | `600` |
| `ZetaFontWeight.MarkdownHeading` | SemiBold | `600` |
| `ZetaFontWeight.MarkdownLink` | Medium | `500` |
| `ZetaFontWeight.Strong` | Bold | `700` |
<!-- designsync:end android-typography -->

## Layout & Spacing

A **10-tier `4dp` baseline (`ZetaSpacing`)** with `2dp` half-steps (`2 / 4 / 6 / 8 / 10 / 12 / 14 / 16 / 20 / 24dp`, `1dp = 1px` CSS reference) pairs with a **5-tier `ZetaStroke`**, **6-tier `ZetaIconSize`**, **7-tier `ZetaControlSize`**, **3-dim `ZetaHandleSize` (`40×4dp` in `24dp` slot)**, **1-dim `ZetaDotSize` (`6dp`)**, and **5-tier `ZetaElevation`** (`0 / 4 / 8 / 12 / 16dp`).

- **Breakpoints**: Compact `<600dp` (single-pane with slide-over drawer), Medium `600dp–839dp`, Expanded `>=840dp` (persistent left drawer + `0.5dp` vertical divider).
- **Main Stream Axis**: `16dp` (`ZetaSpacing.Lg`) aligns borderless AI responses, user bubbles, work cards, and vertical gutters; detached sheets use `12dp` (`ZetaSpacing.Md`) outer/inner padding (`ChatPanelContentPadding`).
- **Control Height Highlights (`7-tier ZetaControlSize`)**: `Compact 28dp`, `Sm 32dp` (filter/status pills), `Md 36dp` (composer send/action circles), `Lg 40dp`, `Touch 44dp` (top-bar capsules, recessed search bar, `SessionRow` min height), `Tall 48dp`, `SheetButton 50dp` (detached sheet `ButtonBar`).
- **Crew Avatar**: `SwarmAvatar` rows in `CrewDock` use `30dp` diameter.
- **Stroke Hierarchy (`ZetaStroke`)**: `Hairline 0.5dp` (`Dividers.kt` default), `Rim 0.75dp` (`SolidSurface.RimWidth`), `Focus 1dp`, `Emphasis 1.5dp`, `AccentBar 2dp`.

<!-- designsync:begin android-spacing -->
```yaml
spacing:
  unit-xxs: 2px
  unit-xs: 4px
  unit-xs-plus: 6px
  unit-sm: 8px
  unit-sm-plus: 10px
  unit-md: 12px
  unit-md-plus: 14px
  unit-lg: 16px
  unit-xl: 20px
  unit-xxl: 24px
  stroke-hairline: 0.5px
  stroke-rim: 0.75px
  stroke-focus: 1px
  stroke-emphasis: 1.5px
  stroke-accent-bar: 2px
  icon-xs: 12px
  icon-sm: 14px
  icon-md: 16px
  icon-lg: 18px
  icon-xl: 20px
  icon-xxl: 24px
  control-compact: 28px
  control-sm: 32px
  control-md: 36px
  control-lg: 40px
  control-touch: 44px
  control-tall: 48px
  control-sheet-button: 50px
  handle-width: 40px
  handle-height: 4px
  handle-slot-height: 24px
  dot-md: 6px
  elevation-none: 0px
  elevation-capsule: 4px
  elevation-panel: 8px
  elevation-menu: 12px
  elevation-overlay: 16px
```

| Alpha Token | Value |
|---|---|
| `ZetaAlpha.SubtleLight` | `0.04` |
| `ZetaAlpha.SubtleDark` | `0.06` |
| `ZetaAlpha.Disabled` | `0.40` |
| `ZetaAlpha.Backing` | `0.48` |
<!-- designsync:end android-spacing -->

## Elevation & Depth

Depth uses high-opacity ceramic translucency, `0.75dp` directional rims, and Light-only ambient hardware shadows (`ZetaElevation`):

- **Light Mode**: `floatingShadow` applies soft ambient (`12%` black) + spot (`20%` black) shadows; `surfaceShadow` applies `16%` / `22%`. Anchored menus and card popups dim with `windowDimming` (`#0000004D`), use `ZetaCorner.Menu` (`22dp`) G2 squircle geometry, and fill opaquely (`#FFFFFF`).
- **Dark Mode**: Hardware black drop shadows are disabled (`return this` when `isDark`) so surfaces never turn muddy against True OLED `#000000`. Layer separation comes strictly from the surface luminance ladder plus the `0.75dp` top-lit specular rim and `windowDimming` (`#00000099`).
- **Domain Guardrails**: `FileChangeCard` keeps only the icon-only copy-path action in its header (full-diff copy stays in `MultiFileDiffPage`). The left session drawer uses `paneBaseColor() = surface` (`#000000` in Dark). `ResultCard` reuses `SolidSurface` + `InPanelSurface` + `ZetaHandleSize`.

## Shapes

Miuix native G2 continuous squircles (`LocalSquircleEnabled = true` at `ZetaTheme` root) govern the **9-tier `ZetaCorner`** compile-time value-class ladder plus `full` (`9999px`) capsules, enforcing concentric nesting (`R_inner = R_outer - padding`, e.g. `Sheet 32dp - 12dp = Surface 20dp`):

- `micro` (`4dp`): Diff accent bars, drag handle (`40×4dp`), asymmetric bubble tail.
- `compact` (`6dp`): Inline badges, compact code chips.
- `control` (`8dp`): Small inputs, compact pills, inline code blocks.
- `nested` (`12dp`): `FileChangeCard`, `nestedBlock` / `pageBlock`, `SideMini` PiP frame.
- `card` (`16dp`): `ZetaCard`, `PreferenceGroup`, `SessionRow`, `SwarmPostCard`.
- `surface` (`20dp`): User message bubbles, collapsed `Home` capsule, inner sheet cards.
- `menu` (`22dp`): Anchored dropdown menus and card popups, concentric with `44dp` floating pills.
- `panel` (`24dp`): Slide-over session drawer outer corners, expanded virtual-display stage.
- `sheet` (`32dp`): Floating `Composer` island, detached `PageBottomSheet`, `OverlayDialog`, `ResultCard`.
- `full` (`9999px`): Circular `36dp` composer/send buttons, `44dp` capsules, `32dp` `ActionPill`s.

<!-- designsync:begin android-rounded -->
```yaml
rounded:
  micro: 4px
  compact: 6px
  control: 8px
  nested: 12px
  card: 16px
  surface: 20px
  menu: 22px
  panel: 24px
  sheet: 32px
  full: 9999px
```
<!-- designsync:end android-rounded -->

## Motion & Micro-interaction

All UI motion routes through `ui/components/ZetaMotion.kt`:

- **Spatial springs** (movement, sizing, drawers, sheets): `spatial-standard` and `spatial-snappy` are interruptible `folmeSpring` curves.
- **Effects springs** (opacity, color, scrim): `effects-standard` and `effects-fast` are strictly critically damped (`damping = 1.0`, zero overshoot), paired with `effectsTweenFast` (`140ms`) for sequenced crossfades.
- **Press & Window springs**: `press-enter` / `press-exit` tune squircle press feedback; `window-land` / `window-ime` drive `OverlayHost` `WindowManager` capsule physics via `FloatSpringSpec`.

The YAML block below expresses CSS-equivalent `duration`, `delay`, and `timingFunction` values for compatibility with the Google DESIGN.md schema; the table underneath records the exact `folmeSpring` / `FloatSpringSpec` parameters extracted from `ZetaMotion.kt`.

<!-- designsync:begin android-motion -->
```yaml
motion:
  effects-fast:
    duration: 140ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.4, 0, 0.2, 1)"
  effects-standard:
    duration: 220ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.4, 0, 0.2, 1)"
  spatial-snappy:
    duration: 260ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.2, 0, 0, 1)"
  spatial-standard:
    duration: 350ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.2, 0, 0, 1)"
  spatial-standard-exit:
    duration: 250ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.3, 0, 1, 1)"
  press-enter:
    duration: 150ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.2, 0, 0, 1)"
  press-exit:
    duration: 300ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.2, 0, 0, 1)"
  window-land:
    duration: 320ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.2, 0, 0, 1)"
  window-ime:
    duration: 200ms
    delay: 0ms
    timingFunction: "cubic-bezier(0.2, 0, 0, 1)"
```

| Token | Engine | Damping | Response | Derived Stiffness | Tween |
|---|---|---|---|---|---|
| `effects-fast` | `folmeSpring` | `1.0` | `0.14s` | `2014` | 140ms |
| `effects-standard` | `folmeSpring` | `1.0` | `0.22s` | `816` | — |
| `spatial-snappy` | `folmeSpring` | `0.90` | `0.26s` | `584` | — |
| `spatial-standard` | `folmeSpring` | `0.95` | `0.35s` | `322` | — |
| `spatial-standard-exit` | `folmeSpring` | `0.95` | `0.25s` | `632` | — |
| `press-enter` | `folmeSpring` | `0.99` | `0.15s` | `1755` | — |
| `press-exit` | `folmeSpring` | `0.99` | `0.30s` | `439` | — |
| `window-land` | `FloatSpringSpec` | `0.84` | `—` | `460` | — |
| `window-ime` | `FloatSpringSpec` | `0.92` | `—` | `1200` | — |
<!-- designsync:end android-motion -->

## Stitch ↔ Miuix / Zeta Component Mapping

| Stitch / Web Expression | Zeta Android Compose / Miuix Truth Source | Notes |
|---|---|---|
| `bg-[#F7F7F7]` / `dark:bg-[#000000]` | `MiuixTheme.colorScheme.surface` / `baseSurfaceColor()` / `paneBaseColor()` | Drawer and main chat share `#000000` in Dark |
| `bg-white/96` / `dark:bg-[#242426]/94` + `0.75px` rim | `Modifier.solidFloatSurface()` / `Modifier.solidCapsule()` | Zero blur; uses `floatSheenBrush()` + `specularRimBrush()` |
| Detached `32px` sheet + inner cards | `PageBottomSheet` / `ConfirmSheet` / `solidPanelSurface()` + `InPanelSurface` | `ZetaCorner.Sheet` (`32dp`) + `ChatPanelContentPadding` (`12dp`) |
| `0.5px` horizontal / vertical divider | `ui/components/miuix/Dividers.kt` (`HorizontalDivider` / `VerticalDivider`) | Defaults to `ZetaStroke.Hairline` (`0.5dp`) |
| Drag handle `40×4px` in `24px` slot | `ZetaHandleSize` (`Width`, `Height`, `SlotHeight`) | Shared by `Sheets.kt` and `ResultCard.kt` |
| Spacing & stroke tokens | `ZetaSpacing` (10 tiers) + `ZetaStroke` (5 tiers, value class) | Checked across lines by `tools/uidlint/` ratchet |
| Icon & control sizes | `ZetaIconSize` (6 tiers) + `ZetaControlSize` (7 tiers) | Composer action circles use `ZetaControlSize.Md` (`36dp`) |
| Typography & weights | `ZetaType` (9 roles) + `ZetaFontWeight` (12 roles) | Integer `.sp` sizes only |
| Elevation (`0/4/8/12/16dp`) | `ZetaElevation` (5 tiers, value class) | Light-only hardware shadow |
| Motion specs | `ZetaMotion` (`ZetaMotion.kt`) | Physical springs + `140ms` effects tween |
| Icons (`Material Symbols` in HTML) | `MiuixSymbolIcons.*` + `ZetaIcons.*` | Keep Zeta's real glyph mapping and control count |

## Multi-Project Stitch Canvas Protocol

1. **Git as Single Source of Truth**:
   - This file (`docs/design/android-design.md`) is the canonical Android specification in Git. Never create a root `DESIGN.md` symlink.
   - Update machine-managed blocks with `go run ./tools/designsync/cmd/designsync generate` and verify locally with `go run ./tools/designsync/cmd/designsync check` (wired into `scripts/check.sh` as pure Go, zero network/Node dependencies).
2. **Multi-Project Canvas Topology**:
   - Maintain **1 main baseline Stitch Canvas project** for Android plus **unlimited topic/exploration Canvas projects** for redesign experiments, feature prototypes, or variant comparisons.
   - Never hardcode real Stitch project IDs in tracked files. Keep maintainer project ID lists in untracked `AGENTS.local.md` (`stitch_android_projects: <id1>,<id2>`), `git config zeta.stitchAndroidProjects`, or `ZETA_STITCH_ANDROID_PROJECTS`. Sync baselines are cached locally in gitignored `.stitch/designsync-state.json`.
3. **Sync Command & Reverse-Drift Protection**:
   - Always push specs through `go run ./tools/designsync/cmd/designsync sync --platform android [--projects <id1,id2>] [--dry-run]`.
   - `sync` runs **Gate 1** (code-vs-spec parity) → **Gate 2** (zero-blur, integer-`.sp`, cross-platform bleed, prose tier counts) → **Gate 3** (`npx --yes @google/design.md lint docs/design/android-design.md`) → **Gate 4** (per-project ETag + SHA256 reverse-drift guard). External remote edits trigger `REVERSE-DRIFT` and block silently overwriting Git until reviewed (or explicitly overridden with `--overwrite-remote`).
4. **Visual Sign-Off Boundary**:
   - Stitch Canvas guides layout direction, density, hierarchy, and palette exploration; never copy deleted controls or swapped icons blindly from generated HTML.
   - Final sign-off for translucency, specular rims, shadows, font scaling, and OLED contrast runs on real Android (`tools/emu`, `tools/vd`, or physical device screenshots), never Robolectric.
