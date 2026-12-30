---
name: "Zeta Windows · ChatGPT Neutral"
description: "Neutral black/white/grey desktop design system for Zeta Windows built on mygo with MiSans VF, G2 continuous squircles, and opaque popup/dialog surfaces."
---

## Overview

**Zeta Windows · ChatGPT Neutral** is the canonical design-system specification for Zeta's Go / mygo desktop client (`windows/internal/ui/widget`). All machine-managed token blocks inside `designsync` markers are extracted directly via `go/ast` from `colors.go`, `theme.go`, `shape.go`, and `status.go` and verified against drift by `tools/designsync` inside `scripts/check.sh`. Desktop architecture, keyboard shortcuts, and preview contracts live in [docs/desktop.md](../desktop.md); AST/unit checks live in `windows/internal/ui/widget/design_lint_test.go` and `colors_test.go`.

The palette intentionally mirrors ChatGPT Desktop's restrained monochrome aesthetic:

1. **Neutral Surface Polarity**: Pure white chat canvas (`#FFFFFF`) paired with a subtle sidebar step (`#FAFAFA`) in Light mode; charcoal chat canvas (`#202020`) paired with a deeper sidebar (`#171717`) in Dark mode.
2. **Monochrome Primary Actions**: Primary buttons, enabled switches, and checkmarks use `#0D0D0D` (Light) / `#EDEDED` (Dark). Blue (`#0169CC` Light / `#339CFF` Dark via `PrimaryText`) is reserved strictly for links and active/running semantic states.
3. **Opaque Surface Discipline**: Menus, dialogs, popovers, cards, and composer chrome use crisp opaque fills and fine `1 DIP` edges. Legacy `Surface.Blur` is removed; translucent backdrop blur is confined exclusively to `widget.Frost` inside the fullscreen image viewer overlay (`windows/internal/ui/chatview/viewer.go`), and falls back cleanly to opaque dark tint when translucency is disabled.
4. **Compile-Time Primitive Boundaries**: Unexported `Colors.nestedBlock` ensures embedded card sub-blocks flow only through `NestedBlockSurface` (`BorderlessSurface`, no outer border allowed) and `TableHeaderAttrs`, while transparent list rows reuse `RowFeedback` for consistent hover/press feedback.

## Colors

Light and Dark palettes live in `windows/internal/ui/widget/colors.go`. Semantic status colors (`StatusRunning`, `StatusSuccess`, `StatusWarning`, `StatusError`, `StatusDisabled`) map exclusively through `widget/status.go`, using `Warning` (`#A85400` Light) for high-contrast text labels and `WarningGraphic` (`#D97706` Light) for dots, icons, and progress rings. Dark-mode diff and syntax calibration tokens (`DarkDiff*`) keep code gutters and word-level highlights legible on tinted diff backgrounds.

