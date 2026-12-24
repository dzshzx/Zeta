---
name: "Zeta Android · HyperOS 4.0"
description: "Xiaomi HyperOS 4.0 and Miuix lightweight translucent ceramic-surface design system for Zeta Android (120Hz zero-blur SolidSurface protocol across Light and True OLED Dark modes)."
---

## Overview

**Zeta Android · HyperOS 4.0** is the single design-system source of truth for Zeta's Android Jetpack Compose / Miuix (`0.9.5-rc06`) client across both **Light** and **True OLED Dark** modes. Built for **120Hz scrolling** on Android, the system strictly bans real-time backdrop blur sampling (`miuix-glass`, `miuix-blur`, `backdrop-filter: blur()`, `rememberLayerBackdrop`, `layerBackdrop`, `drawBackdrop`). Instead, it delivers HyperOS 4.0 ceramic depth through four zero-blur primitives:

1. **Calibrated High-Opacity Translucency (`94%–98%`)**: Floating capsules, composer islands, and detached sheets let scrolling code and prose hint subtly through without hurting legibility; secondary stacked popups stay `100%` opaque to prevent double-ghosting.
2. **Directional Ceramic Rim (`SolidSurface.specularRimBrush()`)**: A `0.75dp` vertical gradient border (`RimWidth` — subtle bottom-heavier cool grey in Light mode, top-lit highlight in Dark mode) paired with a `2%–4%` vertical ceramic surface sheen (`floatSheenBrush`) gives floating surfaces tactile edge separation without blur.
3. **Miuix Edge Fade Scrims**: `TopBarBand` and composer bottom fades melt scrolling content smoothly under floating controls; horizontal scroll containers (code blocks, diffs, tables, math) never use edge fade masks.
4. **Unified 6-Domain Architecture**: Strict `4dp` spacing grid (`2/4/8/12/16/20/24dp`), `0.5dp` hairline dividers (`ui/components/miuix/Dividers.kt`), integer `.sp` typography (`ZetaType`), `40×4dp` drag handles in `24dp` slots (`ZetaHandleSize`), `36dp` composer send/action circles, `16dp` chat stream alignment, and True OLED `#000000` canvas across both Main Chat and Left Session Drawer.

## Colors

Native Xiaomi HyperOS / Miuix primary blue (`#3482FF` Light / `#277AF7` Dark via `MiuixTheme.colorScheme.primary`) pairs with ceramic neutral light (`#F7F7F7`) and a unified **True OLED Black (`#000000`)** dark surface ladder. Semantic colors live exclusively in `ui/components/ZetaColors.kt` and `ui/components/StatusTone.kt` (zero raw hex literals in feature UI).

### Calibrated Translucency, Specular Rim & Sheen Recipes (`SolidSurface`)

- **Floating Capsules, Composer Island & Level-1 Float Panels** (`solidCapsuleFill` / `solidFloatPanelFill`):
  - Light: `rgba(255, 255, 255, 0.96)` (`#F5FFFFFF`)
  - Dark: `rgba(36, 36, 38, 0.94)` (`#F0242426`)
- **Recessed Search Capsule** (`solidSearchCapsuleFill`):
  - Light: `rgba(236, 238, 239, 0.96)` (`#F5ECEEEF`)
  - Dark: `rgba(54, 54, 56, 0.94)` (`#F0363638`)
- **Detached Bottom Sheets, Dialogs & `ResultCard`** (`solidPanelFill` / `solidPanelCardFill`):
  - Light Outer Sheet: `rgba(242, 243, 245, 0.98)` (`#FAF2F3F5`) with inner section cards `rgba(255, 255, 255, 0.95)` (`#F2FFFFFF`)
  - Dark Outer Sheet: `rgba(28, 28, 30, 0.96)` (`#F51C1C1E`) with inner section cards `#2C2C2E` (`100%` opaque elevated card)
- **Secondary Stacked Popups & Nested Menus** (`solidSecondaryPopupFill`):
  - Light: `#FFFFFF` (`100%`) · Dark: `#2C2C2E` (`100%`)
