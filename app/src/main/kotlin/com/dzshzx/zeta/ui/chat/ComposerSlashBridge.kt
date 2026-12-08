package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.UiLanguage
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** 输入栏上方待渲染的斜杠命令或 `$` 技能候选列表（由中枢 `composer.suggest` 算出，纯展示状态）。 */
@Immutable
data class ComposerSlashState(
    val trigger: Char = '/',
    val suggestions: List<SlashCommand> = emptyList(),
)

/** 中枢斜杠命令交互控制器：提供当前候选状态与点击补全回调。 */
internal class HubSlashController(
    val state: ComposerSlashState,
    val onPick: (String) -> Unit,
)

/** 无语义快速短路：光标未折叠、在开头或正文不含可用触发符时跳过 IPC。 */
private fun mayTriggerSlash(text: String, cursor: TextRange, harness: String): Boolean {
    if (!cursor.collapsed || cursor.start <= 0) return false
    if ('/' in text) return true
    return Harnesses.desc(harness).caps.dollarSkillTrigger && '$' in text
}

/** 经中枢驱动输入栏的斜杠/技能候选查询、预启动进程与点击补全（UTF-16 光标直接透传中枢）。 */
@Composable
internal fun rememberHubSlash(
    conversation: Conversation,
    input: TextFieldState,
    allowSettings: Boolean,
    bridge: HubBridge?,
): HubSlashController {
    var slashState by remember(conversation.key) { mutableStateOf(ComposerSlashState()) }
    var wasTyping by remember(conversation.key) { mutableStateOf(false) }
    val typed = input.text.toString()
    val cursor = input.selection
    val harness = conversation.harness
    val commands = conversation.commands
    val lang = UiLanguage.current
    val scope = rememberCoroutineScope()

    LaunchedEffect(
        conversation.key,
        typed,
        cursor,
        commands,
        harness,
        allowSettings,
        lang,
        bridge,
    ) {
        if (bridge == null || !mayTriggerSlash(typed, cursor, harness)) {
            wasTyping = false
            slashState = ComposerSlashState()
            return@LaunchedEffect
        }
        val convId = bridge.convIdOf(conversation)
        val result =
            withContext(Dispatchers.IO) {
                bridge.composer.suggestSlash(
                    convId = convId,
                    text = typed,
                    caretUtf16 = cursor.start,
                    allowSettings = allowSettings,
                    harness = harness,
                    fallbackCommands = commands,
                )
            }
        if (input.text.toString() != typed || input.selection != cursor) return@LaunchedEffect
        if (result.typing && !wasTyping && result.canPrepare) conversation.prepare()
        wasTyping = result.typing
        slashState =
            if (result.typing && result.commands.isNotEmpty()) {
                ComposerSlashState(trigger = result.trigger, suggestions = result.commands)
            } else {
                ComposerSlashState()
            }
    }

    val onPick: (String) -> Unit =
        remember(conversation, input, bridge, scope) {
            { name -> completeSlashViaHub(conversation, input, bridge, scope, name) }
        }
    return HubSlashController(state = slashState, onPick = onPick)
}

private fun completeSlashViaHub(
    conversation: Conversation,
    input: TextFieldState,
    bridge: HubBridge?,
    scope: CoroutineScope,
    name: String,
) {
    if (bridge == null) return
    val snapText = input.text.toString()
    val snapCursor = input.selection
    if (!snapCursor.collapsed) return
    val convId = bridge.convIdOf(conversation)
    val curHarness = conversation.harness
    scope.launch {
        val done =
            withContext(Dispatchers.IO) {
                bridge.composer.completeSlash(
                    convId = convId,
                    text = snapText,
                    caretUtf16 = snapCursor.start,
                    name = name,
                    harness = curHarness,
                )
            } ?: return@launch
        if (input.text.toString() != snapText || input.selection != snapCursor) return@launch
        input.edit {
            replace(0, length, done.text)
            selection = TextRange(done.caret.coerceIn(0, length))
        }
    }
}