<!-- designsync:begin windows-colors -->
```yaml
colors:
  light:
    window: "#FFFFFF"
    page: "#FCFCFC"
    sidebar: "#FAFAFA"
    card: "#FFFFFF"
    nested-block: "#F5F5F5"
    selected: "#EDEDED"
    sidebar-hover: "#00000006"
    dialog: "#FFFFFF"
    popup-edge: "#00000014"
    tint: "#0000000A"
    chip: "#0000000D"
    hover: "#0000000D"
    press: "#0000001A"
    button: "#FFFFFF"
    dialog-block: "#F3F3F3"
    field: "#FFFFFF"
    edge: "#0000001A"
    dock-tray: "#F5F5F5"
    code-body: "#F9F9F9"
    code-edge: "#0000000F"
    bubble: "#F4F4F4"
    divider: "#0000001A"
    text: "#202428"
    secondary: "#4D5255"
    tertiary: "#696969"
    quaternary: "#CDCDCD"
    disabled-text: "#6B6B6B"
    disabled-fill: "#EDEDED"
    ended-text: "#9A9A9A"
    ended-icon: "#0000006E"
    primary: "#0D0D0D"
    primary-text: "#0169CC"
    on-primary: "#FFFFFF"
    danger-fill: "#CC2925"
    on-danger: "#FFFFFF"
    halftone: "#0D0D0D14"
    track: "#D4D4D4"
    thumb-off: "#FFFFFF"
    scrim-mid: "#0000008C"
    scrim-bottom: "#000000D9"
    scrim-subtext: "#FFFFFFEB"
    error: "#CC2925"
    warning: "#A85400"
    warning-graphic: "#D97706"
    success: "#007A30"
    red: "#CC2925"
    orange: "#E25507"
    yellow: "#FFC300"
    green: "#007A30"
    blue: "#0169CC"
    purple: "#924FF7"
    find-match: "#FFC3004D"
    find-current: "#FFC300BF"
    line-highlight: "#0169CC1F"
    mask: "#00000080"
    shadow: "#00000014"
    panel-shadow: "#00000012"
    control-shadow: "#0000001F"
    tooltip-shadow: "#00000033"
    popup-glass: "#FFFFFF"
  dark:
    window: "#202020"
    page: "#111111"
    sidebar: "#171717"
    card: "#1A1A1A"
    nested-block: "#222222"
    selected: "#303030"
    sidebar-hover: "#FFFFFF0C"
    dialog: "#1E1E1E"
    popup-edge: "#FFFFFF1F"
    tint: "#FFFFFF0D"
    chip: "#FFFFFF14"
    hover: "#FFFFFF16"
    press: "#FFFFFF1F"
    button: "#2A2A2A"
    dialog-block: "#262626"
    field: "#2D2D2D"
    edge: "#FFFFFF22"
    dock-tray: "#151515"
    code-body: "#1A1A1A"
    code-edge: "#FFFFFF14"
    bubble: "#333333"
    divider: "#FFFFFF1E"
    text: "#EDEDED"
    secondary: "#CDCDCD"
    tertiary: "#AFAFAF"
    quaternary: "#5D5D5D"
    disabled-text: "#919191"
    disabled-fill: "#282828"
    ended-text: "#737373"
    ended-icon: "#FFFFFF5A"
    primary: "#EDEDED"
    primary-text: "#339CFF"
    on-primary: "#0D0D0D"
    danger-fill: "#D9302C"
    on-danger: "#FFFFFF"
    halftone: "#FFFFFF1A"
    track: "#424242"
    thumb-off: "#D4D4D4"
    scrim-mid: "#0000008C"
    scrim-bottom: "#000000D9"
    scrim-subtext: "#FFFFFFEB"
    error: "#FF7B78"
    warning: "#E5A100"
    warning-graphic: "#E5A100"
    success: "#40C977"
    red: "#FF7B78"
    orange: "#FF9E6C"
    yellow: "#FFD240"
    green: "#40C977"
    blue: "#339CFF"
    purple: "#B588FF"
    find-match: "#FFD24033"
    find-current: "#FFD24073"
    line-highlight: "#339CFF2E"
    mask: "#00000080"
    shadow: "#00000061"
    panel-shadow: "#00000038"
    control-shadow: "#00000040"
    tooltip-shadow: "#0000006B"
    popup-glass: "#1E1E1E"
    dark-diff-added: "#46C25E"
    dark-diff-deleted: "#F57671"
    dark-diff-modified: "#69B1FF"
    dark-diff-line-number: "#A3A3A3"
    dark-diff-keyword: "#FF9E94"
    dark-diff-type: "#FFB870"
    dark-diff-function: "#E0C0FF"
    dark-diff-property: "#96CEFF"
    dark-diff-string: "#BCE0FF"
    dark-diff-comment: "#A8B2BC"
```
<!-- designsync:end windows-colors -->

## Typography

Desktop text uses the bundled variable font **MiSans VF** (`Sans`) across continuous `400 / 500 / 600 / 700` weights for both CJK and Latin glyphs. Code blocks, diffs, and paths prefer **Cascadia Mono** / **Consolas** (`Mono`) with automatic CJK fallback to MiSans VF.

The YAML block mirrors all 8 `Size*` DIP tiers (`widget/theme.go`); the reference table records the 12 semantic `Weight*` roles aligned with Android's weight taxonomy.