- **Directional Rim (`0.75dp` `specularRimTop` → `specularRimBottom`)**:
  - Light: `linear-gradient(180deg, rgba(0,0,0,0.08) 0%, rgba(0,0,0,0.15) 100%)` (crisp hairline visible all around `#F7F7F7`, never invisible white)
  - Dark: `linear-gradient(180deg, rgba(255,255,255,0.22) 0%, rgba(255,255,255,0.06) 100%)` (top-lit catchlight against True OLED `#000000`)
- **Subtle Ceramic Surface Sheen (`surfaceSheenTop` → `surfaceSheenBottom`)**:
  - Light: `linear-gradient(180deg, rgba(255,255,255,0.98) 0%, rgba(247,248,250,0.95) 100%)`
  - Dark: `linear-gradient(180deg, rgba(44,44,46,0.95) 0%, rgba(36,36,38,0.94) 100%)`
- **Miuix Edge Scrims (`TopBarBand` & Composer Bottom Fade)**:
  - Light: `linear-gradient(180deg, rgba(247,247,247,1) 0%, rgba(247,247,247,0.78) 62%, rgba(247,247,247,0) 100%)`
  - Dark: `linear-gradient(180deg, rgba(0,0,0,1) 0%, rgba(0,0,0,0.78) 62%, rgba(0,0,0,0) 100%)`
- **Media Overlays (`mediaScrim` / `onMediaScrim`)**: `#000000` scrim with `ZetaAlpha.Backing` (`0.48f`) and `#FFFFFF` (`78%` secondary) foreground.

```yaml
colors:
  light:
    primary: "#3482FF"
    on-primary: "#FFFFFF"
    primary-container: "#E6F0FF"
    on-primary-container: "#0B4BB3"
    secondary: "#456082"
    on-secondary: "#FFFFFF"
    secondary-container: "#EEF2FA"
    on-secondary-container: "#181C22"
    tertiary: "#8C5CF5"
    on-tertiary: "#FFFFFF"
    tertiary-container: "#F1EBFF"
    on-tertiary-container: "#4A279E"
    background: "#F7F7F7"
    on-background: "#181C22"
    surface: "#F7F7F7"
    on-surface: "#181C22"
    surface-container-lowest: "#FFFFFF"
    surface-container-low: "#F2F3F5"
    surface-container: "#FFFFFF"
    surface-container-high: "#ECEEEF"
    surface-container-highest: "#E3E6EA"
    on-surface-variant: "#5A6070"
    outline: "#7A8090"
    outline-variant: "#D5D9E2"
    error: "#E53935"
    on-error: "#FFFFFF"
    error-container: "#FFDAD5"
    on-error-container: "#930009"
    success: "#34A853"
    on-success: "#FFFFFF"
    success-container: "#DDF5E3"
    on-success-container: "#145A28"
    warning: "#E67E22"
    on-warning: "#FFFFFF"
    warning-container: "#FFF0DF"
    on-warning-container: "#7A3D00"
  dark:
    primary: "#277AF7"
    on-primary: "#FFFFFF"
    primary-container: "#15325C"
    on-primary-container: "#CFE2FF"
    secondary: "#9EB8DC"
    on-secondary: "#132944"
    secondary-container: "#202634"
    on-secondary-container: "#E4E8F0"
    tertiary: "#A78BFA"
    on-tertiary: "#271454"
    tertiary-container: "#2D214A"
    on-tertiary-container: "#E8DEFF"
    background: "#000000"
    on-background: "#ECEEF2"
    surface: "#000000"
    on-surface: "#ECEEF2"
    surface-container-lowest: "#0A0A0B"
    surface-container-low: "#1C1C1E"
    surface-container: "#242426"
    surface-container-high: "#2C2C2E"
    surface-container-highest: "#363638"
    on-surface-variant: "#A8AEBA"
    outline: "#7E8494"
    outline-variant: "#383B44"
    error: "#FF6B6B"
    on-error: "#4A0707"
    error-container: "#5C1919"
    on-error-container: "#FFDAD5"
    success: "#5BC27A"
    on-success: "#073618"
    success-container: "#153D22"
    on-success-container: "#B9F0C8"
    warning: "#F5A65B"
    on-warning: "#452100"
    warning-container: "#4D290A"
    on-warning-container: "#FFE1C4"
```

