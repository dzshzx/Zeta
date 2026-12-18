package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.breathing
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

class WorkInk(val border: Color, val muted: Color, val icon: Color, val title: Color)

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
            title = ink.copy(alpha = if (dark) 0.88f else 0.84f),
        )
    }
}

enum class FoldHeaderLevel(
    internal val minHeight: Dp,
    internal val inset: Dp,
    internal val bodyBottom: Dp,
) {
    Card(42.dp, 14.dp, 10.dp),
    Step(34.dp, 0.dp, 8.dp),
}

/**
 * 一个可折叠块：[header] 是同一 [level] 的 [FoldHeaderRow]（外面可以再套长按菜单），[open] 时下面用折叠动画展开 [content]。
 * 展开的内容和标题行同宽：左缘对着行首图标的左缘（[bodyStart] 可改成对齐标题文字），右缘对着行尾箭头的右缘，上下留白也在这里定；调用处只给内容，不写缩进。 [content]
 * 里的几块之间隔 8。
 */
@Composable
fun FoldBlock(
    open: Boolean,
    header: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    level: FoldHeaderLevel = FoldHeaderLevel.Step,
    bodyStart: Dp = level.inset,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(modifier = modifier.fillMaxWidth()) {
        header()
        AnimatedVisibility(visible = open, enter = FoldEnter, exit = FoldExit) {
            Column(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(start = bodyStart, end = level.inset, bottom = level.bodyBottom),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                content = content,
            )
        }
    }
}

/**
 * 可折叠块的标题行：15dp 图标、标题（[active] 时轻微呼吸）、[trailing]（用时、增删行数、跳转键），末尾是展开箭头 [Chevron]。 [expanded] 为 null
 * 时不画箭头（不能展开，或点了是跳到别处）；[onClick] 为 null 时整行不能点。图标平时是 [rememberWorkInk] 的图标色，[active] 时是主题色， 给了
 * [iconTint] 时用它；[icon] 为 null 时不占图标位。[hint] 是标题后面的灰字（路径、命令），放不下时先省略它的开头。
 */
@Composable
fun FoldHeaderRow(
    icon: ImageVector?,
    title: String,
    expanded: Boolean?,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    level: FoldHeaderLevel = FoldHeaderLevel.Card,
    active: Boolean = false,
    onClickLabel: String? = null,
    hint: String = "",
    titleColor: Color = Color.Unspecified,
    iconTint: Color = Color.Unspecified,
    trailing: (@Composable RowScope.() -> Unit)? = null,
) {
    val ink = rememberWorkInk()
    val label =
        onClickLabel ?: expanded?.let { if (it) Strings.chatCollapse() else Strings.chatExpand() }
    val press =
        when {
            onClick == null -> Modifier
            level == FoldHeaderLevel.Step ->
                Modifier.clip(SquircleShape(ZetaCorner.Control))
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
        if (icon != null) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                modifier = Modifier.size(15.dp),
                tint =
                    when {
                        active -> MiuixTheme.colorScheme.primary
                        else -> iconTint.takeOrElse { ink.icon }
                    },
            )
            Spacer(Modifier.width(10.dp))
        }
        FoldHeaderTitle(title, hint, titleColor.takeOrElse { ink.muted }, active)
        trailing?.invoke(this)
        if (expanded != null) Chevron(expanded)
    }
}

@Composable
private fun RowScope.FoldHeaderTitle(title: String, hint: String, color: Color, active: Boolean) {
    val style = MiuixTheme.textStyles.body2.copy(fontSize = 13.5.sp)
    if (hint.isEmpty()) {
        Text(
            text = title,
            style = style,
            color = color,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f).breathing(active),
        )
        return
    }
    Row(modifier = Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
        // 标题先占满自己的宽度，灰字用剩下的
        Text(
            text = title,
            style = style,
            color = color,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.breathing(active),
        )
        Text(
            text = hint,
            style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.sp),
            color = rememberWorkInk().icon,
            maxLines = 1,
            overflow = TextOverflow.StartEllipsis,
            modifier = Modifier.weight(1f).padding(start = 8.dp),
        )
    }
}

/**
 * 卡片末尾展开、收起的一行：[text]（「展开」「收起」或带行数的说法）后面跟纵向展开箭头 [VerticalChevron]（收起朝下、展开朝上），整行可点；字是 footnote1、说明灰。
 * [contentPadding] 让字的左缘对齐卡片里正文的左缘。长文字卡片（[textBlock]）和文件改动卡都用它。
 */
@Composable
fun FoldToggleRow(
    text: String,
    expanded: Boolean,
    contentPadding: PaddingValues,
    onToggle: () -> Unit,
) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier =
            Modifier.fillMaxWidth()
                .clickable(role = Role.Button, onClick = onToggle)
                .padding(contentPadding),
    ) {
        SmallNote(
            text,
            modifier = Modifier.weight(1f, fill = false),
        )
        VerticalChevron(expanded)
    }
}
