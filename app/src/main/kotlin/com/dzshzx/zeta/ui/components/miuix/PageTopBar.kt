package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.SubcomposeLayout
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TopAppBarDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 统一悬浮顶栏（页面骨架 [MiuixPageScaffold]、`ChatTopBar`、`SubagentScreen`、`ImageViewer`、`AgentDisplayView`
 * 共用）：
 * - [isContentScrolled] 后铺一条顶部 `0.98` 到栏底 `0.92` 轻微半透明、底端按固定高度五次平滑渐隐并向下延展 [TopBarBandOverhang]
 *   的渐变色带；[band] 可覆盖默认色带（如看图页透明底）。
 * - [absorbEmptyTaps] 为 true 时（标准二级页）空白处吸收点按防止误触底下滚入的列表项，为 false 时（聊天页/看图页）空白处透传触摸；大字号标题弹性撑高防裁切。
 */
@Composable
fun PageTopBar(
    title: String,
    isContentScrolled: Boolean,
    modifier: Modifier = Modifier,
    centeredTitle: Boolean = false,
    navigationIcon: @Composable () -> Unit = {},
    actions: @Composable RowScope.() -> Unit = {},
    bottomContent: @Composable () -> Unit = {},
    band: Brush? = null,
    titleContent: (@Composable () -> Unit)? = null,
    subtitle: String = "",
    absorbEmptyTaps: Boolean = false,
) {
    PageTopBar(
        title = title,
        isContentScrolled = { isContentScrolled },
        modifier = modifier,
        centeredTitle = centeredTitle,
        navigationIcon = navigationIcon,
        actions = actions,
        bottomContent = bottomContent,
        band = band,
        titleContent = titleContent,
        subtitle = subtitle,
        absorbEmptyTaps = absorbEmptyTaps,
    )
}