## Typography

On-device Android uses **MiSans** (mapped to **Noto Sans SC** in Stitch Canvas web previews) paired with **JetBrains Mono** (`font-variant-numeric: tabular-nums`) for code blocks, `FileChangeCard` gutters, diff counters, and telemetry. Every `fontSize` and `lineHeight` is strictly an integer `.sp` (zero `.25/.5.sp` fractional sizes; enforced by `scripts/source-rules.sh`), and font weights come exclusively from `ZetaFontWeight` (`ui/components/ZetaFonts.kt`).

```yaml
typography:
  display-md:
    fontFamily: "Noto Sans SC"
    fontSize: 28px
    fontWeight: 600
    lineHeight: 34px
    letterSpacing: -0.3px
  headline-lg:
    fontFamily: "Noto Sans SC"
    fontSize: 22px
    fontWeight: 600
    lineHeight: 28px
    letterSpacing: -0.2px
  title-lg:
    fontFamily: "Noto Sans SC"
    fontSize: 18px
    fontWeight: 600
    lineHeight: 24px
    letterSpacing: -0.1px
  title-md:
    fontFamily: "Noto Sans SC"
    fontSize: 17px
    fontWeight: 500
    lineHeight: 22px
    letterSpacing: 0px
  body-lg:
    fontFamily: "Noto Sans SC"
    fontSize: 15px
    fontWeight: 400
    lineHeight: 22px
    letterSpacing: 0px
  body-md:
    fontFamily: "Noto Sans SC"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 20px
    letterSpacing: 0px
  label-lg:
    fontFamily: "Noto Sans SC"
    fontSize: 13px
    fontWeight: 500
    lineHeight: 18px
    letterSpacing: 0.1px
  label-sm:
    fontFamily: "Noto Sans SC"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 16px
    letterSpacing: 0.2px
  mono-md:
    fontFamily: "JetBrains Mono"
    fontSize: 13px
    fontWeight: 400
    lineHeight: 19px
    letterSpacing: 0px
    fontFeature: "'tnum' 1"
  mono-sm:
    fontFamily: "JetBrains Mono"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 17px
    letterSpacing: 0px
    fontFeature: "'tnum' 1"
```

## Layout & Spacing

A strict 7-tier `4dp` baseline (`ZetaSpacing`: `2 / 4 / 8 / 12 / 16 / 20 / 24dp`, `1dp = 1px` CSS reference) governs all 6 Android domains:

- **Breakpoints**: Compact `<600dp` (single-pane with `min(84%w, 340dp)` slide-over drawer), Medium `600dp–839dp`, Expanded `>=840dp` (persistent `300dp` left drawer + `0.5dp` vertical divider, `WideContentMaxWidth = 800dp`).
- **Unified `16dp` Main Stream Axis**: `ChatItemInsets.text = 16dp` aligns borderless AI responses, user bubbles, work cards, and top/bottom gutters along one vertical rail; detached sheets and Settings Home cards use `12dp` outer/inner margin (`ChatPanelContentPadding = 12dp`).
- **Control Height Ladder (`ZetaControlSize`)**:
  - `32dp` (`Sm`): Compact filter/status/channel pills, `PendingPromptBar` pills, `DiffJumpBar` chips.
  - `36dp` (`Md`): Composer tool circles, **Send/Stop button (`ComposerActionCircle = 36dp`)**, `SwarmAvatar`.
  - `44dp` (`Touch`): Top-bar capsules, recessed search bar, `SessionRow` min height, `DiffPreviewPage` jump bar min height.
  - `50dp` (`SheetButton`): Detached sheet `ButtonBar` (`PromptSheet`, `ElicitationSheet`, `ResultCard`).
