package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.LinearGradientShader
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shader
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.layout.Placeable
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.ScrollBehavior
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TopAppBarDefaults
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.blur.ProgressiveBlur
import top.yukonga.miuix.kmp.blur.progressiveTextureBlur
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.material.isRuntimeShaderSupported
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 页面的玻璃顶栏（HyperOS 4 渐进模糊玻璃样式），页面骨架（[MiuixPageScaffold]）、聊天页和看图页都用它：
 * - 页面录了背景（[backdrop]）时是渐进模糊的玻璃，内容从下面滚过去透出来。
 * - 毛玻璃用不了（系统不支持运行时着色器、截图测试）时，[isContentScrolled] 后铺一条不透明的页面底色，只在下缘外那一截淡掉，标题不和下面滚上来的字叠在一起。[band]
 *   换掉这条底：看图页给透明的，后面自己画往图片中间淡掉的压暗。
 * - [centeredTitle] 为 true 或提供 [titleContent] 时，标题区按左右 [navigationIcon] / [actions] 实测宽度对称避让并水平居中。
 * - 顶栏容器本身不拦截触摸，只有按钮槽（[navigationIcon]、[actions]）、[bottomContent] 和 [titleContent]
 *   内的可点击件接触摸，空白处和纯文本标题直接透给下面的页面，也不需要整条顶栏的离屏重录图层。
 * - 按钮槽里的 [IconActionButton] 画成玻璃圆钮。
 */
