package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 输入卡片上方的任务清单（样子照排队条）：一行显示做到第几项、正在做哪一项，点开是整份清单。清单是核心从清单工具的调用归并好的（conv.state 的 todos），旧会话里更早建的也在。
 * 全部做完、这一轮也结束了就不再显示；× 把这一份收掉，清单再有变化时重新出来。
 */
@Composable
fun TodoStrip(list: TodoList?, busy: Boolean, modifier: Modifier = Modifier) {
    list ?: return
    val signature =
        remember(list) {
            list.entries
                .joinToString("\u0000") { "${it.key}:${it.status}:${it.content}" }
                .hashCode()
        }
    var dismissed by rememberSaveable { mutableStateOf<Int?>(null) }
    if (dismissed == signature || (list.allDone && !busy)) return

    val colors = MiuixTheme.colorScheme
    val shape = remember { SquircleShape(ChatStripCorner) }
    var expanded by rememberSaveable { mutableStateOf(false) }
    val chevron by
        animateFloatAsState(if (expanded) 180f else 0f, tween(180), label = "todo-chevron")
    val current = list.current
    val position = minOf(list.done + if (current != null) 1 else 0, list.total)
    val summary =
        when {
            list.allDone -> Strings.chatTodoAllDone()
            current != null -> current.activeFormSaid()
            else ->
                list.next?.let { Strings.chatTodoNext(it.contentSaid()) }
                    ?: Strings.chatTodoAllDone()
        }

    Column(modifier = modifier.fillMaxWidth().chatPanel(shape)) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .clickable(
                        onClickLabel =
                            if (expanded) Strings.chatTodoCollapse() else Strings.chatTodoExpand(),
                    ) {
                        expanded = !expanded
                    }
                    .padding(start = 12.dp, end = 4.dp, top = 3.dp, bottom = 3.dp)
                    .semantics {
                        contentDescription = Strings.chatTodoA11y(list.done, list.total, summary)
                    },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ProgressRing(done = list.done, total = list.total, allDone = list.allDone)
            Spacer(Modifier.width(7.dp))
            Text(
                text = "$position/${list.total}",
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontWeight = FontWeight.Medium,
                        fontFeatureSettings = "tnum",
                    ),
                color =
                    statusTextColor(if (list.allDone) StatusTone.Success else StatusTone.Running),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                text = summary,
                style = MiuixTheme.textStyles.body2,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).padding(vertical = 5.dp),
            )
            Icon(
                ZetaIcons.ChevronDown,
                contentDescription = null,
                modifier = Modifier.padding(start = 4.dp).size(16.dp).rotate(chevron),
                tint = colors.onBackgroundVariant,
            )
            ActionIcon(
                MiuixSymbolIcons.Close1,
                Strings.chatTodoDismiss(),
                colors.onBackgroundVariant,
            ) {
                dismissed = signature
            }
        }
        AnimatedVisibility(
            visible = expanded,
            enter = FoldEnter,
            exit = FoldExit,
        ) {
            Column(
                Modifier.fillMaxWidth()
                    .heightIn(max = 232.dp)
                    .verticalScroll(rememberScrollState())
                    .padding(bottom = 6.dp),
            ) {
                HorizontalDivider(
                    modifier = Modifier.padding(horizontal = 12.dp),
                    color = colors.dividerLine,
                )
                list.entries.forEach { entry -> TodoRow(entry) }
            }
        }
    }
}

@Composable
private fun TodoRow(entry: TodoEntry) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            Modifier.fillMaxWidth().padding(start = 14.dp, end = 14.dp, top = 6.dp, bottom = 2.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Box(Modifier.padding(top = 2.dp).size(16.dp), contentAlignment = Alignment.Center) {
            StatusMark(entry.status)
        }
        Spacer(Modifier.width(9.dp))
        Text(
            text =
                if (entry.status == TodoStatus.InProgress) entry.activeFormSaid()
                else entry.contentSaid(),
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontWeight =
                        if (entry.status == TodoStatus.InProgress) FontWeight.Medium
                        else FontWeight.Normal,
                    textDecoration =
                        if (entry.status == TodoStatus.Completed) TextDecoration.LineThrough
                        else null,
                ),
            color =
                when (entry.status) {
                    TodoStatus.Completed -> colors.onSurfaceVariantActions
                    TodoStatus.InProgress -> colors.onBackground
                    TodoStatus.Pending -> colors.onBackground
                },
            modifier = Modifier.weight(1f),
        )
    }
}

/** 完成：绿底对勾；进行中：主题色圆圈里一个实心点；待做：空心圆圈。 */
@Composable
private fun StatusMark(status: TodoStatus) {
    val colors = MiuixTheme.colorScheme
    when (status) {
        TodoStatus.Completed ->
            Box(
                Modifier.size(15.dp).clip(CircleShape).background(statusColor(StatusTone.Success)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    MiuixSymbolIcons.Ok,
                    contentDescription = Strings.chatDone(),
                    modifier = Modifier.size(11.dp),
                    tint = colors.onPrimary,
                )
            }
        TodoStatus.InProgress ->
            Box(
                Modifier.size(15.dp).border(1.5.dp, statusColor(StatusTone.Running), CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    Modifier.size(6.dp)
                        .clip(CircleShape)
                        .background(statusColor(StatusTone.Running)),
                )
            }
        TodoStatus.Pending ->
            Box(Modifier.size(15.dp).border(1.2.dp, statusColor(StatusTone.Neutral), CircleShape))
    }
}

/** 完成比例的小圆环；全部完成时是绿色对勾。 */
@Composable
private fun ProgressRing(done: Int, total: Int, allDone: Boolean) {
    if (allDone) {
        Box(
            Modifier.size(16.dp).clip(CircleShape).background(statusColor(StatusTone.Success)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                MiuixSymbolIcons.Ok,
                contentDescription = null,
                modifier = Modifier.size(11.dp),
                tint = MiuixTheme.colorScheme.onPrimary,
            )
        }
        return
    }
    val track = MiuixTheme.colorScheme.secondaryContainer
    val primary = MiuixTheme.colorScheme.primary
    val fraction by
        animateFloatAsState(
            if (total == 0) 0f else done.toFloat() / total,
            tween(300),
            label = "todo-progress",
        )
    Canvas(Modifier.size(16.dp)) {
        val stroke = 2.2.dp.toPx()
        val inset = stroke / 2
        val arcSize = Size(size.width - stroke, size.height - stroke)
        drawArc(
            track,
            0f,
            360f,
            useCenter = false,
            topLeft = Offset(inset, inset),
            size = arcSize,
            style = Stroke(stroke),
        )
        if (fraction > 0f) {
            drawArc(
                primary,
                -90f,
                360f * fraction,
                useCenter = false,
                topLeft = Offset(inset, inset),
                size = arcSize,
                style = Stroke(stroke, cap = StrokeCap.Round),
            )
        }
    }
}
