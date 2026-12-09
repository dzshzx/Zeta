package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.coerceAtLeast
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusDotLabelIndent
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberLineHeight
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 输入卡片上方那一叠条的连续曲率轮廓：比输入卡片小一档。 */
private val ChatStripGlassShape = clearGlassShape(ZetaCorner.Surface)
private val ChatStripOutlineShape = glassOutlineShape(ChatStripGlassShape)

/** 条里内容的左缘。条内列表行、分隔线都对齐到这里。 */
private val ChatStripStart = 14.dp

/** 条的右边留白：行尾的图标键（`IconButtonSize.Small`，30dp）自带 7dp 空，图标右缘落在离边 11dp 处。 */
private val ChatStripEnd = 4.dp

/** 条和条内一行的最小高：一个 30dp 图标键上下各留 1dp。 */
private val ChatStripLine = 32.dp

/**
 * 输入卡片上方的一条（后台任务、任务清单、编辑提示、排队、后台屏幕）：一行 [content]，给了 [onClick] 时整行可点。[below] 是这一行下面点开的清单， 用
 * [ChatStripList]。[headerModifier] 加在那一行上（比如给整行一句读屏说明）。毛玻璃开启时为玻璃浮层，否则退回 [floatSurface]。
 */
@Composable
fun ChatStrip(
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    headerModifier: Modifier = Modifier,
    below: (@Composable ColumnScope.() -> Unit)? = null,
    content: @Composable RowScope.() -> Unit,
) {
    // 玻璃底铺在独立兄弟背景层，与前景内容隔离渲染节点，避免条内呼吸点、转圈或秒表重绘牵连整条液态玻璃重算
    Box(modifier = modifier.fillMaxWidth()) {
        Box(
            modifier =
                Modifier.matchParentSize()
                    .graphicsLayer()
                    .chatPanelSurface(
                        glassShape = ChatStripGlassShape,
                        fallbackShape = ChatStripOutlineShape,
                    ),
        )
        Column(modifier = Modifier.fillMaxWidth().clip(ChatStripOutlineShape)) {
            OnGlassPanel {
                Row(
                    modifier =
                        Modifier.fillMaxWidth()
                            .then(
                                if (onClick != null)
                                    Modifier.clickable(
                                        onClickLabel = onClickLabel,
                                        onClick = onClick,
                                    )
                                else Modifier,
                            )
                            .then(headerModifier)
                            .heightIn(min = ChatStripLine + 6.dp)
                            .padding(
                                start = ChatStripStart,
                                end = ChatStripEnd,
                                top = 3.dp,
                                bottom = 3.dp,
                            ),
                    verticalAlignment = Alignment.CenterVertically,
                    content = content,
                )
                below?.invoke(this)
            }
        }
    }
}

/**
 * 条里「圆点 + 两行」的那块（后台任务与协同工作板、后台屏幕）：第一行是状态圆点加状态字（[StatusDotLabel]），第二行 [detail] 是正文大小的内容，
 * 和第一行的字左缘对齐，圆点挂在字的左边。放进 [ChatStrip] 的行里，[modifier] 给它占的宽度。
 */
@Composable
fun ChatStripStatusLines(
    tone: StatusTone,
    status: String,
    detail: AnnotatedString,
    modifier: Modifier = Modifier,
    breathing: Boolean = false,
) {
    Column(modifier) {
        // 前面已有同色圆点，状态这句用中性灰，不整句染色
        StatusDotLabel(tone, status, breathing = breathing, mutedText = true)
        Text(
            text = detail,
            style = MiuixTheme.textStyles.body2,
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(start = StatusDotLabelIndent),
        )
    }
}

/**
 * 条里点开的清单（任务清单、排队的消息），放在 [ChatStrip] 的 below 里：[visible] 时折叠展开，最高 [maxHeight]，再多就在里面滚动，
 * 上下边缘渐隐。[content] 里放 [ChatStripDivider] 和 [ChatStripItem]。
 */
@Composable
fun ChatStripList(visible: Boolean, maxHeight: Dp, content: @Composable ColumnScope.() -> Unit) {
    AnimatedVisibility(visible = visible, enter = FoldEnter, exit = FoldExit) {
        val scroll = rememberScrollState()
        Column(
            Modifier.fillMaxWidth()
                .heightIn(max = maxHeight)
                .overflowFade(scroll, Orientation.Vertical)
                .verticalScroll(scroll)
                .padding(bottom = 4.dp),
            content = content,
        )
    }
}

/** 条里标题行和下面清单之间、清单各行之间的分隔线，左右和条里的内容对齐。 */
@Composable
fun ChatStripDivider() {
    HorizontalDivider(
        modifier = Modifier.padding(horizontal = ChatStripStart),
        color = MiuixTheme.colorScheme.dividerLine,
    )
}

/**
 * 条里展开的清单的一行（待办的一项、排队的一条）：行首 16dp 宽的记号槽 [leading]，正文 [content]（拿到的字号是 body2，排不下时折行，记号对着第一行）， 行尾
 * [trailing]（图标键）。给了 [onClick] 时整行可点。
 */
@Composable
fun ChatStripItem(
    leading: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    trailing: (@Composable () -> Unit)? = null,
    content: @Composable (TextStyle) -> Unit,
) {
    val style = MiuixTheme.textStyles.body2
    // 正文上下各让出半个「行槽高减一行字高」：一行时字在行槽正中，折成几行时第一行也在行槽正中，和记号、行尾键对齐
    val inset = ((ChatStripLine - rememberLineHeight(style)) / 2).coerceAtLeast(0.dp)
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .then(
                    if (onClick != null)
                        Modifier.clickable(onClickLabel = onClickLabel, onClick = onClick)
                    else Modifier,
                )
                .padding(
                    start = ChatStripStart,
                    end = if (trailing != null) ChatStripEnd else ChatStripStart,
                    top = 2.dp,
                    bottom = 2.dp,
                ),
        verticalAlignment = Alignment.Top,
    ) {
        Box(
            modifier = Modifier.width(16.dp).heightIn(min = ChatStripLine),
            contentAlignment = Alignment.Center,
        ) {
            leading()
        }
        Spacer(Modifier.width(8.dp))
        Box(
            modifier = Modifier.weight(1f).heightIn(min = ChatStripLine).padding(vertical = inset),
            contentAlignment = Alignment.CenterStart,
        ) {
            content(style)
        }
        if (trailing != null) {
            Box(
                modifier = Modifier.heightIn(min = ChatStripLine),
                contentAlignment = Alignment.Center,
            ) {
                trailing()
            }
        }
    }
}

/** 条上的小图标键：`IconButtonSize.Small` 的平按钮（30dp），16dp 图标；默认是读得清的灰。 */
@Composable
fun ChatStripAction(
    icon: ImageVector,
    description: String,
    tint: Color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    onClick: () -> Unit,
) =
    FlatIconButton(
        icon,
        description,
        size = IconButtonSize.Small,
        tint = tint,
        onClick = onClick,
    )
