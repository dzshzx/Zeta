package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

fun launchOptionsSet(
    harness: String,
    agent: String,
    dirs: List<String>,
    sandbox: Boolean,
): Boolean =
    agent.isNotBlank() || dirs.isNotEmpty() || (sandbox && Harnesses.desc(harness).caps.sandbox)

internal fun Conversation.hasLaunchOptions(): Boolean =
    launchOptionsSet(harness, launchAgent, launchExtraDirs, agySandbox)

@Composable
internal fun ConversationLaunchDialog(
    conversation: Conversation,
    open: Boolean,
    available: Boolean,
    onDismiss: () -> Unit,
) {
    val accounts = LocalAccounts.current
    val desc = Harnesses.desc(conversation.harness)
    val sandboxable = desc.caps.sandbox
    val visible = open && available && conversation.canEditLaunch
    var availableAgents by remember { mutableStateOf<List<String>>(emptyList()) }
    LaunchedEffect(visible, conversation.backend, conversation.harness) {
        if (!visible || desc.agentsDir.isBlank()) {
            availableAgents = emptyList()
            return@LaunchedEffect
        }
        availableAgents =
            withContext(Dispatchers.IO) {
                runCatching {
                        accounts
                            .accounts(conversation.backend, conversation.harness)
                            .config
                            .agents()
                            .map { it.name.trim() }
                            .filter { it.isNotEmpty() }
                            .distinct()
                    }
                    .getOrDefault(emptyList())
            }
    }
    LaunchDialog(
        open = visible,
        harness = conversation.harness,
        initialAgent = conversation.launchAgent,
        initialDirs = conversation.launchExtraDirs,
        initialSandbox = conversation.agySandbox,
        availableAgents = availableAgents,
        onDismiss = onDismiss,
        onSave = { agent, dirs, sandbox ->
            onDismiss()
            conversation.setLaunchOptions(agent, dirs, sandbox.takeIf { sandboxable })
        },
    )
}

@Composable
internal fun LaunchDialog(
    open: Boolean,
    harness: String,
    initialAgent: String,
    initialDirs: List<String>,
    initialSandbox: Boolean,
    availableAgents: List<String> = emptyList(),
    onDismiss: () -> Unit,
    onSave: (String, List<String>, Boolean) -> Unit,
) {
    val sandboxable = Harnesses.desc(harness).caps.sandbox
    var agent by remember { mutableStateOf("") }
    var dirsRaw by remember { mutableStateOf("") }
    var sandbox by remember { mutableStateOf(false) }
    LaunchedEffect(open) {
        if (open) {
            agent = initialAgent
            dirsRaw = initialDirs.joinToString("\n")
            sandbox = initialSandbox
        }
    }
    PageBottomSheet(
        show = open,
        onDismissRequest = onDismiss,
        title = Strings.composerClaudeLaunchTitle(Harnesses.title(harness)),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
                ButtonBarAction(
                    Strings.commonSave(),
                    role = ButtonRole.Primary,
                    onClick = {
                        val dirs = dirsRaw.lines().map { it.trim() }.filter { it.isNotEmpty() }
                        onSave(agent.trim(), dirs, sandbox)
                    },
                ),
            )
        },
    ) {
        DialogTextField(
            value = agent,
            onValueChange = { agent = it },
            title = Strings.composerLaunchAgent(),
            hint = Strings.composerLaunchAgentPlaceholder(),
        )
        if (availableAgents.isNotEmpty()) {
            AgentCandidateChips(
                agents = availableAgents,
                selected = agent.trim(),
                onSelect = { agent = it },
            )
        }
        DialogTextField(
            value = dirsRaw,
            onValueChange = { dirsRaw = it },
            title = Strings.composerLaunchDirs(),
            hint = "/path/one\n/path/two",
            singleLine = false,
            minLines = 2,
            maxLines = 6,
        )
        if (sandboxable) {
            GlassSectionCard {
                DialogOptionRow(
                    title = Strings.setupAgySandbox(),
                    checked = sandbox,
                    onCheckedChange = { sandbox = it },
                    kind = DialogOptionKind.Switch,
                )
            }
        }
    }
}

@Composable
private fun AgentCandidateChips(
    agents: List<String>,
    selected: String,
    onSelect: (String) -> Unit,
) {
    Row(
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
    ) {
        agents.forEach { name ->
            val active = name == selected
            SelectPill(
                text = name,
                selected = active,
                onClick = { onSelect(if (active) "" else name) },
            )
        }
    }
}