@Composable
fun PageTopBar(
    title: String,
    isContentScrolled: Boolean,
    backdrop: Backdrop?,
    modifier: Modifier = Modifier,
    expandable: Boolean = false,
    centeredTitle: Boolean = false,
    scrollBehavior: ScrollBehavior? = null,
    navigationIcon: @Composable () -> Unit = {},
    actions: @Composable RowScope.() -> Unit = {},
    bottomContent: @Composable () -> Unit = {},
    band: Brush? = null,
    titleContent: (@Composable () -> Unit)? = null,
) {
    val contentScrolled by
        remember(isContentScrolled, scrollBehavior) {
            derivedStateOf {
                isContentScrolled || (scrollBehavior?.state?.overscrollOffset ?: 0f) < -1f
            }
        }
    val bandProgress =
        animateFloatAsState(
            targetValue = if (contentScrolled) 1f else 0f,
            animationSpec = tween(durationMillis = BandFadeDurationMs, easing = LinearEasing),
            label = "pageTopBarBand",
        )
    val rawBackdrop = backdrop?.takeIf { isRuntimeShaderSupported() }
    val useCenteredTitle = centeredTitle || titleContent != null
    val measurements = remember { TopBarBandMeasurements() }
    PageBlurHost(backdrop) {
        CompositionLocalProvider(LocalInGlassTopBar provides true) {
            PageTopBarLayout(
                modifier = modifier,
                useCenteredTitle = useCenteredTitle,
                progressiveBlur = rawBackdrop != null,
                measurements = measurements,
                background = { bgModifier ->
                    PageTopBarBackground(
                        rawBackdrop = rawBackdrop,
                        bandProgress = bandProgress,
                        band = band,
                        measurements = measurements,
                        modifier = bgModifier,
                    )
                },
                navigationIcon = navigationIcon,
                title = {
                    PageTopBarTitle(
                        title = title,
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

private class TopBarBandMeasurements {
    var progressiveStartFraction by mutableFloatStateOf(0f)
}

@Composable
private fun PageTopBarBackground(
    rawBackdrop: Backdrop?,
    bandProgress: State<Float>,
    band: Brush?,
    measurements: TopBarBandMeasurements,
    modifier: Modifier = Modifier,
) {
    val surface = MiuixTheme.colorScheme.surface
    val tagged = modifier.testTag(PageTopBarBackgroundTag)
    if (rawBackdrop != null) {
        ProgressiveTopBarBand(
            rawBackdrop = rawBackdrop,
            surface = surface,
            bandProgress = bandProgress,
            measurements = measurements,
            modifier = tagged,
        )
    } else {
        SolidTopBarBand(
            surface = surface,
            bandProgress = bandProgress,
            band = band,
            modifier = tagged,
        )
    }
}

@Composable
private fun ProgressiveTopBarBand(
    rawBackdrop: Backdrop,
    surface: Color,
    bandProgress: State<Float>,
    measurements: TopBarBandMeasurements,
    modifier: Modifier = Modifier,
) {
    val startFraction = measurements.progressiveStartFraction
    val progressiveGradient =
        remember(startFraction) {
            ProgressiveBlur.Top.copy(startFraction = startFraction, curve = 0.6f)
        }
    val scrimBrush =
        remember(surface) {
            Brush.verticalGradient(
                0f to surface.copy(alpha = 0.56f),
                0.25f to surface.copy(alpha = 0.48f),
                0.5f to surface.copy(alpha = 0.34f),
                0.75f to surface.copy(alpha = 0.16f),
                0.9f to surface.copy(alpha = 0.05f),
                1f to Color.Transparent,
            )
        }
    val bandActive by remember(bandProgress) { derivedStateOf { bandProgress.value > 0.001f } }
    Box(
        modifier =
            modifier
                .graphicsLayer { alpha = bandProgress.value }
                .progressiveTextureBlur(
                    backdrop = rawBackdrop,
                    shape = RectangleShape,
                    gradient = progressiveGradient,
                    blurRadius = GlassTopAppBarDefaults.ProgressiveBlurRadius.value,
                    enabled = bandActive,
                )
                .drawWithContent {
                    drawContent()
                    if (bandActive) drawRect(brush = scrimBrush)
                },
    )
}

@Composable
private fun SolidTopBarBand(
    surface: Color,
    bandProgress: State<Float>,
    band: Brush?,
    modifier: Modifier = Modifier,
) {
    val overhangPx = with(LocalDensity.current) { GlassTopAppBarDefaults.BandOverhang.toPx() }
    val solidBand = remember(surface, overhangPx) { SolidBandBrush(surface, overhangPx) }
    Box(
        modifier =
            modifier
                .graphicsLayer {
                    alpha = bandProgress.value
                    transformOrigin = TransformOrigin(0.5f, 0f)
                    scaleY = if (size.height > 0f) (size.height + overhangPx) / size.height else 1f
                }
                .background(band ?: solidBand),
    )
}

@Composable
private fun PageTopBarTitle(
    title: String,
    centered: Boolean,
    titleContent: (@Composable () -> Unit)?,
) {
    if (titleContent != null) {
        titleContent()
    } else if (title.isNotEmpty()) {
        if (centered) {
            Text(
                text = title,
                style = MiuixTheme.textStyles.title3,
                fontWeight = FontWeight.SemiBold,
                color = MiuixTheme.colorScheme.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center,
            )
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
    progressiveBlur: Boolean,
    measurements: TopBarBandMeasurements,
    background: @Composable (Modifier) -> Unit,
    navigationIcon: @Composable () -> Unit,
    title: @Composable () -> Unit,
    actions: @Composable RowScope.() -> Unit,
    bottomContent: @Composable () -> Unit,
) {
    val topInsets = WindowInsets.systemBars
    val horizontalInsets = WindowInsets.displayCutout.union(WindowInsets.navigationBars)
    val safeDrawing = WindowInsets.safeDrawing
    Layout(
        modifier = modifier,
        content = {
            background(Modifier.layoutId(SlotBackground))
            Box(Modifier.layoutId(SlotNavigation)) { navigationIcon() }
            Box(Modifier.layoutId(SlotTitle), contentAlignment = Alignment.Center) { title() }
            Row(
                modifier = Modifier.layoutId(SlotActions),
                horizontalArrangement = Arrangement.End,
                verticalAlignment = Alignment.CenterVertically,
                content = actions,
            )
            Box(Modifier.layoutId(SlotBottom)) { bottomContent() }
        },
    ) { measurables, constraints ->
        val insets = resolveBarInsets(topInsets, horizontalInsets, safeDrawing)
        measureTopBar(
            measurables = measurables,
            constraints = constraints,
            insets = insets,
            useCenteredTitle = useCenteredTitle,
            progressiveBlur = progressiveBlur,
            measurements = measurements,
        )
    }
}

private data class TopBarInsets(
    val top: Int,
    val start: Int,
    val end: Int,
    val safeHorizontal: Int,
)

private fun MeasureScope.resolveBarInsets(
    topInsets: WindowInsets,
    horizontalInsets: WindowInsets,
    safeDrawing: WindowInsets,
): TopBarInsets {
    val left = horizontalInsets.getLeft(this, layoutDirection)
    val right = horizontalInsets.getRight(this, layoutDirection)
    val isLtr = layoutDirection == LayoutDirection.Ltr
    return TopBarInsets(
        top = topInsets.getTop(this),
        start = if (isLtr) left else right,
        end = if (isLtr) right else left,
        safeHorizontal =
            maxOf(
                safeDrawing.getLeft(this, layoutDirection),
                safeDrawing.getRight(this, layoutDirection),
            ),
    )
}

private fun MeasureScope.measureTopBar(
    measurables: List<Measurable>,
    constraints: Constraints,
    insets: TopBarInsets,
    useCenteredTitle: Boolean,
    progressiveBlur: Boolean,
    measurements: TopBarBandMeasurements,
): MeasureResult {
    val horizontalPad = GlassTopAppBarDefaults.HorizontalPadding.roundToPx()
    val collapsedHeight = TopAppBarDefaults.CollapsedHeight.roundToPx()
    val contentTop = collapsedHeight + TopAppBarDefaults.LargeTitleBottomPadding.roundToPx()
    val loose = constraints.copy(minWidth = 0, minHeight = 0)
    val nav = measurables.first { it.layoutId == SlotNavigation }.measure(loose)
    val actions = measurables.first { it.layoutId == SlotActions }.measure(loose)
    val width =
        if (constraints.hasBoundedWidth) constraints.maxWidth
        else nav.width + actions.width + horizontalPad * 2 + insets.start + insets.end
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
            actionsWidth = actions.width,
        )
    val title =
        measurables
            .first { it.layoutId == SlotTitle }
            .measure(
                Constraints(
                    minWidth = 0,
                    maxWidth = titleSpec.maxWidth,
                    minHeight = 0,
                    maxHeight = collapsedHeight,
                ),
            )
    val bottom =
        measurables
            .first { it.layoutId == SlotBottom }
            .measure(
                constraints.copy(
                    minWidth = 0,
                    maxWidth = (width - insets.start - insets.end).coerceAtLeast(0),
                    minHeight = 0,
                ),
            )
    val totalHeight = insets.top + contentTop + bottom.height
    measurements.updateStartFraction(progressiveBlur, bottom.height, totalHeight)
    val background =
        measurables
            .first { it.layoutId == SlotBackground }
            .measure(Constraints.fixed(width, totalHeight))
    val placed =
        PlacedTopBar(
            width = width,
            horizontalPad = horizontalPad,
            insets = insets,
            verticalCenter = insets.top + collapsedHeight / 2,
            bottomTop = insets.top + contentTop,
            titleX = resolveTitleX(width, title.width, titleSpec),
            background = background,
            nav = nav,
            actions = actions,
            title = title,
            bottom = bottom,
        )
    return layout(width, totalHeight) { placeTopBar(placed) }
}

private fun TopBarBandMeasurements.updateStartFraction(
    progressiveBlur: Boolean,
    bottomHeight: Int,
    totalHeight: Int,
) {
    val next =
        if (progressiveBlur && totalHeight > 0 && bottomHeight > 0) {
            (bottomHeight.toFloat() / totalHeight.toFloat()).coerceIn(0f, 0.95f)
        } else {
            0f
        }
    if (progressiveStartFraction != next) progressiveStartFraction = next
}

private class PlacedTopBar(
    val width: Int,
    val horizontalPad: Int,
    val insets: TopBarInsets,
    val verticalCenter: Int,
    val bottomTop: Int,
    val titleX: Int,
    val background: Placeable,
    val nav: Placeable,
    val actions: Placeable,
    val title: Placeable,
    val bottom: Placeable,
)

private fun Placeable.PlacementScope.placeTopBar(bar: PlacedTopBar) {
    bar.background.placeRelative(0, 0)
    if (bar.nav.width > 0) {
        bar.nav.placeRelative(
            x = bar.insets.start + bar.horizontalPad,
            y = bar.verticalCenter - bar.nav.height / 2,
        )
    }
    if (bar.actions.width > 0) {
        bar.actions.placeRelative(
            x = bar.width - bar.insets.end - bar.horizontalPad - bar.actions.width,
            y = bar.verticalCenter - bar.actions.height / 2,
        )
    }
    if (bar.title.width > 0) {
        bar.title.placeRelative(x = bar.titleX, y = bar.verticalCenter - bar.title.height / 2)
    }
    if (bar.bottom.height > 0) {
        bar.bottom.placeRelative(x = bar.insets.start, y = bar.bottomTop)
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

/**
 * 没有毛玻璃时顶栏的底：整条顶栏是不透明的 [color]，下缘外 [overhang] 那一截淡到透明。画顶栏高的一块，再纵向拉长 [overhang]， 所以顶栏下缘在刷子里的位置是
 * 高×高/(高+[overhang])。
 */
private class SolidBandBrush(private val color: Color, private val overhang: Float) :
    ShaderBrush() {
    override fun createShader(size: Size): Shader {
        val height = size.height.coerceAtLeast(1f)
        val barBottom = height * height / (height + overhang)
        return LinearGradientShader(
            from = Offset(0f, barBottom),
            to = Offset(0f, height),
            colors = listOf(color, color.copy(alpha = 0f)),
        )
    }

    override fun equals(other: Any?) =
        other is SolidBandBrush && other.color == color && other.overhang == overhang

    override fun hashCode() = 31 * color.hashCode() + overhang.hashCode()
}
