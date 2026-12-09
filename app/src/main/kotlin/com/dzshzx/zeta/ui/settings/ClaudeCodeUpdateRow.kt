package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.cliActionNote
import com.dzshzx.zeta.core.cliVersion
import com.dzshzx.zeta.core.conv.ClaudeUpdate
import com.dzshzx.zeta.core.installCli
import com.dzshzx.zeta.core.updateCli
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.runConfig
import kotlinx.coroutines.CoroutineScope
import top.yukonga.miuix.kmp.basic.BasicComponent

/**
 * 远程主机页上命令行工具 [harness] 的一行（标题是工具描述里的全名）：右边是那台主机上的版本，未安装时点按通过官方脚本安装，已安装时点按跑更新 （docs/core.md「主机」的
 * system.claude*、system.agy*）。已经在跑的对话不受影响，之后起的用新版本。手机本机的在设置 › 手机 › Linux 环境里。[read] 是设备页读好的
 * 那份版本，装好、更新后写回它，设备页的工具行跟着变。
 */
@Composable
internal fun CliUpdateRow(
    backend: String,
    harness: String,
    ready: Boolean,
    read: CliVersionRead,
    unusableReason: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val title = Harnesses.cliName(harness)
    val key = "$backend:$harness"
    val activeBridge = { requireCliBridge(bridge) }
    val runInstall = { activeBridge().installCli(backend, harness) }
    val runUpdate = { activeBridge().updateCli(backend, harness) }
    val onChanged = { deviceSettings.refreshModelChoices(backend, harness) }
    var busyAction by remember(key) { mutableStateOf<CliAction?>(null) }
    var actionNote by remember(key) { mutableStateOf<String?>(null) }
    val note = actionNote ?: read.failure
    val scope = rememberCoroutineScope()
    val notInstalled = read.loaded && read.version == null
    val usable = ready && read.loaded && busyAction == null
    val reason = resolveCliUnusableReason(unusableReason, ready, deviceSettings, backend)
    BasicComponent(
        title = title,
        summary = cliRowSummary(reason, busyAction, note, notInstalled),
        startAction = { SettingsIcon(MiuixSymbolIcons.Update, enabled = usable) },
        endActions = {
            cliVersionLabel(
                    reading = ready && !read.loaded && note == null,
                    read.loaded,
                    read.version,
                )
                ?.let {
                    PreferenceValue(it, enabled = usable)
                }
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
                onVersion = { read.version = it },
                onChanged = onChanged,
            ) { newNote ->
                busyAction = null
                actionNote = newNote
            }
        },
    )
}

private fun requireCliBridge(bridge: com.dzshzx.zeta.core.hub.HubBridge?) =
    bridge ?: throw ServeError(Strings.coreNotConnected())

/** 那台上命令行工具的版本读数：[version] 为 null 且 [loaded] 时是没装；读不出来时 [failure] 是给人看的原因。 */
@Stable
internal class CliVersionRead {
    var version by mutableStateOf<String?>(null)
    var loaded by mutableStateOf(false)
    var failure by mutableStateOf<String?>(null)

    /** 一行里写的版本：版本号、「未安装」、读不出来的原因，没读完时「正在读取…」。 */
    val label: String
        get() =
            failure
                ?: if (loaded) version ?: Strings.commonNotInstalled() else Strings.commonReading()
}

/** 主机 [backend] 上 [harness] 的版本（`system.<工具名>`）：[ready] 时读一次，换主机或工具重读。设备页的工具行和工具子页的版本行共用。 */
@Composable
internal fun rememberCliVersion(backend: String, harness: String, ready: Boolean): CliVersionRead {
    val bridge = LocalHubBridge.current
    val read = remember(backend, harness) { CliVersionRead() }
    LaunchedEffect(backend, harness, ready, bridge) {
        if (!ready) return@LaunchedEffect
        runConfig({ requireCliBridge(bridge).cliVersion(backend, harness) }) { result ->
            // 重读时整份换掉：上次没读成的原因、上次读到的版本都不留
            read.version = result.getOrNull()
            read.failure =
                result.exceptionOrNull()?.let {
                    Strings.settingsClaudeUpdateVersionFailed(it.problem())
                }
            read.loaded = result.isSuccess
        }
    }
    return read
}

private fun resolveCliUnusableReason(
    unusableReason: String?,
    ready: Boolean,
    deviceSettings: com.dzshzx.zeta.core.DeviceSettingsStore,
    backend: String,
): String? = unusableReason ?: if (ready) null else hostProblem(deviceSettings, backend)?.text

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
                onDone(cliActionNote(it, harness))
            }
            .onFailure { onDone(cliActionError(action, it)) }
    }
}

private fun cliActionError(action: CliAction, error: Throwable): String =
    if (action == CliAction.INSTALL) Strings.settingsClaudeInstallFailed(error.problem())
    else Strings.settingsClaudeUpdateFailed(error.problem())

/** 右边的版本：读到了写版本或未安装，正在读写「正在读取…」；主机没就绪、读取失败（说明里写了原因）时不写。 */
private fun cliVersionLabel(reading: Boolean, loaded: Boolean, version: String?): String? =
    when {
        loaded -> version ?: Strings.commonNotInstalled()
        reading -> Strings.commonReading()
        else -> null
    }

/** 一行的说明：主机用不了时说为什么（和同组别的行一样，如「已断开」），否则是正在做的、上一次的结果或点按会做什么。 */
private fun cliRowSummary(
    problem: String?,
    action: CliAction?,
    note: String?,
    notInstalled: Boolean,
): String =
    when {
        problem != null -> problem
        action == CliAction.INSTALL -> Strings.settingsClaudeInstallInstalling()
        action == CliAction.UPDATE -> Strings.settingsClaudeUpdateUpdating()
        note != null -> note
        notInstalled -> Strings.settingsClaudeInstallHint()
        else -> Strings.settingsClaudeUpdateHint()
    }
