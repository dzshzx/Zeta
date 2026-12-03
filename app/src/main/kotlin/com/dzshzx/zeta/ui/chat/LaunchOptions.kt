package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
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
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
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
    conversation: Conversation,
    open: Boolean,
    available: Boolean,
    onDismiss: () -> Unit,
) {
    val sandboxable = Harnesses.desc(conversation.harness).caps.sandbox
    LaunchDialog(
        open = open && available && conversation.canSwitchHarness,
        harness = conversation.harness,
        initialAgent = conversation.launchAgent,
        initialDirs = conversation.launchExtraDirs,
        initialSandbox = conversation.agySandbox,
        onDismiss = onDismiss,
        onSave = { agent, dirs, sandbox ->
            onDismiss()
            conversation.setLaunchOptions(agent, dirs, sandbox.takeIf { sandboxable })
        },
    )
}

/** 启动项弹窗：标题按工具 [harness]；终端沙箱开关只给有沙箱的工具，别的只说一句另有工具支持。 */
@Composable
internal fun LaunchDialog(
    open: Boolean,
    harness: String,
    initialAgent: String,
    initialDirs: List<String>,
    initialSandbox: Boolean,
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
            DialogTextField(
                value = dirsRaw,
                onValueChange = { dirsRaw = it },
                title = Strings.composerLaunchDirs(),
                hint = "/path/one\n/path/two",
                singleLine = false,
                minLines = 2,
                maxLines = 6,
            )
            if (!sandboxable)
                Text(
                    text =
                        Strings.composerLaunchSandboxNote(
                            Harnesses.ALL.filter { Harnesses.desc(it).caps.sandbox }
                                .joinToString(
                                    Strings.setupListSeparator(),
                                    transform = Harnesses::title,
                                ),
                        ),
                    style = MiuixTheme.textStyles.footnote1,
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                )
        }
    }
}