- **Stroke Ladder (`ZetaStroke`)**: `0.5dp` (`Hairline` / unified `Dividers.kt`), `0.75dp` (`Rim`, aliased by `SolidSurface.RimWidth`), `1dp` (`Focus`), `1.5dp` (`Emphasis`), `2dp` (`AccentBar` for `FileChangeCard` diff bars).
- **Drag Handle (`ZetaHandleSize`)**: `40dp × 4dp` pill centered inside a `24dp` slot across all bottom sheets and `ResultCard`.

```yaml
spacing:
  stroke-hairline: 0.5px
  stroke-rim: 0.75px
  unit-xxs: 2px
  unit-xs: 4px
  unit-sm: 8px
  gutter-sheet: 12px
  gutter-stream: 16px
  gutter-wide: 20px
  handle-slot: 24px
  control-sm: 32px
  control-md: 36px
  control-touch: 44px
  control-sheet: 50px
  topbar-height: 52px
  drawer-persistent: 300px
  content-max-width: 800px
```

## Elevation & Depth

Depth is expressed through **high-opacity ceramic translucency + `0.75dp` directional rims (cool grey in Light, top-lit highlight in Dark) + softened Light-only ambient hardware shadows** (`ZetaElevation`: `0 / 4 / 8 / 12 / 16dp`):

- **Light Mode Shadows & Popup Dimming**: `floatingShadow` uses crisp `12%` ambient / `20%` spot black (`surfaceShadow` `16%` / `22%`) so floating capsules, composer islands, popup menus, and `ResultCard` lift clearly off `#F7F7F7`; `AnchoredMenu` and `AnchoredCardPopup` render via `MiuixPopupUtils.PopupLayout` with a uniform full-screen `windowDimming` scrim, `ZetaCorner.Menu` (`22dp`) G2 squircle geometry, card-scoped `floatingShadow`, anchor-centered `0.86× → 1.0×` spring reveal (never shrinking corners into sharp boxes mid-flight), and opaque `#FFFFFF` / `#2C2C2E` fills.
- **Dark Mode Shadows**: Hardware black drop shadows are disabled (`return this` in `isDark`) because black shadows on `#000000` OLED are invisible or muddy; separation comes strictly from surface-container luminance steps (`#000000` → `#1C1C1E` → `#242426` → `#2C2C2E`) plus the `0.75dp` top-lit specular rim (`rgba(255,255,255,0.22)` → `0.06`).
- **Domain-Specific Guardrails**:
  - **`FileChangeCard`**: Header retains **only** the single icon-only Copy Path button (`CopyIconButton`); full-diff copy stays in `MultiFileDiffPage` overflow menu. Diff lines keep fixed line-number gutter, `2dp` accent bars, and horizontal scroll without right-edge fade mask.
  - **Left Session Drawer**: Dark drawer background uses `paneBaseColor() = surface` (`#000000` True OLED) so cards/selected rows (`#242426`) stand out cleanly.
  - **`ResultCard`**: Adopts `SolidSurface` panel fill + `InPanelSurface` + `ZetaHandleSize` (`40×4dp` in `24dp` slot).
  - **Control & Icon Fidelity**: Every real Zeta button count, slot position, and `MiuixSymbolIcons` / `ZetaIcons` glyph is authoritative in code—never remove or relocate Zeta controls to match simplified Stitch HTML mockups.

## Shapes

Miuix continuous-corner hierarchy (`ZetaCorner`) enforces concentric nesting (`R_inner = R_outer - padding`) with `LocalSquircleEnabled = true` enabled at `ZetaTheme` root so cards, menus, dialogs, and detached sheets render native G2 continuous squircle curves:

