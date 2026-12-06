package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 会话正在别处（终端里、另一个 Zeta 里）运行时，输入栏的位置换成这张说明卡：标题、说明与按钮状态均由中枢按占用状态算好下发（[Conversation.handoffCard]），
 * 闲着时能一键接过来（[com.dzshzx.zeta.core.SessionHandoff.handOver]）。要强行停掉那边，用右上角菜单里的「结束对话」。
 */
@Composable
fun ExternalSessionNotice(conversation: Conversation, modifier: Modifier = Modifier) {
    val card = conversation.handoffCard ?: return
    val colors = MiuixTheme.colorScheme
    Column(
        modifier =
            modifier
                .fillMaxWidth()
                .chatPanelSurface()
                .padding(horizontal = 16.dp, vertical = 14.dp),
    ) {
        Text(
            text = card.title,
            style = MiuixTheme.textStyles.headline2,
            color = colors.onBackground,
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = card.summary,
            style = MiuixTheme.textStyles.footnote1,
            color = colors.onSurfaceVariantSummary,
        )
        Spacer(Modifier.height(12.dp))
        OnGlassPanel {
            ButtonBar(
                ButtonBarAction(
                    card.button,
                    enabled = card.enabled && !conversation.handoff.handing,
                    onClick = conversation.handoff::handOver,
                ),
            )
        }
    }
}
