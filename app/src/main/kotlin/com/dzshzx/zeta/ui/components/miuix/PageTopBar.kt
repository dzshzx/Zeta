package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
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
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.layout.SubcomposeLayout
import androidx.compose.ui.layout.SubcomposeMeasureScope
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TopAppBarDefaults
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 页面的玻璃顶栏（对标 Miuix `GlassTopAppBar` 默认做法），页面骨架（[MiuixPageScaffold]）、聊天页和看图页都用它：
 * - [isContentScrolled] 后铺一条上方保底不透明、底端按固定高度五次平滑渐隐并向下延展 [TopBarBandOverhang] 的渐变色带，
 *   不叠加整条渐进模糊和二次离屏录制；[band] 可覆盖默认色带（看图页传透明并自绘暗色渐变）。
 * - 按钮槽里的 [IconActionButton] 直接采样整页 [backdrop] 呈现柔光玻璃圆钮。
 * - [centeredTitle] 为 true 或提供 [titleContent] 时，标题区按左右 [navigationIcon] / [actions] 实测宽度对称避让并水平居中。
 * - 顶栏容器本身不拦截触摸，只有按钮槽（[navigationIcon]、[actions]）、[bottomContent] 和 [titleContent]
 *   内的可点击件接触摸，空白处和纯文本标题直接透给下面的页面。
 * - [subtitle] 是居中标题下面的一行小字，有它时标题和聊天页顶栏一样小一号。
 */
@Composable
fun PageTopBar(
    title: String,
    isContentScrolled: Boolean,
    backdrop: Backdrop?,
    modifier: Modifier = Modifier,
    centeredTitle: Boolean = false,
    navigationIcon: @Composable () -> Unit = {},
    actions: @Composable RowScope.() -> Unit = {},
    bottomContent: @Composable () -> Unit = {},
    band: Brush? = null,
    titleContent: (@Composable () -> Unit)? = null,
    subtitle: String = "",
) {
    val useCenteredTitle = centeredTitle || titleContent != null
    PageBlurHost(backdrop) {
        EdgeBarHost(floating = isContentScrolled) {
            PageTopBarLayout(
                modifier = modifier,
                useCenteredTitle = useCenteredTitle,
                background = {
                    TopBarBand(
                        surface = MiuixTheme.colorScheme.surface,
                        visible = isContentScrolled,
                        band = band,
                        modifier = Modifier.testTag(PageTopBarBackgroundTag),
                    )
                },
                navigationIcon = navigationIcon,
                title = {
                    PageTopBarTitle(
                        title = title,
                        subtitle = subtitle,
                        centered = useCenteredTitle,
                        titleContent = titleContent,
                    )
                },
                actions = actions,
                bottomContent = bottomContent,
            )
        }
    }
}

private const val BandFadeDurationMs = 100
private val CenteredTitleMinEdgePadding = 16.dp
internal const val PageTopBarBackgroundTag = "page_top_bar_background"

/** 顶栏、底栏与页面边缘使用的窗口安全区（状态栏、导航栏与挖孔），不订阅软键盘，避免打字或键盘动画触发无关重组。 */
@Composable
fun barSafeInsets(): WindowInsets {
    val cutout = WindowInsets.displayCutout
    val bars = WindowInsets.systemBars
    return remember(cutout, bars) { cutout.union(bars) }
}

/** 需随软键盘抬起的输入底栏安全区（状态栏、导航栏、挖孔与软键盘）。 */
@Composable fun barSafeWithImeInsets(): WindowInsets = WindowInsets.safeDrawing

/** 玻璃顶栏主行高度（按钮与标题的垂直居中基准），侧栏顶栏与查看器页复用同一口径。 */
val PageTopBarRowHeight = TopAppBarDefaults.CollapsedHeight

/** 玻璃顶栏主行下方预留的过渡间距。 */
val PageTopBarBottomPadding = TopAppBarDefaults.LargeTitleBottomPadding

/** 玻璃顶栏不含顶部状态栏/挖孔的总高度（[PageTopBarRowHeight] + [PageTopBarBottomPadding]）。 */
val PageTopBarTotalHeight = PageTopBarRowHeight + PageTopBarBottomPadding

/** 顶栏右侧多个独立玻璃圆钮之间的标准间距。 */
private val PageTopBarActionGap = 8.dp

/** 顶栏渐变色带向下探出栏底的柔和延展高度。 */
private val TopBarBandOverhang = 16.dp

/** 顶栏渐变色带在栏底以上开始渐隐的距离，确保标题与副标题落在高不透明度区段内不与下方正文叠字。 */
private val TopBarBandFadeInset = 24.dp

