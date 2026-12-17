package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Backends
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
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.runConfig
import kotlinx.coroutines.CoroutineScope
import top.yukonga.miuix.kmp.basic.BasicComponent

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
    val environment = LocalPlatform.current.environment
    val title = Harnesses.cliName(harness)
    val key = "$backend:$harness"
    val activeBridge = { requireCliBridge(bridge) }
    val runInstall = { activeBridge().installCli(backend, harness) }
    val runUpdate = { activeBridge().updateCli(backend, harness) }
    val onChanged = {
        deviceSettings.refreshModelChoices(backend, harness)
        if (backend == Backends.LOCAL) {
            environment.checkHealth()
            environment.refreshAccount()
        }
    }
    var busyAction by remember(key) { mutableStateOf<CliAction?>(null) }
    var actionNote by remember(key) { mutableStateOf<String?>(null) }
    val note = actionNote ?: read.failure
    val scope = rememberCoroutineScope()
    val notInstalled = read.loaded && read.version == null
    val canRetryLoad = ready && !read.loaded && read.failure != null && busyAction == null
    val usable = ready && read.loaded && busyAction == null
    val clickable = usable || canRetryLoad
    val reason = resolveCliUnusableReason(unusableReason, ready, deviceSettings, backend)
    BasicComponent(
        title = title,
        summary = cliRowSummary(reason, busyAction, note, notInstalled),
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
        enabled = clickable,
        onClick = {
            if (canRetryLoad) {
                actionNote = null
                read.retry()
                return@BasicComponent
            }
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

@Stable
internal class CliVersionRead {
    var version by mutableStateOf<String?>(null)
    var loaded by mutableStateOf(false)
    var failure by mutableStateOf<String?>(null)
    var reloadTick by mutableIntStateOf(0)
        private set

    fun retry() {
        failure = null
        reloadTick++
    }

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
    LaunchedEffect(backend, harness, ready, bridge, read.reloadTick) {
        if (!ready) return@LaunchedEffect
        read.failure = null
        runConfig({ requireCliBridge(bridge).cliVersion(backend, harness) }) { result ->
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

private fun cliVersionLabel(reading: Boolean, loaded: Boolean, version: String?): String? =
    when {
        loaded -> version ?: Strings.commonNotInstalled()
        reading -> Strings.commonReading()
        else -> null
    }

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
