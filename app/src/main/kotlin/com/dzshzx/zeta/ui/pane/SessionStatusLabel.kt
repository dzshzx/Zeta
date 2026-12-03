package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.Composable
import androidx.compose.ui.layout.FirstBaseline
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionStatus.Activity
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlin.math.roundToInt
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 字形的中线在基线上方多少个字号：汉字、数字和大写字母都差不多在这里，和用哪套字体关系不大。 */
private const val GLYPH_CENTER_EM = 0.36f

fun statusText(status: SessionStatus): String =
    when (status.activity) {
        Activity.Waiting -> Strings.sidebarStatusWaiting()
        Activity.Answering -> Strings.sidebarStatusAnswering()
        Activity.Background -> Strings.sidebarStatusBackground(status.tasks)
        Activity.Unread -> Strings.sidebarStatusUnread()
        Activity.Idle -> Strings.sidebarStatusIdle()
    }

/** 会话状态对应的记号：等你确认、回答中、后台在跑、有新回答（完成）、空闲。 */
private fun activityMark(activity: Activity): StatusMarkKind =
    when (activity) {
        Activity.Waiting -> StatusMarkKind.AwaitingUser
        Activity.Answering -> StatusMarkKind.Running
        Activity.Background -> StatusMarkKind.Background
        Activity.Unread -> StatusMarkKind.Done
        Activity.Idle -> StatusMarkKind.Idle
    }

/** 会话列表行尾的状态：一个记号加两三个字，颜色跟着状态走。记号的圆心对着文字字形的中线。 */
@Composable
fun SessionStatusLabel(status: SessionStatus) {
    val mark = activityMark(status.activity)
    // 字重用常规：中文、英文和数字在各种字体下都是同一个粗细
    val style = MiuixTheme.textStyles.footnote2.copy(fontWeight = FontWeight.Normal)
    Layout(
        content = {
            StatusMark(mark, StatusMarkSize.Compact)
            Text(
                text = statusText(status),
                style = style,
                color = statusTextColor(mark.tone),
                maxLines = 1,
            )
        },
    ) { measurables, constraints ->
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val mark = measurables[0].measure(loose)
        val text = measurables[1].measure(loose)
        val gap = 5.dp.roundToPx()
        // 行框的中线随字体的上下留白变，字形的中线不变：按基线算
        val center = text[FirstBaseline] - (style.fontSize.toPx() * GLYPH_CENTER_EM).roundToInt()
        val markTop = center - mark.height / 2
        val shift = maxOf(0, -markTop)
        layout(mark.width + gap + text.width, maxOf(text.height, markTop + mark.height) + shift) {
            mark.place(0, markTop + shift)
            text.place(mark.width + gap, shift)
        }
    }
}