- `micro` (`4dp`): Diff accent bars, drag handle (`40×4dp`), asymmetric user-bubble tail.
- `compact` (`6dp`): Inline badges, compact code chips.
- `control` (`8dp`): Small inputs, inline code blocks, compact pills.
- `nested` (`12dp`): `FileChangeCard`, nested code/diff blocks (`nestedBlock`, `pageBlock`), `SideMini` PiP frame.
- `card` (`16dp`): Settings `PreferenceGroup`, `SessionRow`, `DocumentCard`, `SwarmPostCard`.
- `surface` (`20dp`): User message bubbles, `Home` collapsed status capsule, inner sheet cards (`32dp - 12dp = 20dp`).
- `menu` (`22dp`): Anchored dropdown menus and card popups (`AnchoredMenu`, `AnchoredCardPopup`), concentric with `44dp` floating pills (`22dp` radius).
- `panel` (`24dp`): Slide-over Session Drawer right corners, expanded virtual-display stage.
- `sheet` (`32dp`): Floating `Composer` island, detached `PageBottomSheet`, `OverlayDialog`, `ResultCard`.
- `full` (`9999px`): Circular `36dp` composer/send buttons, `44dp` top-bar/search capsules, `32dp` `ActionPill`s.

```yaml
rounded:
  micro: 4px
  compact: 6px
  control: 8px
  nested: 12px
  DEFAULT: 16px
  card: 16px
  surface: 20px
  menu: 22px
  panel: 24px
  sheet: 32px
  full: 9999px
```

## Motion & Micro-interaction

All standard UI motion routes through `ui/components/ZetaMotion.kt` using Miuix `folmeSpring` physical springs (raw `tween` / `spring` / `folmeSpring` / `FloatSpringSpec` / `CubicBezierEasing` calls — including generic forms — and zero-arg `fadeIn()` / `fadeOut()` / `expand*()` / `shrink*()` / `animateColorAsState` without `animationSpec` are banned in feature UI by `scripts/source-rules.sh`, with explicit exemption only for `HorizontalScrollbar`).

- **Spatial springs** (position, size, page/drawer/sheet/inline slot expand-collapse): `SpatialStandard` (`damping = 0.95`, `response = 0.35s`, exit `0.25s`) and `SpatialSnappy` (`damping = 0.90`, `response = 0.26s`).
- **Effects springs** (opacity, color, scrim — strictly critically damped `damping = 1.0`, zero overshoot): `EffectsStandard` (`response = 0.22s`), `EffectsFast` (`response = 0.14s`), plus `effectsTweenFast` (`140ms`, `FastOutSlowInEasing`) for sequenced crossfades.
- **Window springs** (`OverlayHost` floating capsule `WindowManager` motion): `WindowLandSpring` (`dampingRatio = 0.84`, `stiffness = 460`) and `WindowImeSpring` (`dampingRatio = 0.92`, `stiffness = 1200`).

```yaml
motion:
  effects-fast:
    damping: 1.0
    response: 0.14s
    duration: 140ms
    timingFunction: fast-out-slow-in
  effects-standard:
    damping: 1.0
    response: 0.22s
  spatial-snappy:
    damping: 0.90
    response: 0.26s
  spatial-standard:
    damping: 0.95
    response: 0.35s
  spatial-standard-exit:
    damping: 0.95
    response: 0.25s
```

## Stitch ↔ Miuix / Zeta Component & Token Dictionary

