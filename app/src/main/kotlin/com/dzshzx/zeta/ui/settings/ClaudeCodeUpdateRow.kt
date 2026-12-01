package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.agyVersion
import com.dzshzx.zeta.core.claudeVersion
import com.dzshzx.zeta.core.conv.ClaudeUpdate
import com.dzshzx.zeta.core.installAgy
import com.dzshzx.zeta.core.installClaude
import com.dzshzx.zeta.core.updateAgy
import com.dzshzx.zeta.core.updateClaude
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.runConfig
import kotlinx.coroutines.CoroutineScope
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.extended.Update

/**
 * 远程主机页「Claude Code」：右边是那台主机上的版本，未安装时点按通过官方脚本安装，已安装时点按跑 claude update （docs/core.md「主机」的
 * system.claude*）。已经在跑的对话不受影响，之后起的用新版本。手机本机的在设置 › 手机 › Linux 环境里。
 */
@Composable
internal fun ClaudeCodeUpdateRow(hub: ConversationHub, backend: String, ready: Boolean) {
    CliUpdateRow(
        title = "Claude Code",
        key = "$backend:claude",
        harness = Harnesses.CLAUDE,
        ready = ready,
        loadVersion = { hub.claudeVersion(backend) },
        runInstall = { hub.installClaude(backend) },
        runUpdate = { hub.updateClaude(backend) },
        onChanged = { hub.refreshModelChoices(backend, Harnesses.CLAUDE) },
    )
}

/** 主机页「Antigravity CLI」：右边是那台主机上的版本，未安装时一键安装，已安装时一键更新（system.agy*）。 */
@Composable
internal fun AgyUpdateRow(hub: ConversationHub, backend: String, ready: Boolean) {
    CliUpdateRow(
        title = "Antigravity CLI",
        key = "$backend:agy",
        harness = Harnesses.AGY,
        ready = ready,
        loadVersion = { hub.agyVersion(backend) },
        runInstall = { hub.installAgy(backend) },
        runUpdate = { hub.updateAgy(backend) },
        onChanged = { hub.refreshModelChoices(backend, Harnesses.AGY) },
    )
}

@Composable
private fun CliUpdateRow(
    title: String,
    key: String,
    harness: String,
    ready: Boolean,
    loadVersion: () -> String?,
    runInstall: () -> ClaudeUpdate,
    runUpdate: () -> ClaudeUpdate,
    onChanged: () -> Unit,
) {
    var version by remember(key) { mutableStateOf<String?>(null) }
    var loaded by remember(key) { mutableStateOf(false) }
    var busyAction by remember(key) { mutableStateOf<CliAction?>(null) }
    var note by remember(key) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(key, ready) {
        if (ready) {
            scope.runConfig(loadVersion) { result ->
                result
                    .onSuccess { version = it }
                    .onFailure { note = Strings.settingsClaudeUpdateVersionFailed(it.problem()) }
                loaded = result.isSuccess
            }
        }
    }
    val notInstalled = loaded && version == null
    val usable = ready && loaded && busyAction == null
    BasicComponent(
        title = title,
        summary = cliRowSummary(busyAction, note, notInstalled),
        startAction = { SettingsIcon(MiuixIcons.Update, enabled = usable) },
        endActions = {
            PreferenceValue(cliVersionLabel(loaded, version), clickable = usable)
        },
        enabled = usable,
        onClick = {
            if (!usable) return@BasicComponent
            val action = if (notInstalled) CliAction.INSTALL else CliAction.UPDATE
            busyAction = action
            runCliAction(
                scope = scope,
                action = action,
                harness = harness,
                task = if (action == CliAction.INSTALL) runInstall else runUpdate,
                onVersion = { version = it },
                onChanged = onChanged,
            ) { newNote ->
                busyAction = null
                note = newNote
            }
        },
    )
}

private enum class CliAction {
    INSTALL,
    UPDATE,
}

private fun runCliAction(
    scope: CoroutineScope,
    action: CliAction,
    harness: String,
    task: () -> ClaudeUpdate,
    onVersion: (String?) -> Unit,
    onChanged: () -> Unit,
    onDone: (String) -> Unit,
) {
    scope.runConfig(task) { result ->
        result
            .onSuccess {
                onVersion(it.version)
                if (it.ok && it.version != null) onChanged()
                onDone(cliActionNote(action, it, harness))
            }
            .onFailure { onDone(cliActionError(action, it)) }
    }
}

private fun cliActionNote(action: CliAction, update: ClaudeUpdate, harness: String): String =
    if (action == CliAction.INSTALL) installNote(update, harness) else updateNote(update, harness)

private fun cliActionError(action: CliAction, error: Throwable): String =
    if (action == CliAction.INSTALL) Strings.settingsClaudeInstallFailed(error.problem())
    else Strings.settingsClaudeUpdateFailed(error.problem())

private fun cliVersionLabel(loaded: Boolean, version: String?): String =
    if (!loaded) "…" else version ?: Strings.commonNotInstalled()

private fun cliRowSummary(action: CliAction?, note: String?, notInstalled: Boolean): String =
    when {
        action == CliAction.INSTALL -> Strings.settingsClaudeInstallInstalling()
        action == CliAction.UPDATE -> Strings.settingsClaudeUpdateUpdating()
        note != null -> note
        notInstalled -> Strings.settingsClaudeInstallHint()
        else -> Strings.settingsClaudeUpdateHint()
    }

/** 安装完的一句话：成了说新版本，没成说输出里的最后一行。 */
internal fun installNote(u: ClaudeUpdate, harness: String = Harnesses.CLAUDE): String {
    val after = u.version
    val fallbackError =
        if (Harnesses.normalize(harness) == Harnesses.AGY) Strings.settingsAgyInstallError()
        else Strings.settingsClaudeInstallError()
    return if (!u.ok || after == null) {
        Strings.settingsClaudeInstallFailed(
            u.output.lines().lastOrNull { it.isNotBlank() } ?: fallbackError,
        )
    } else {
        Strings.settingsClaudeInstalled(after)
    }
}

/** 更新完的一句话：成了说新旧版本，没成说输出里的最后一行。 */
internal fun updateNote(u: ClaudeUpdate, harness: String = Harnesses.CLAUDE): String {
    val after = u.version
    val fallbackError =
        if (Harnesses.normalize(harness) == Harnesses.AGY) Strings.settingsAgyUpdateError()
        else Strings.settingsClaudeUpdateError()
    return when {
        !u.ok ->
            Strings.settingsClaudeUpdateFailed(
                u.output.lines().lastOrNull { it.isNotBlank() } ?: fallbackError,
            )
        after != null && after != u.before ->
            Strings.settingsClaudeUpdateUpdated(u.before ?: Strings.commonNotInstalled(), after)
        else -> Strings.updateUpToDate()
    }
}