<!-- designsync:begin windows-typography -->
```yaml
typography:
  headline-m:
    fontFamily: "MiSans VF"
    fontSize: 20px
    fontWeight: 400
    lineHeight: 1.5
  headline-s:
    fontFamily: "MiSans VF"
    fontSize: 18px
    fontWeight: 400
    lineHeight: 1.5
  headline-xs:
    fontFamily: "MiSans VF"
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.5
  body-xl:
    fontFamily: "MiSans VF"
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.5
  body-l:
    fontFamily: "MiSans VF"
    fontSize: 15px
    fontWeight: 400
    lineHeight: 1.5
  body-m:
    fontFamily: "MiSans VF"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.5
  body-s:
    fontFamily: "MiSans VF"
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.5
  body-xs:
    fontFamily: "MiSans VF"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 1.5
```

- **Sans**: `MiSans VF, system-ui`
- **Mono**: `Cascadia Mono, Consolas, monospace, MiSans VF`

| Role | Value |
|---|---|
| `widget.WeightBody` | `400` (Regular) |
| `widget.WeightAction` | `500` (Medium) |
| `widget.WeightLabel` | `500` (Medium) |
| `widget.WeightItemTitle` | `500` (Medium) |
| `widget.WeightSelected` | `600` (SemiBold) |
| `widget.WeightPageTitle` | `600` (SemiBold) |
| `widget.WeightDialogTitle` | `600` (SemiBold) |
| `widget.WeightSectionTitle` | `600` (SemiBold) |
| `widget.WeightMetric` | `600` (SemiBold) |
| `widget.WeightMarkdownHeading` | `600` (SemiBold) |
| `widget.WeightMarkdownLink` | `500` (Medium) |
| `widget.WeightStrong` | `700` (Bold) |

<!-- designsync:end windows-typography -->

## Layout & Spacing

Desktop sizing is tuned for mouse and trackpad precision:

- **Top Menu Bar**: `35 DIP` integrated with window caption buttons.
- **Left Sidebar**: `260 DIP` default width (pinned + conversation groups).
- **Main Chat Column**: Centered with `736 DIP` maximum width for prose and composer.
- **Right Summary & Workspace**: Summary defaults to `300 DIP` (overlay below `1096 DIP` chat width, side-shift from `1096 DIP`, centered above `1536 DIP`); workspace splits at `38%` leaving at least `352 DIP` for chat.
- **Icon Button Sizes (`widget/barbutton.go`)**: `FlatSM` `24/14`, `FlatPanel` `26/16`, `FlatToolbar` `28/16`, `FlatMD` `32/16 DIP`.
- **Status Dots (`widget/status.go`)**: Extracted directly below as `StatusDotSM` (`6 DIP`) and `StatusDotMD` (`8 DIP`).

<!-- designsync:begin windows-sizing -->
```yaml
spacing:
  status-dot-sm: 6px
  status-dot-md: 8px
```
<!-- designsync:end windows-sizing -->

## Elevation & Depth

Depth relies on crisp hairline edges (`Divider`, `Edge`, `PopupEdge`), luminance steps between `Window`, `Sidebar`, `Card`, `Dialog`, and `nestedBlock`, and calibrated soft shadows (`Shadow`, `DialogShadow`, `ControlShadow`, `TooltipShadow`, `FloatingShadow`):

- **Opaque Popups & Dialogs**: `PopupGlass` (`#FFFFFF` Light / `#1E1E1E` Dark) and `Dialog` (`#FFFFFF` / `#1E1E1E`) render strictly opaque with `PopupEdge` fine borders and `Shadow` / `DialogShadow`.
- **`widget.Frost` Boundary (Viewer Only)**: Only `windows/internal/ui/chatview/viewer.go` constructs `widget.Frost{Blur: 16, Tint: widget.For(true).Window.Alpha(alpha)}` (`0.5` Dark / `0.72` Light) for the fullscreen image viewer scrim. Regular surfaces, cards, menus, and dialogs never invoke backdrop blur.
- **Compile-Time Nested Blocks**: `NestedBlockSurface(k, shape)` returns `BorderlessSurface` backed by unexported `k.nestedBlock` (`#F5F5F5` Light / `#222222` Dark), preventing nested double-borders at compile time; sticky table headers use `TableHeaderAttrs(k)`.

## Shapes

All rounded containers render through `widget.Shape` G2 continuous squircles (`continuousExtent = 1.528665`, three cubic Bezier segments per corner) defined in `windows/internal/ui/widget/shape.go`:

