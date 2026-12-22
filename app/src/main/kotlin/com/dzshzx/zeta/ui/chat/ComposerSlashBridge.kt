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
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.UiLanguage
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Immutable
data class ComposerSlashState(
    val trigger: Char = '/',
    val suggestions: List<SlashCommand> = emptyList(),
)

internal class HubSlashController(
    val state: ComposerSlashState,
    val onPick: (String) -> Unit,
)

private fun mayTriggerSlash(text: String, cursor: TextRange, harness: String): Boolean {
    if (!cursor.collapsed || cursor.start <= 0 || cursor.start > text.length) return false
    val allowDollar = Harnesses.desc(harness).caps.dollarSkillTrigger
    var i = cursor.start - 1
    while (i >= 0) {
        val ch = text[i]
        if (ch.isWhitespace() || ch == '\u00A0') return false
        if (ch == '/' || (allowDollar && ch == '$')) return true
        i--
    }
    return false
}

@Composable
internal fun rememberHubSlash(
    conversation: Conversation,
    input: TextFieldState,
    allowSettings: Boolean,
    bridge: HubBridge?,
): HubSlashController {
    var slashState by remember(conversation, input) { mutableStateOf(ComposerSlashState()) }
    var wasTyping by remember(conversation, input) { mutableStateOf(false) }
    val lang = UiLanguage.current
    val scope = rememberCoroutineScope()

    LaunchedEffect(conversation, input, allowSettings, lang, bridge) {
        if (bridge == null) {
            wasTyping = false
            slashState = ComposerSlashState()
            return@LaunchedEffect
        }
        snapshotFlow {
            SlashSnapshot(
                text = input.text.toString(),
                cursor = input.selection,
                harness = conversation.harness,
                commands = conversation.commands,
                sessionId = conversation.sessionId,
            )
        }
            .collectLatest { snap ->
                val next =
                    queryHubSlash(
                        snap = snap,
                        conversation = conversation,
                        input = input,
                        allowSettings = allowSettings,
                        bridge = bridge,
                        wasTyping = wasTyping,
                    ) ?: return@collectLatest
                wasTyping = next.typing
                slashState = next.uiState
            }
    }

    val onPick: (String) -> Unit =
        remember(conversation, input, bridge, scope) {
            { name -> completeSlashViaHub(conversation, input, bridge, scope, name) }
        }
    return HubSlashController(state = slashState, onPick = onPick)
}

private data class SlashSnapshot(
    val text: String,
    val cursor: TextRange,
    val harness: String,
    val commands: List<SlashCommand>,
    val sessionId: String?,
)

private data class SlashQueryOutcome(val typing: Boolean, val uiState: ComposerSlashState)

private suspend fun queryHubSlash(
    snap: SlashSnapshot,
    conversation: Conversation,
    input: TextFieldState,
    allowSettings: Boolean,
    bridge: HubBridge,
    wasTyping: Boolean,
): SlashQueryOutcome? {
    if (!mayTriggerSlash(snap.text, snap.cursor, snap.harness)) {
        return SlashQueryOutcome(typing = false, uiState = ComposerSlashState())
    }
    val convId = bridge.convIdOf(conversation)
    val result =
        withContext(Dispatchers.IO) {
            bridge.composer.suggestSlash(
                convId = convId,
                text = snap.text,
                caretUtf16 = snap.cursor.start,
                allowSettings = allowSettings,
                harness = snap.harness,
                fallbackCommands = snap.commands,
            )
        }
    if (
        conversation.sessionId != snap.sessionId ||
            input.text.toString() != snap.text ||
            input.selection != snap.cursor
    ) {
        return null
    }
    if (result.typing && !wasTyping && result.canPrepare) conversation.prepare()
    val ui =
        if (result.typing && result.commands.isNotEmpty()) {
            ComposerSlashState(trigger = result.trigger, suggestions = result.commands)
        } else {
            ComposerSlashState()
        }
    return SlashQueryOutcome(typing = result.typing, uiState = ui)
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
    val binding = SlashSessionBinding.of(conversation)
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
        if (
            conversation.key != binding.conversationKey ||
                conversation.sessionId != binding.sessionId ||
                input.text.toString() != snapText ||
                input.selection != snapCursor
        ) {
            return@launch
        }
        input.edit {
            replace(0, length, done.text)
            selection = TextRange(done.caret.coerceIn(0, length))
        }
    }
}