/** 顶栏渐变色带顶部最高不透明度，对标 Miuix 玻璃顶栏的柔和压底。 */
private const val TopBarBandMaxAlpha = 0.96f

private const val TopBarBandSteps = 16

/**
 * 顶栏固定底端渐隐色带（对标 Miuix `GlassTopAppBar` 内部 `TopAppBarFixedFadeBrush`）： 上方区段保持 [TopBarBandMaxAlpha]
 * 托住状态栏、主标题与副标题，仅底端固定高度按五次平滑阶跃渐隐至透明， 并在栏底向下延展 [TopBarBandOverhang] 消除硬边；不占布局高度，也不分配离屏层。
 */
@Composable
internal fun TopBarBand(
    surface: Color,
    visible: Boolean,
    band: Brush? = null,
    modifier: Modifier = Modifier,
) {
    val bandProgress =
        animateFloatAsState(
            targetValue = if (visible) 1f else 0f,
            animationSpec = tween(durationMillis = BandFadeDurationMs, easing = LinearEasing),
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
                            surface,
                            totalHeight,
                            overhangPx + TopBarBandFadeInset.toPx(),
                        )
                onDrawBehind {
                    val alpha = bandProgress.value
                    if (alpha <= 0f) return@onDrawBehind
                    drawRect(brush = resolvedBrush, size = drawSize, alpha = alpha)
                }
            },
    )
}