@Composable
fun PageTopBar(
    title: String,
    isContentScrolled: () -> Boolean,
    modifier: Modifier = Modifier,
    centeredTitle: Boolean = false,
    navigationIcon: @Composable () -> Unit = {},
    actions: @Composable RowScope.() -> Unit = {},
    bottomContent: @Composable () -> Unit = {},
    band: Brush? = null,
    titleContent: (@Composable () -> Unit)? = null,
    subtitle: String = "",
    absorbEmptyTaps: Boolean = false,
) {
    val useCentered = centeredTitle || titleContent != null
    val surface = MiuixTheme.colorScheme.surface
    val barInsets = barSafeInsets()
    FloatingBarHost {
        SubcomposeLayout(modifier = modifier) { constraints ->
            val left = barInsets.getLeft(this, layoutDirection)
            val right = barInsets.getRight(this, layoutDirection)
            val isLtr = layoutDirection == LayoutDirection.Ltr
            val topInset = barInsets.getTop(this)
            val startInset = if (isLtr) left else right
            val endInset = if (isLtr) right else left
            val safeHorizontal = maxOf(left, right)
            val horizontalPad = TopBarHorizontalPadding.roundToPx()
            val collapsedHeight = PageTopBarRowHeight.roundToPx()
            val loose = constraints.copy(minWidth = 0, minHeight = 0)
            val nav = subcompose("nav") { Box { navigationIcon() } }.first().measure(loose)
            val acts =
                subcompose("actions") {
                        Row(
                            horizontalArrangement =
                                Arrangement.spacedBy(PageTopBarActionGap, Alignment.End),
                            verticalAlignment = Alignment.CenterVertically,
                            content = actions,
                        )
                    }
                    .first()
                    .measure(loose)
            val width =
                if (constraints.hasBoundedWidth) constraints.maxWidth
                else nav.width + acts.width + horizontalPad * 2 + startInset + endInset
            val gap = TopAppBarDefaults.TitleControlSpacing.roundToPx()
            val titlePad = TopAppBarDefaults.TitlePadding.roundToPx()
            val leading =
                if (nav.width > 0) startInset + horizontalPad + nav.width + gap
                else startInset + titlePad
            val trailing =
                if (acts.width > 0) endInset + horizontalPad + acts.width + gap
                else endInset + titlePad
            val symmetricInset =
                maxOf(
                        if (nav.width > 0) leading else 0,
                        if (acts.width > 0) trailing else 0,
                        safeHorizontal + CenteredTitleMinEdgePadding.roundToPx(),
                    )
                    .coerceAtMost(width / 2)
            val titleMaxW =
                if (useCentered) (width - symmetricInset * 2).coerceAtLeast(0)
                else (width - leading - trailing).coerceAtLeast(0)
            val titlePlaceable =
                subcompose("title") {
                        Box(contentAlignment = Alignment.Center) {
                            PageTopBarTitle(title, subtitle, useCentered, titleContent)
                        }
                    }
                    .first()
                    .measure(Constraints(0, titleMaxW, 0, Constraints.Infinity))
            val barHeight = maxOf(collapsedHeight, titlePlaceable.height + 8.dp.roundToPx())
            val contentTop = barHeight + PageTopBarBottomPadding.roundToPx()
            val bottom =
                subcompose("bottom") { Box { bottomContent() } }
                    .first()
                    .measure(
                        constraints.copy(
                            minWidth = 0,
                            maxWidth = (width - startInset - endInset).coerceAtLeast(0),
                            minHeight = 0,
                        ),
                    )
            val totalHeight = topInset + contentTop + bottom.height
            val bg =
                subcompose("bg") {
                        TopBarBand(
                            surface = surface,
                            visible = isContentScrolled,
                            band = band,
                            modifier =
                                Modifier.testTag(PageTopBarBackgroundTag)
                                    .then(
                                        if (absorbEmptyTaps) {
                                            Modifier.pointerInput(Unit) { detectTapGestures {} }
                                        } else {
                                            Modifier
                                        },
                                    ),
                        )
                    }
                    .first()
                    .measure(Constraints.fixed(width, totalHeight))
            val centerY = topInset + barHeight / 2
            val centeredX = (width - titlePlaceable.width) / 2
            val titleX =
                if (
                    useCentered ||
                        (centeredX >= leading &&
                            centeredX + titlePlaceable.width <= width - trailing)
                ) {
                    centeredX
                } else {
                    leading
                }
            layout(width, totalHeight) {
                bg.placeRelative(0, 0)
                if (nav.width > 0)
                    nav.placeRelative(startInset + horizontalPad, centerY - nav.height / 2)
                if (acts.width > 0) {
                    acts.placeRelative(
                        width - endInset - horizontalPad - acts.width,
                        centerY - acts.height / 2,
                    )
                }
                if (titlePlaceable.width > 0) {
                    titlePlaceable.placeRelative(titleX, centerY - titlePlaceable.height / 2)
                }
                if (bottom.height > 0) bottom.placeRelative(startInset, topInset + contentTop)
            }
        }
    }
}

@Composable
private fun PageTopBarTitle(
    title: String,
    subtitle: String,
    centered: Boolean,
    titleContent: (@Composable () -> Unit)?,
) {
    if (titleContent != null) {
        titleContent()
    } else if (title.isNotEmpty()) {
        Column(
            modifier = Modifier.semantics(mergeDescendants = true) { heading() },
            horizontalAlignment = if (centered) Alignment.CenterHorizontally else Alignment.Start,
        ) {
            Text(
                text = title,
                style =
                    if (subtitle.isEmpty()) MiuixTheme.textStyles.title3
                    else MiuixTheme.textStyles.headline2,
                fontWeight = ZetaFontWeight.PageTitle,
                color = MiuixTheme.colorScheme.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                textAlign = if (centered) TextAlign.Center else TextAlign.Start,
            )
            if (subtitle.isNotEmpty()) {
                Text(
                    text = subtitle,
                    style = MiuixTheme.textStyles.footnote2,
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    textAlign = if (centered) TextAlign.Center else TextAlign.Start,
                )
            }
        }
    }
}

