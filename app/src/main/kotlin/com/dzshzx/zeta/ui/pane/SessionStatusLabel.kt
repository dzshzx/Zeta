package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionStatus.Activity
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize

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

/** 会话列表行尾的状态记号：与行尾图钉同尺寸，读屏朗读对应的状态文字。 */
@Composable
fun SessionStatusLabel(status: SessionStatus) {
    val label = statusText(status)
    StatusMark(
        kind = activityMark(status.activity),
        size = StatusMarkSize.Regular,
        modifier = Modifier.semantics { contentDescription = label },
    )
}
