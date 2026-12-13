package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.idleMinutes
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.setIdleMinutes
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.runConfig

internal fun idleLabel(minutes: Int): String =
    if (minutes == 0) Strings.settingsIdleNever() else NotifyRules.cooldownText(minutes)

/**
 * 设备页「闲置超时」：主机 [backend] 上没有客户端看着、又闲着（不在回答、不在等确认、没有后台任务）的 Claude Code 进程，
 * 过这么久由那台的托管进程结束，腾出内存；对话内容留着，下次发消息时接上。值存在那台主机上（docs/core.md「主机」的
 * system.settings），手机和电脑连同一台看到的是同一个，改了马上对已经在跑的进程生效。还没读到时灰着，副标题写「正在读取…」或设备的状态
 * （[hostProblem]）；设备用得了却读不出来（主机上的 Zeta 服务比这个旧、没应答）时换成出错行，写原因、行尾重试。
 */
@Composable
internal fun IdleEndPreference(backend: String, ready: Boolean, problem: String? = null) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val pushedMinutes = deviceSettings.coreIdleMinutes(backend)
    var minutes by remember(backend) { mutableStateOf(pushedMinutes) }
    var failure by remember(backend) { mutableStateOf<String?>(null) }
    var reloads by remember(backend) { mutableIntStateOf(0) }
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    LaunchedEffect(pushedMinutes) {
        if (pushedMinutes != null) {
            minutes = pushedMinutes
            failure = null
        }
    }
    LaunchedEffect(backend, ready, reloads, bridge) {
        if (!ready) {
            failure = null
            return@LaunchedEffect
        }
        runConfig(
            { (bridge ?: throw ServeError(Strings.coreNotConnected())).idleMinutes(backend) },
        ) { result ->
            result.getOrNull()?.let {
                minutes = it
                deviceSettings.applyLocalIdleMinutes(backend, it)
            }
            failure = result.exceptionOrNull()?.problem()
        }
    }
    val current = minutes
    val hostError = problem ?: hostProblem(deviceSettings, backend)?.text
    val error = failure
    if (current == null && hostError == null && error != null) {
        ErrorRow(
            Strings.settingsIdleLoadFailed(),
            summary = error,
            onRetry = {
                failure = null
                reloads++
            },
        )
        return
    }
    val base = deviceSettings.claudeLocal(backend).effectiveIdleChoices()
    val choices = base + listOfNotNull(current?.takeIf { it !in base })
    DropdownPreference(
        title = Strings.settingsIdleTimeout(),
        summary = if (current != null) null else hostError ?: Strings.commonReading(),
        startAction = {
            SettingsIcon(MiuixSymbolIcons.Timer, enabled = ready && current != null)
        },
        items = choices.map(::idleLabel),
        selectedIndex = choices.indexOf(current),
        unknownValue = "",
        enabled = ready && current != null,
        onSelectedIndexChange = { index ->
            val pick = choices[index]
            scope.runConfig(
                {
                    (bridge ?: throw ServeError(Strings.coreNotConnected())).setIdleMinutes(
                        backend,
                        pick,
                    )
                },
            ) { result ->
                result
                    .onSuccess {
                        minutes = it
                        deviceSettings.applyLocalIdleMinutes(backend, it)
                    }
                    .onFailure {
                        context.showToast(
                            Strings.settingsDefaultsChangeFailed(it.problem()),
                            long = true,
                        )
                    }
            }
        },
    )
}
