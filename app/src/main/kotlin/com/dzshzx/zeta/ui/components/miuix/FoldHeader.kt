package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.pingPong
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 时间线里弱化的文字和图标的颜色：主文字色调淡。可折叠块的标题行、数字助理浮窗的工作过程那一行都用。 */
class WorkInk(val border: Color, val muted: Color, val icon: Color)

@Composable
fun rememberWorkInk(): WorkInk {
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    val ink = colors.onBackground
    return remember(ink, dark) {
        WorkInk(
            border = ink.copy(alpha = if (dark) 0.10f else 0.065f),
            muted = ink.copy(alpha = if (dark) 0.56f else 0.52f),
            icon = ink.copy(alpha = if (dark) 0.50f else 0.45f),
        )
    }
}

/** 可折叠块标题行的层级。 */
enum class FoldHeaderLevel(
    internal val minHeight: Dp,
    internal val inset: Dp,
    internal val bodyBottom: Dp,
) {
    /** 卡片顶上那一行：最小 42dp 高，左右留 14，按下时整行（随卡片裁切）变色。展开的内容离卡片底边 10。 */
    Card(42.dp, 14.dp, 10.dp),

    /** 卡片里的一步：最小 34dp 高，左右由卡片给，按下时是一块 8dp 超椭圆。展开的内容和下一步隔 8。 */
    Step(34.dp, 0.dp, 8.dp),
}

/**
 * 一个可折叠块：[header] 是同一 [level] 的 [FoldHeaderRow]（外面可以再套长按菜单），[open] 时下面用折叠动画展开 [content]。
 * 展开的内容和标题行同宽：左缘对着行首图标的左缘，右缘对着行尾箭头的右缘，上下留白也在这里定；调用处只给内容，不写缩进。 [content] 里的几块之间隔 8。
 */
@Composable
fun FoldBlock(
    open: Boolean,
    header: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    level: FoldHeaderLevel = FoldHeaderLevel.Step,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(modifier = modifier.fillMaxWidth()) {
        header()
        AnimatedVisibility(visible = open, enter = FoldEnter, exit = FoldExit) {
            Column(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(start = level.inset, end = level.inset, bottom = level.bodyBottom),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                content = content,
            )
        }
    }
}

/**
 * 可折叠块的标题行：15dp 图标、标题（[active] 时轻微呼吸）、[trailing]（用时、增删行数、跳转键），末尾是展开箭头 [Chevron]。 [expanded] 为 null
 * 时不画箭头（不能展开，或点了是跳到别处）；[onClick] 为 null 时整行不能点。[iconTint] 为 null 时用 [rememberWorkInk] 的图标色。
 */
@Composable
fun FoldHeaderRow(
    icon: ImageVector,
    title: String,
    expanded: Boolean?,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    level: FoldHeaderLevel = FoldHeaderLevel.Card,
    iconTint: Color? = null,
    active: Boolean = false,
    onClickLabel: String? = null,
    trailing: (@Composable RowScope.() -> Unit)? = null,
) {
    val ink = rememberWorkInk()
    val label =
        onClickLabel ?: expanded?.let { if (it) Strings.chatCollapse() else Strings.chatExpand() }
    val press =
        when {
            onClick == null -> Modifier
            level == FoldHeaderLevel.Step ->
                Modifier.clip(SquircleShape(ZetaCorner.S))
                    .clickable(onClickLabel = label, onClick = onClick)
            else -> Modifier.clickable(onClickLabel = label, onClick = onClick)
        }
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .heightIn(min = level.minHeight)
                .then(press)
                .padding(horizontal = level.inset),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            modifier = Modifier.size(15.dp),
            tint = iconTint ?: ink.icon,
        )
        Spacer(Modifier.width(10.dp))
        PulsingText(
            text = title,
            active = active,
            color = ink.muted,
            modifier = Modifier.weight(1f),
        )
        trailing?.invoke(this)
        if (expanded != null) Chevron(expanded)
    }
}

/** 进行中的那一行轻微呼吸，提示还在跑。 */
@Composable
private fun PulsingText(
    text: String,
    active: Boolean,
    color: Color,
    modifier: Modifier = Modifier,
) {
    val clock = if (active) rememberIndicatorClock() else null
    Text(
        text = text,
        style = MiuixTheme.textStyles.body2.copy(fontSize = 13.5.sp),
        color = color,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier =
            modifier.graphicsLayer {
                alpha = clock?.let { pingPong(it.value, 800, 0.45f, 1f) } ?: 1f
            },
    )
}
