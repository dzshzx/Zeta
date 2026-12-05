package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Surface
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 新对话设了启动项没有：`--agent`、`--add-dir` 两种工具都算，终端沙箱只算有沙箱的工具。 */
fun launchOptionsSet(
    harness: String,
    agent: String,
    dirs: List<String>,
    sandbox: Boolean,
): Boolean =
    agent.isNotBlank() || dirs.isNotEmpty() || (sandbox && Harnesses.desc(harness).caps.sandbox)

/** 当前对话是否已设置任何启动项。 */
internal fun Conversation.hasLaunchOptions(): Boolean =
    launchOptionsSet(harness, launchAgent, launchExtraDirs, agySandbox)

/** 新对话启动项弹窗：封装当前对话的读写，由聊天页顶栏「更多」菜单打开。 */
@Composable
internal fun ConversationLaunchDialog(
    hub: ConversationHub,
    conversation: Conversation,
    open: Boolean,
    available: Boolean,
    onDismiss: () -> Unit,
) {
    val desc = Harnesses.desc(conversation.harness)
    val sandboxable = desc.caps.sandbox
    val visible = open && available && conversation.canSwitchHarness
    var availableAgents by remember { mutableStateOf<List<String>>(emptyList()) }
    LaunchedEffect(visible, conversation.backend, conversation.harness) {
        if (!visible || desc.agentsDir.isBlank()) {
            availableAgents = emptyList()
            return@LaunchedEffect
        }
        availableAgents =
            withContext(Dispatchers.IO) {
                runCatching {
                        hub.accounts(conversation.backend, conversation.harness)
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

/** 启动项弹窗：标题按工具 [harness]；终端沙箱开关只给有沙箱的工具，别的工具不提它（说的都是当前工具的事）。 */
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
    ConfirmDialog(
        show = open,
        title = Strings.composerClaudeLaunchTitle(Harnesses.title(harness)),
        summary = null,
        confirmText = Strings.commonSave(),
        onConfirm = {
            val dirs = dirsRaw.lines().map { it.trim() }.filter { it.isNotEmpty() }
            onSave(agent.trim(), dirs, sandbox)
        },
        onDismissRequest = onDismiss,
        options =
            if (sandboxable) {
                {
                    DialogOptionRow(
                        title = Strings.setupAgySandbox(),
                        checked = sandbox,
                        onCheckedChange = { sandbox = it },
                        kind = DialogOptionKind.Switch,
                    )
                }
            } else null,
    ) {
        Column(
            verticalArrangement = Arrangement.spacedBy(10.dp),
            modifier = Modifier.fillMaxWidth(),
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
        }
    }
}

/** 已有 Subagent 候选芯片：点击填入输入框，再点已选中的清空；不限制用户手填其他名称。 */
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
            AgentCandidateChip(name = name, active = active) { onSelect(if (active) "" else name) }
        }
    }
}

@Composable
private fun AgentCandidateChip(name: String, active: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val shape = RoundedCornerShape(12.dp)
    val bg = if (active) colors.primary.copy(alpha = 0.14f) else colors.surfaceContainer
    val borderColor = if (active) colors.primary else colors.outline
    val textColor = if (active) colors.primary else colors.onSurfaceVariantSummary
    Surface(
        shape = shape,
        color = bg,
        border = BorderStroke(1.dp, borderColor),
        modifier = Modifier.clip(shape).clickable(onClick = onClick),
    ) {
        Text(
            text = name,
            style = MiuixTheme.textStyles.footnote1,
            color = textColor,
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
        )
    }
}