- `micro` (`4 DIP`): Small badges, checkboxes, inline code chips, search clear button.
- `compact` (`6 DIP`): Dropdowns, segmented thumbs, tooltip bubbles, compact nested rows.
- `control` (`8 DIP`): Inputs, toolbar buttons, menu items, nav rows, embedded blocks.
- `row` (`10 DIP`): Sidebar conversation rows, step cards.
- `card` (`12 DIP`): Group cards, popup menus, file tabs, image thumbnails.
- `block` (`16 DIP`): Code blocks, command blocks, prompt preview blocks.
- `dialog` (`20 DIP`): Centered modal dialogs.
- `bubble` (`21 DIP`): User message bubbles.
- `composer` (`22 DIP`): Composer island, queue strip, docked confirmation cards.
- `pill` (`999 DIP`): Pill buttons, badges, filter pills.

<!-- designsync:begin windows-rounded -->
```yaml
rounded:
  micro: 4px
  compact: 6px
  control: 8px
  row: 10px
  card: 12px
  block: 16px
  bubble: 21px
  dialog: 20px
  composer: 22px
  pill: 999px
```
<!-- designsync:end windows-rounded -->

## Component & Token Mapping

| Pattern | Zeta Windows Primitive (`windows/internal/ui/widget`) | Notes |
|---|---|---|
| Standard group card | `CardSurface(k)` / `CardSegment(...)` | `ShapeCard` (`12 DIP`), `k.Card`, `k.Divider` edge |
| Borderless inner card block | `NestedBlockSurface(k, shape)` | Uses unexported `k.nestedBlock`; compile-time `BorderlessSurface` |
| Sticky table header | `TableHeaderAttrs(k)` | `k.nestedBlock` fill + `1 DIP` bottom `k.Divider` |
| Transparent interactive row | `RowFeedback` | Consistent hover/press feedback without opaque fill |
| Status dots & labels | `StatusDot`, `StatusDotHollow`, `StatusText` | `StatusDotSM` (`6 DIP`) / `StatusDotMD` (`8 DIP`) |
| Output / diff / log containers | `OutputSurface` / `OutputText` / `editor.DiffView` | Unified surface + dark contrast calibration (`DarkDiff*`) |
| Pill buttons | `widget/pills.go` | `SubtlePill`, `TonalPillButton`, `ActionPillButton`, `StatusPillButton` |
| Fullscreen viewer scrim | `widget.Frost` (`chatview/viewer.go` only) | Falls back to opaque tint when translucency is disabled |

## Multi-Project Stitch Canvas Protocol

1. **Git as Single Source of Truth**:
   - This file (`docs/design/windows-design.md`) is the canonical Windows specification in Git. Never create a root `DESIGN.md` symlink.
   - Regenerate managed blocks via `go run ./tools/designsync/cmd/designsync generate` and check parity via `go run ./tools/designsync/cmd/designsync check` (wired into `scripts/check.sh`, pure Go with zero external/Node dependencies).
2. **Multi-Project Canvas Topology**:
   - Maintain **1 main baseline Stitch Canvas project** for Windows plus **unlimited topic/exploration Canvas projects** for desktop layout experiments.
   - Never commit real Stitch project IDs. Configure IDs in untracked `AGENTS.local.md` (`stitch_windows_projects: <id1>,<id2>`), `git config zeta.stitchWindowsProjects`, or `ZETA_STITCH_WINDOWS_PROJECTS`. Sync baselines reside in gitignored `.stitch/designsync-state.json`.
3. **Sync Command & Reverse-Drift Protection**:
   - Run `go run ./tools/designsync/cmd/designsync sync --platform windows [--projects <id1,id2>] [--dry-run]`.
   - `sync` enforces **Gate 1** (AST-to-spec parity) → **Gate 2** (no Android bleed, no removed `Surface.Blur` documentation) → **Gate 3** (`npx --yes @google/design.md lint docs/design/windows-design.md`) → **Gate 4** (per-project ETag + SHA256 reverse-drift guard). External remote edits stop with `REVERSE-DRIFT` unless reviewed and explicitly confirmed with `--overwrite-remote`.
4. **Visual Sign-Off Boundary**:
   - Stitch Canvas informs visual hierarchy, spacing, and monochrome surface balance; final functional and layout verification runs via `windows/internal/ui/uitest/tester` (with `hub/hubtest`) and native Windows WebView2 smoke tests per [docs/desktop.md](../desktop.md).