| Stitch / Web Expression | Zeta Android Compose / Miuix Truth Source | Notes |
|---|---|---|
| `bg-[#F7F7F7]` / `dark:bg-[#000000]` | `MiuixTheme.colorScheme.surface` / `baseSurfaceColor()` / `paneBaseColor()` | Drawer and main chat share `#000000` in Dark |
| `bg-white/96` / `dark:bg-[#242426]/94` + `0.75px` rim | `Modifier.solidFloatSurface()` / `Modifier.solidCapsule()` | Zero blur; uses `floatSheenBrush()` + `specularRimBrush()` |
| Detached `32px` sheet + inner cards | `PageBottomSheet` / `ConfirmSheet` / `solidPanelSurface()` + `InPanelSurface` | `ZetaCorner.Sheet` (`32dp`) + `ChatPanelContentPadding` (`12dp`) |
| `0.5px` horizontal / vertical divider | `com.dzshzx.zeta.ui.components.miuix.HorizontalDivider` / `VerticalDivider` | Direct Miuix `*Divider` import is banned by `source-rules.sh` |
| Drag handle `40×4px` in `24px` slot | `ZetaHandleSize` (`Width`, `Height`, `SlotHeight`) | Shared by `Sheets.kt`, `ResultCard.kt` |
| Spacing tokens (`2..24px`) | `ZetaSpacing.{Xxs,Xs,Sm,Md,Lg,Xl,Xxl}` | Monitored cross-line by `tools/uidlint/` ratchet |
| Icon sizes (`12..24px`) | `ZetaIconSize.{Xs,Sm,Md,Lg,Xl,Xxl}` | Monitored cross-line inside `Icon(...)` by `tools/uidlint/` |
| Control heights (`28..50px`) | `ZetaControlSize.{Compact,Sm,Md,Lg,Touch,Tall,SheetButton}` | Composer send & tool buttons use `ZetaControlSize.Md` (`36dp`) |
| Font weights & integer sizes | `ZetaFontWeight.*` (`ZetaFonts.kt`) + `ZetaType.*` (`ZetaType.kt`) | Raw `FontWeight.*` and fractional `.sp` banned by `source-rules.sh` |
| Elevation (`4/8/12/16dp`) | `ZetaElevation.{Capsule,Panel,Menu,Overlay}` | Light-only hardware shadow; Dark uses luminance + specular rim |
| Motion specs | `ZetaMotion.*` (`ZetaMotion.kt`) | Raw `tween`/`spring`/`folmeSpring`/`FloatSpringSpec` and bare `fadeIn()`/`fadeOut()` banned outside `HorizontalScrollbar` |
| Icons (`Material Symbols` in HTML) | `MiuixSymbolIcons.*` + `ZetaIcons.*` | Never import Material Icons into Android; keep Zeta's real glyph mapping |

## Stitch Canvas Workflow & Visual Sign-Off Protocol

1. **Single Source of Truth (Git → Stitch One-Way Sync)**:
   - This file (`docs/design/android-design.md`) is the canonical design specification in Git. Never create a root `DESIGN.md` symlink (breaks Windows Git `core.symlinks=false`).
   - Always pass `--project <id>` explicitly when calling `stitch` CLI (keep maintainer project IDs in untracked `AGENTS.local.md`; `.stitch/`, `.stitch.json`, `.stitch-wiki/` are gitignored).
   - Validate before syncing: `npx --yes @google/design.md lint docs/design/android-design.md`.
   - Sync to Canvas `DESIGN.md` with ETag concurrency (`stitch get file DESIGN.md` → `stitch save file DESIGN.md --file docs/design/android-design.md --etag "<etag>" --project <id> --json`).
2. **Single Canvas Project + Multi-Conversation Organization**:
   - Keep all Android domains inside one `Zeta Android` Stitch Canvas project (folders `screens/<domain>/` + explicit `--at 0,<Y>` Light / `--at 490,<Y>` Dark grid coordinates) so cross-screen design consistency stays intact; use separate Canvas `conversation` threads per module or redesign topic.
3. **Hard Boundary Between Stitch Canvas and Compose Verification**:
   - **Use Stitch Canvas for**: visual direction, palette/surface stratification, typography rhythm, density, card hierarchy, and multi-variant layout exploration.
   - **Never copy blindly from Stitch HTML**: button deletions, icon swaps, or collapsed Zeta domain controls (`Composer` model/tool buttons, `FileChangeCard` copy-path icon).
   - **Verify visual fidelity on real Android, never Robolectric**: per `docs/testing.md`, final visual sign-off for translucency, specular rims, shadows, font scaling, and dark OLED contrast runs on `tools/emu` / `tools/vd` or physical device screenshots; automated checks enforce token discipline via `scripts/source-rules.sh` and `tools/uidlint/`.
