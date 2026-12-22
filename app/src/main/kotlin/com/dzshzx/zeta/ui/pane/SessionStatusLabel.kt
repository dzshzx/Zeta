package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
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

private fun activityMark(activity: Activity): StatusMarkKind =
    when (activity) {
        Activity.Waiting -> StatusMarkKind.AwaitingUser
        Activity.Answering -> StatusMarkKind.Running
        Activity.Background -> StatusMarkKind.Background
        Activity.Unread -> StatusMarkKind.Done
        Activity.Idle -> StatusMarkKind.Idle
    }

@Composable
fun SessionStatusLabel(status: SessionStatus, announce: Boolean = true) {
    val label = statusText(status)
    val base = Modifier.testTag("session_status_${status.activity.name.lowercase()}")
    StatusMark(
        kind = activityMark(status.activity),
        size = StatusMarkSize.Regular,
        modifier = if (announce) base.semantics { contentDescription = label } else base,
    )
}
