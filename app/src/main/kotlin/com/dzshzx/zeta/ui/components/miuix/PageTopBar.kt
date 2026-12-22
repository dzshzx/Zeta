package com.dzshzx.zeta.ui.components.miuix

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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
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
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TopAppBarDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 自定义标题/浮层页面的精简顶栏（专供 `ChatTopBar`、`SubagentScreen`、`ImageViewer`、`AgentDisplayView`）；
 * 标准字符串标题二级页均已迁至 `miuix-ui` 原生 `SmallTopAppBar`（见 [MiuixPageScaffold]）。
 * - 滚动后显示 B2 纯实色底板 + 0.5dp 底边细线（无 16 阶渐隐遮罩）；[band] 可覆盖背景（如看图页透明底）。
 * - 顶栏容器本身不拦截空白处触摸，仅按钮槽与 [titleContent]/[bottomContent] 内交互件响应点击；大字号标题弹性撑高防裁切。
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
) {
    val useCentered = centeredTitle || titleContent != null
    val surface = MiuixTheme.colorScheme.surface
    val stroke = SolidSurface.strokeColor()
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
                        Box(
                            Modifier.testTag(PageTopBarBackgroundTag).drawBehind {
                                if (!isContentScrolled) return@drawBehind
                                if (band != null) {
                                    drawRect(brush = band)
                                } else {
                                    drawRect(color = surface)
                                    val h = SolidSurface.StrokeWidth.toPx()
                                    drawRect(
                                        color = stroke,
                                        topLeft = Offset(0f, size.height - h),
                                        size = Size(size.width, h),
                                    )
                                }
                            },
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
            horizontalAlignment = if (centered) Alignment.CenterHorizontally else Alignment.Start,
        ) {
            Text(
                text = title,
                modifier = Modifier.semantics { heading() },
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
