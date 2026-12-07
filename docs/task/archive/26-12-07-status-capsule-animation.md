# 悬浮胶囊展开收起动画核实

目标：在真机上核实手机控制悬浮胶囊展开与收起动画是否改为全应用统一的固定时长，保证胶囊外框与控制区动画同步、不出现顿挫。

## 进度

- [x] 真机核实手机控制悬浮胶囊展开收起动画与全应用 `FoldEnter`/`FoldExit` 对齐（见「悬浮胶囊展开收起动画核实」）

## 悬浮胶囊展开收起动画核实

- **现状**：`ui/overlay/StatusCapsule.kt` 中控制区的 `AnimatedVisibility` 用 `expandVertically`/`shrinkVertically` 加弹簧，胶囊的宽高与让位也各用一套弹簧同步，与全应用展开收起时长（`ui/components/Fold.kt` 的 `FoldEnter`/`FoldExit`）不一致；只换控制区为固定时长会与胶囊外框弹簧脱节。截图看不出动画，悬浮窗又只在真机上绘制正确。
- **做法**：在真机上实测换成 `FoldEnter`/`FoldExit` 后胶囊外框与控制区是否同步到位、有无顿挫；对得上就替换，对不上就把胶囊外框弹簧一并改为固定时长，或者确认保留弹簧的理由并补写代码注释。
- **验收**：真机视觉确认展开收起流畅一致（或保留弹簧并写明技术理由），无编译与单测回归。
- **结论（2026-12-07 小米 17 后台虚拟屏 5 逐帧实测与关键帧截图确认）**：
  - **原弹簧版（A）**：展开时 `width` 过冲至 296.9dp 并滞后至 489ms、`panelH` 到 525ms 才满（1438px）；收起时 `onCollapsedSettled` 于 321ms 缩窗，而 `width` 欠冲至 119.1dp 并回弹至 492ms（滞后 171ms）。
  - **仅控制区换 `FoldEnter`/`FoldExit`（B）**：展开约 85ms 时高度先行拉开而宽度仅约 175dp，底部「设置 · 后台画布」等横排文本挤裁；收起时外框仍滞后缩窗至 496ms；46ms 中途折返时弹簧惯性使 `exp` 续涨至 0.293、`panelH` 涨至 629px 后再回落。
  - **外框同换 `foldSpec` 但保留 `AnimatedVisibility`（C）**：`exp`/`width`/`corner` 消除了过冲与欠冲并在 168–182ms / 125–150ms 到位，但 `panelH` 仍在展开（284ms）和收起（280ms）尾段拖尾。核对 `animation-android:1.13.0` 确认 `expandVertically`/`shrinkVertically` 按二维 `IntSize` 动画，逐帧变化的宽度每帧都会重置计时。
  - **定案实现**：在 `Fold.kt` 新增 `foldSpec(expanding)`（展开 180ms / 收起 150ms）与 `foldFadeSpec(entering)`（淡入 150ms / 淡出 110ms），`StatusCapsule.kt` 中 `expansion`、`width`、`corner` 统一改用 `foldSpec`，控制区改用单轴 `capsuleFoldReveal` 按 `motion.expansion` 纵向裁切配合 `foldFadeSpec` 淡入淡出（让路 `clearance` 与外层进出场保持不变）。真机复测展开 ~194ms 四维同帧到位、收起 149ms 四维同帧归零且 `onCollapsedSettled` 4ms 后准时缩窗、31ms 中途折返打断平滑无过冲，覆盖层单测 23/23 通过。