private fun topBarFixedFadeBrush(surface: Color, totalHeight: Float, fadeHeight: Float): Brush {
    val startY = (totalHeight - fadeHeight).coerceAtLeast(0f)
    val stops =
        Array(TopBarBandSteps + 1) { i ->
            val t = i.toFloat() / TopBarBandSteps
            val smooth = t * t * t * (t * (t * 6f - 15f) + 10f)
            t to surface.copy(alpha = TopBarBandMaxAlpha * (1f - smooth))
        }
    return Brush.verticalGradient(colorStops = stops, startY = startY, endY = totalHeight)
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
        if (centered) {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Text(
                    text = title,
                    style =
                        if (subtitle.isEmpty()) MiuixTheme.textStyles.title3
                        else MiuixTheme.textStyles.headline2,
                    fontWeight = FontWeight.SemiBold,
                    color = MiuixTheme.colorScheme.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    textAlign = TextAlign.Center,
                )
                if (subtitle.isNotEmpty()) {
                    Text(
                        text = subtitle,
                        style = MiuixTheme.textStyles.footnote2,
                        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        textAlign = TextAlign.Center,
                    )
                }
            }
        } else {
            Text(
                text = title,
                color = MiuixTheme.colorScheme.onSurface,
                fontSize = MiuixTheme.textStyles.title3.fontSize,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun PageTopBarLayout(
    modifier: Modifier,
    useCenteredTitle: Boolean,
    background: @Composable () -> Unit,
    navigationIcon: @Composable () -> Unit,
    title: @Composable () -> Unit,
    actions: @Composable RowScope.() -> Unit,
    bottomContent: @Composable () -> Unit,
) {
    val barInsets = barSafeInsets()
    SubcomposeLayout(modifier = modifier) { constraints ->
        val insets = resolveBarInsets(barInsets)
        measureTopBar(
            constraints = constraints,
            insets = insets,
            useCenteredTitle = useCenteredTitle,
            background = background,
            navigationIcon = navigationIcon,
            title = title,
            actions = actions,
            bottomContent = bottomContent,
        )
    }
}

private data class TopBarInsets(
    val top: Int,
    val start: Int,
    val end: Int,
    val safeHorizontal: Int,
)

private fun MeasureScope.resolveBarInsets(barInsets: WindowInsets): TopBarInsets {
    val left = barInsets.getLeft(this, layoutDirection)
    val right = barInsets.getRight(this, layoutDirection)
    val isLtr = layoutDirection == LayoutDirection.Ltr
    return TopBarInsets(
        top = barInsets.getTop(this),
        start = if (isLtr) left else right,
        end = if (isLtr) right else left,
        safeHorizontal = maxOf(left, right),
    )
}

private fun SubcomposeMeasureScope.measureTopBar(
    constraints: Constraints,
    insets: TopBarInsets,
    useCenteredTitle: Boolean,
    background: @Composable () -> Unit,
    navigationIcon: @Composable () -> Unit,
    title: @Composable () -> Unit,
    actions: @Composable RowScope.() -> Unit,
    bottomContent: @Composable () -> Unit,
): MeasureResult {
    val horizontalPad = GlassTopAppBarDefaults.HorizontalPadding.roundToPx()
    val collapsedHeight = PageTopBarRowHeight.roundToPx()
    val contentTop = collapsedHeight + PageTopBarBottomPadding.roundToPx()
    val loose = constraints.copy(minWidth = 0, minHeight = 0)
    val nav = subcompose(SlotNavigation) { Box { navigationIcon() } }.first().measure(loose)
    val actionsPlaceable =
        subcompose(SlotActions) {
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
        else nav.width + actionsPlaceable.width + horizontalPad * 2 + insets.start + insets.end
    val titleSpec =
        computeTitlePlacement(
            width = width,
            useCenteredTitle = useCenteredTitle,
            insets = insets,
            horizontalPad = horizontalPad,
            controlGap = TopAppBarDefaults.TitleControlSpacing.roundToPx(),
            titlePad = TopAppBarDefaults.TitlePadding.roundToPx(),
            minEdgePad = CenteredTitleMinEdgePadding.roundToPx(),
            navWidth = nav.width,
            actionsWidth = actionsPlaceable.width,
        )
    val titlePlaceable =
        subcompose(SlotTitle) { Box(contentAlignment = Alignment.Center) { title() } }
            .first()
            .measure(
                Constraints(
                    minWidth = 0,
                    maxWidth = titleSpec.maxWidth,
                    minHeight = 0,
                    maxHeight = collapsedHeight,
                ),
            )
    val bottom =
        subcompose(SlotBottom) { Box { bottomContent() } }
            .first()
            .measure(
                constraints.copy(
                    minWidth = 0,
                    maxWidth = (width - insets.start - insets.end).coerceAtLeast(0),
                    minHeight = 0,
                ),
            )
    val totalHeight = insets.top + contentTop + bottom.height
    val backgroundPlaceable =
        subcompose(SlotBackground) { background() }
            .first()
            .measure(Constraints.fixed(width, totalHeight))
    val verticalCenter = insets.top + collapsedHeight / 2
    val bottomTop = insets.top + contentTop
    val titleX = resolveTitleX(width, titlePlaceable.width, titleSpec)
    return layout(width, totalHeight) {
        backgroundPlaceable.placeRelative(0, 0)
        if (nav.width > 0) {
            nav.placeRelative(x = insets.start + horizontalPad, y = verticalCenter - nav.height / 2)
        }
        if (actionsPlaceable.width > 0) {
            actionsPlaceable.placeRelative(
                x = width - insets.end - horizontalPad - actionsPlaceable.width,
                y = verticalCenter - actionsPlaceable.height / 2,
            )
        }
        if (titlePlaceable.width > 0) {
            titlePlaceable.placeRelative(
                x = titleX,
                y = verticalCenter - titlePlaceable.height / 2,
            )
        }
        if (bottom.height > 0) {
            bottom.placeRelative(x = insets.start, y = bottomTop)
        }
    }
}

private const val SlotBackground = "background"
private const val SlotNavigation = "navigation"
private const val SlotTitle = "title"
private const val SlotActions = "actions"
private const val SlotBottom = "bottom"

private data class TitlePlacementSpec(
    val centered: Boolean,
    val leadingInset: Int,
    val trailingInset: Int,
    val maxWidth: Int,
)

private fun computeTitlePlacement(
    width: Int,
    useCenteredTitle: Boolean,
    insets: TopBarInsets,
    horizontalPad: Int,
    controlGap: Int,
    titlePad: Int,
    minEdgePad: Int,
    navWidth: Int,
    actionsWidth: Int,
): TitlePlacementSpec {
    if (useCenteredTitle) {
        val navInset = if (navWidth > 0) insets.start + horizontalPad + navWidth + controlGap else 0
        val actInset =
            if (actionsWidth > 0) insets.end + horizontalPad + actionsWidth + controlGap else 0
        val inset =
            maxOf(navInset, actInset, insets.safeHorizontal + minEdgePad).coerceAtMost(width / 2)
        return TitlePlacementSpec(
            centered = true,
            leadingInset = inset,
            trailingInset = inset,
            maxWidth = (width - inset * 2).coerceAtLeast(0),
        )
    }
    val leading =
        if (navWidth > 0) insets.start + horizontalPad + navWidth + controlGap
        else insets.start + titlePad
    val trailing =
        if (actionsWidth > 0) insets.end + horizontalPad + actionsWidth + controlGap
        else insets.end + titlePad
    return TitlePlacementSpec(
        centered = false,
        leadingInset = leading,
        trailingInset = trailing,
        maxWidth = (width - leading - trailing).coerceAtLeast(0),
    )
}

private fun resolveTitleX(width: Int, titleWidth: Int, spec: TitlePlacementSpec): Int {
    val centeredX = (width - titleWidth) / 2
    if (spec.centered) return centeredX
    val canCenter =
        centeredX >= spec.leadingInset && centeredX + titleWidth <= width - spec.trailingInset
    return if (canCenter) centeredX else spec.leadingInset
}