val TopBarHorizontalPadding = 12.dp
private val CenteredTitleMinEdgePadding = 16.dp
private val PageTopBarActionGap = 8.dp
internal const val PageTopBarBackgroundTag = "page_top_bar_background"

private val TopBarBandOverhang = 24.dp
private val TopBarBandFadeInset = 8.dp
internal const val TopBarBandTopAlpha = 0.98f
internal const val TopBarBandBottomAlpha = 0.92f
private const val TopBarBandSteps = 16

@Composable
internal fun TopBarBand(
    surface: Color,
    visible: () -> Boolean,
    band: Brush? = null,
    modifier: Modifier = Modifier,
) {
    val shownNow = visible()
    val bandProgress =
        animateFloatAsState(
            targetValue = if (shownNow) 1f else 0f,
            animationSpec = if (band == null && shownNow) snap() else ZetaMotion.EffectsFast,
            label = "pageTopBarBand",
        )
    Box(
        modifier =
            modifier.drawWithCache {
                val overhangPx = TopBarBandOverhang.toPx()
                val totalHeight = size.height + overhangPx
                val drawSize = Size(size.width, totalHeight)
                val resolvedBrush =
                    band
                        ?: topBarFixedFadeBrush(
                            surface = surface,
                            totalHeight = totalHeight,
                            fadeHeight = overhangPx + TopBarBandFadeInset.toPx(),
                        )
                onDrawBehind {
                    // 绘制期直读滚动态：默认微透底色渐隐在内容已滚动时同帧生效（0 帧延迟），切会话直落底部与快滑顶部不闪烁；
                    // 回到顶部后沿用 EffectsFast 柔和淡出。
                    val alpha = if (band == null && visible()) 1f else bandProgress.value
                    if (alpha <= 0f) return@onDrawBehind
                    drawRect(brush = resolvedBrush, size = drawSize, alpha = alpha)
                }
            },
    )
}

internal fun topBarFixedFadeStops(
    totalHeight: Float,
    fadeHeight: Float,
): List<Pair<Float, Float>> {
    if (totalHeight <= 0f) return listOf(0f to TopBarBandTopAlpha, 1f to 0f)
    val clampedFade = fadeHeight.coerceAtLeast(0f)
    val fadeStart = ((totalHeight - clampedFade) / totalHeight).coerceIn(0f, 1f)
    val stops = ArrayList<Pair<Float, Float>>(TopBarBandSteps + 2)
    val fadeBaseAlpha =
        if (fadeStart > 0f) {
            stops += 0f to TopBarBandTopAlpha
            TopBarBandBottomAlpha
        } else {
            TopBarBandTopAlpha
        }
    val span = 1f - fadeStart
    for (i in 0..TopBarBandSteps) {
        val t = i.toFloat() / TopBarBandSteps
        val smooth = t * t * t * (t * (t * 6f - 15f) + 10f)
        stops += (fadeStart + t * span) to (fadeBaseAlpha * (1f - smooth))
    }
    return stops
}

private fun topBarFixedFadeBrush(surface: Color, totalHeight: Float, fadeHeight: Float): Brush {
    val stops =
        topBarFixedFadeStops(totalHeight = totalHeight, fadeHeight = fadeHeight)
            .map { (pos, alpha) -> pos to surface.copy(alpha = alpha) }
            .toTypedArray()
    return Brush.verticalGradient(colorStops = stops, startY = 0f, endY = totalHeight)
}

@Composable
fun barSafeInsets(): WindowInsets {
    val cutout = WindowInsets.displayCutout
    val bars = WindowInsets.systemBars
    return remember(cutout, bars) { cutout.union(bars) }
}

@Composable fun barSafeWithImeInsets(): WindowInsets = WindowInsets.safeDrawing

val PageTopBarRowHeight = TopAppBarDefaults.CollapsedHeight
val PageTopBarBottomPadding = TopAppBarDefaults.LargeTitleBottomPadding
val PageTopBarTotalHeight = PageTopBarRowHeight + PageTopBarBottomPadding
