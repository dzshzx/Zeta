package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ClearGlassActionPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun EmptyState(
    conversation: Conversation,
    cwd: String,
    needsLogin: Boolean,
    onLogin: (String) -> Unit,
    flow: ChatFlowState,
    contentPadding: PaddingValues,
) {
    val colors = MiuixTheme.colorScheme
    // 键盘弹出后地方不够时内容照原样排、能上下滚，不让 Column 把下面的登录提示压扁；地方够时在上下留白之间居中
    BoxWithConstraints(modifier = Modifier.fillMaxSize()) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .heightIn(min = maxHeight)
                    .padding(contentPadding),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            Text(
                text = Strings.chatEmptyGreeting(),
                style = MiuixTheme.textStyles.title2,
                color = colors.onBackground,
            )
            Spacer(Modifier.height(16.dp))
            AgentModelPill(
                conversation = conversation,
                leadIcon = ZetaIcons.Sparkle,
                glass = true,
                modifier = Modifier.padding(bottom = 10.dp),
            )
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier =
                    Modifier.clip(CircleShape)
                        .clickable {
                            if (conversation.backend == Backends.LOCAL) {
                                flow.openLocalCwd(cwd)
                            } else {
                                flow.openRemoteDirPicker()
                            }
                        }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
            ) {
                Icon(
                    ZetaIcons.FolderOpen,
                    contentDescription = null,
                    modifier = Modifier.size(13.dp),
                    tint = colors.onSurfaceVariantSummary,
                )
                Spacer(Modifier.width(5.dp))
                Text(
                    text = cwd,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.StartEllipsis,
                    modifier = Modifier.widthIn(max = 248.dp),
                )
                Spacer(Modifier.width(4.dp))
                Icon(
                    MiuixSymbolIcons.Edit,
                    contentDescription = null,
                    modifier = Modifier.size(12.dp),
                    tint = colors.onSurfaceVariantSummary,
                )
            }
            // 还没登录时发什么都只会报错，先把人领去登录
            if (needsLogin) {
                Spacer(Modifier.height(18.dp))
                Text(
                    text = Strings.chatNotSignedIn(Harnesses.cliName(conversation.harness)),
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onSurfaceVariantSummary,
                )
                Spacer(Modifier.height(14.dp))
                ClearGlassActionPill(
                    text = Strings.chatSignInShort(),
                    accent = true,
                    onClick = { onLogin(conversation.harness) },
                )
            }
        }
    }
}
