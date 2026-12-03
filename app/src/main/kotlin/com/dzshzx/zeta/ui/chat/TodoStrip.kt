package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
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
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ChatStripDivider
import com.dzshzx.zeta.ui.components.miuix.ChatStripItem
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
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
    var expanded by rememberSaveable { mutableStateOf(false) }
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

    ChatStrip(
        modifier = modifier,
        onClick = { expanded = !expanded },
        onClickLabel = if (expanded) Strings.chatTodoCollapse() else Strings.chatTodoExpand(),
        headerModifier =
            Modifier.semantics {
                contentDescription = Strings.chatTodoA11y(list.done, list.total, summary)
            },
        below = {
            AnimatedVisibility(visible = expanded, enter = FoldEnter, exit = FoldExit) {
                val scroll = rememberScrollState()
                Column(
                    Modifier.fillMaxWidth()
                        .heightIn(max = 232.dp)
                        .overflowFade(scroll, Orientation.Vertical)
                        .verticalScroll(scroll)
                        .padding(bottom = 4.dp),
                ) {
                    ChatStripDivider()
                    list.entries.forEach { entry -> TodoRow(entry) }
                }
            }
        },
    ) {
        ProgressRing(done = list.done, total = list.total, allDone = list.allDone)
        Spacer(Modifier.width(8.dp))
        Text(
            text = "$position/${list.total}",
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontWeight = FontWeight.Medium,
                    fontFeatureSettings = "tnum",
                ),
            color = statusTextColor(if (list.allDone) StatusTone.Success else StatusTone.Running),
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
        Chevron(expanded)
        ChatStripAction(MiuixSymbolIcons.Close1, Strings.chatTodoDismiss()) {
            dismissed = signature
        }
    }
}

/** 展开的清单里的一项：状态记号和这一项；进行中的加粗，做完的划掉、改用灰色。 */
@Composable
private fun TodoRow(entry: TodoEntry) {
    val colors = MiuixTheme.colorScheme
    ChatStripItem(
        leading = {
            StatusMark(
                todoMark(entry.status),
                StatusMarkSize.Regular,
                Modifier.semantics {
                    if (entry.status == TodoStatus.Completed)
                        contentDescription = Strings.chatDone()
                },
            )
        },
    ) { style ->
        Text(
            text =
                if (entry.status == TodoStatus.InProgress) entry.activeFormSaid()
                else entry.contentSaid(),
            style =
                style.copy(
                    fontWeight =
                        if (entry.status == TodoStatus.InProgress) FontWeight.Medium
                        else FontWeight.Normal,
                    textDecoration =
                        if (entry.status == TodoStatus.Completed) TextDecoration.LineThrough
                        else null,
                ),
            color =
                if (entry.status == TodoStatus.Completed) colors.onSurfaceVariantSummary
                else colors.onBackground,
        )
    }
}

/** 待办一项的状态对应的记号：完成、进行中、待做。 */
private fun todoMark(status: TodoStatus): StatusMarkKind =
    when (status) {
        TodoStatus.Completed -> StatusMarkKind.Done
        TodoStatus.InProgress -> StatusMarkKind.Running
        TodoStatus.Pending -> StatusMarkKind.Idle
    }

/** 完成比例的小圆环；全部完成时是完成记号。 */
@Composable
private fun ProgressRing(done: Int, total: Int, allDone: Boolean) {
    if (allDone) {
        StatusMark(StatusMarkKind.Done, StatusMarkSize.Regular)
        return
    }
    val fraction by
        animateFloatAsState(
            if (total == 0) 0f else done.toFloat() / total,
            tween(300),
            label = "todo-progress",
        )
    // 和全部完成时的记号一样大，换过去时不跳
    CircularProgressIndicator(
        progress = { fraction },
        strokeWidth = 2.2.dp,
        size = StatusMarkSize.Regular.diameter,
    )
}
