package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold

/** 测试里展开的侧栏：会话列表 [sessions]，正看着 [currentSessionId]，各会话的状态取 [statusOf]；回调均为空实现。 */
@Composable
internal fun TestSessionPane(
    sessions: List<SessionSummary>,
    currentSessionId: String? = null,
    statusOf: (String) -> SessionStatus? = { null },
) {
    ConversationSidePaneScaffold(
        visible = true,
        backHandlerEnabled = true,
        onOpen = {},
        onDismiss = {},
        pane = { width, revealed, modifier ->
            SessionPane(
                width = width,
                sessions = sessions,
                currentSessionId = currentSessionId,
                revealed = revealed,
                statusOf = statusOf,
                onNewChat = {},
                onOpen = {},
                onDelete = {},
                onRename = { _, _ -> },
                onOpenSettings = {},
                modifier = modifier,
            )
        },
        content = { Box(Modifier.fillMaxSize()) },
    )
}
