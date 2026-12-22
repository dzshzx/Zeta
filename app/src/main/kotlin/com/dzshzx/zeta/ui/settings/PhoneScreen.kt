package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.PhoneKeepAliveController
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import kotlin.concurrent.thread
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
internal fun PhoneScreen(
    onBack: () -> Unit,
    onOpenHost: ((String) -> Unit)? = null,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val context = LocalContext.current
    val keepAlive = remember { ZetaRuntime.ifCreated()?.keepAlive }
    var connected by remember { mutableStateOf(AccessibilityGuard.connected) }
    var tempRemainingMin by remember { mutableStateOf(remainingMinutes(keepAlive)) }
    var tempSelectedDurationMs by remember { mutableStateOf(keepAlive?.temporaryDurationMs ?: 0L) }
    var working by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    var autoRestore by remember { mutableStateOf(AccessibilityGuard.autoRestore(context)) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(lifecycle, keepAlive) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                connected = AccessibilityGuard.connected
                tempRemainingMin = remainingMinutes(keepAlive)
                tempSelectedDurationMs = keepAlive?.temporaryDurationMs ?: 0L
                delay(700)
            }
        }
    }
    MiuixPage(title = Strings.settingsTitlePhone(), onBack = onBack) {
        item(key = "phone") {
            PreferenceGroup(
                footer = Strings.settingsPhoneFooter(),
            ) {
                item {
                    SwitchPreference(
                        checked = settings.phoneTools,
                        onCheckedChange = { settings.phoneTools = it },
                        title = Strings.settingsPhoneTools(),
                        summary = Strings.settingsPhoneToolsSummary(),
                    )
                }
                item {
                    SwitchPreference(
                        checked = settings.agentDisplay,
                        onCheckedChange = { settings.agentDisplay = it },
                        title = Strings.settingsPhoneAgentDisplay(),
                        summary = Strings.settingsPhoneAgentDisplaySummary(),
                    )
                }
            }
        }
        item(key = "phone-keep-alive") {
            val tempValue =
                if (tempRemainingMin > 0) {
                    Strings.settingsPhoneKeepAliveTempRemaining(tempRemainingMin)
                } else {
                    Strings.settingsPhoneKeepAliveTempOff()
                }
            fun selectTemporary(durationMs: Long) {
                keepAlive?.enableTemporary(durationMs)
                tempRemainingMin = remainingMinutes(keepAlive)
                tempSelectedDurationMs = keepAlive?.temporaryDurationMs ?: 0L
            }
            val tempEntries =
                listOf(
                    MenuEntry(
                        listOf(
                            MenuItem(
                                Strings.settingsPhoneKeepAliveTempOff(),
                                selected = tempSelectedDurationMs == 0L,
                                onClick = { selectTemporary(0L) },
                            ),
                            MenuItem(
                                Strings.settingsPhoneKeepAliveTemp30m(),
                                selected =
                                    tempSelectedDurationMs ==
                                        PhoneKeepAliveController.TEMP_30_MIN_MS,
                                onClick = {
                                    selectTemporary(PhoneKeepAliveController.TEMP_30_MIN_MS)
                                },
                            ),
                            MenuItem(
                                Strings.settingsPhoneKeepAliveTemp2h(),
                                selected =
                                    tempSelectedDurationMs ==
                                        PhoneKeepAliveController.TEMP_2_HOUR_MS,
                                onClick = {
                                    selectTemporary(PhoneKeepAliveController.TEMP_2_HOUR_MS)
                                },
                            ),
                        ),
                    ),
                )
            PreferenceGroup(
                title = Strings.settingsPhoneKeepAliveGroup(),
                footer = Strings.settingsPhoneKeepAliveFooter(),
            ) {
                item {
                    SwitchPreference(
                        checked = settings.phoneKeepAliveCharging,
                        onCheckedChange = { settings.phoneKeepAliveCharging = it },
                        enabled = settings.phoneTools,
                        title = Strings.settingsPhoneKeepAliveCharging(),
                        summary = Strings.settingsPhoneKeepAliveChargingSummary(),
                    )
                }
                item {
                    SwitchPreference(
                        checked = settings.phoneKeepAliveWifi,
                        onCheckedChange = { settings.phoneKeepAliveWifi = it },
                        enabled = settings.phoneTools,
                        title = Strings.settingsPhoneKeepAliveWifi(),
                        summary = Strings.settingsPhoneKeepAliveWifiSummary(),
                    )
                }
                item {
                    DropdownPreference(
                        title = Strings.settingsPhoneKeepAliveTemp(),
                        value = tempValue,
                        entries = tempEntries,
                        enabled = settings.phoneTools && keepAlive != null,
                    )
                }
            }
        }
        item(key = "phone-mcp-hosts") {
            PhoneMcpHostsGroup(
                backends = deviceSettings.backends,
                nameOf = deviceSettings::backendName,
                summaryOf = { backend ->
                    deviceSettings
                        .remoteHost(backend)
                        ?.let {
                            RemoteHosts.displayTarget(it.target)
                        }
                        .orEmpty()
                },
                onOpenHost = onOpenHost,
            )
        }
        // Zeta 只在 Claude 调用手机工具时才用到无障碍服务，要用而没连上时经 root 自动打开（AccessibilityGuard.enable），
        // 在这里关掉的也一样。「被系统关掉后自动打开」是另一回事（AccessibilityGuard）：Zeta 被强行停止等情况下系统会停用它，
        // Zeta 启动、对话开始用手机工具、系统设置变化时检查，被关了就只把 Zeta 这一项加回启用列表，别的服务原样保留；
        // 没有 root 时只发通知提醒。在这里关掉的，守护不会加回
        item(key = "accessibility") {
            PreferenceGroup(
                title = Strings.settingsPermAccessibility(),
                footer = Strings.settingsPhoneA11yFooter(),
            ) {
                item {
                    ValueRow(
                        Strings.settingsPhoneStatus(),
                        accessibilityState(connected, working, failed),
                    )
                }
                if (connected) {
                    item {
                        ActionRow(
                            title = Strings.settingsPhoneA11yTurnOff(),
                            onClick = {
                                thread(isDaemon = true) {
                                    AccessibilityGuard.remove(context.applicationContext, "手机操作页")
                                }
                            },
                        )
                    }
                } else {
                    item {
                        ActionRow(
                            title = Strings.settingsPhoneA11yTurnOn(),
                            summary = Strings.settingsPhoneA11yTurnOnSummary(),
                            enabled = !working,
                            onClick = {
                                working = true
                                failed = false
                                thread(isDaemon = true) {
                                    val ok =
                                        AccessibilityGuard.enable(
                                            context.applicationContext,
                                            "手机操作页",
                                        )
                                    failed = !ok
                                    working = false
                                }
                            },
                        )
                    }
                }
                item {
                    SwitchPreference(
                        checked = autoRestore,
                        onCheckedChange = {
                            autoRestore = it
                            AccessibilityGuard.setAutoRestore(context.applicationContext, it)
                        },
                        title = Strings.settingsPhoneAutoRestore(),
                    )
                }
                if (!connected) {
                    item {
                        ArrowPreference(
                            title = Strings.settingsPhoneOpenSystem(),
                            onClick = {
                                openPermissionSettings(context, PermissionId.Accessibility)
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun PhoneMcpHostsGroup(
    backends: List<String>,
    nameOf: (String) -> String,
    summaryOf: (String) -> String,
    onOpenHost: ((String) -> Unit)?,
) {
    PreferenceGroup(
        title = Strings.settingsPhoneMcpGroup(),
        footer = Strings.settingsPhoneMcpFooter(),
    ) {
        backends.forEach { backend ->
            item(key = "host-$backend") {
                if (onOpenHost != null) {
                    ArrowPreference(
                        title = nameOf(backend),
                        summary = summaryOf(backend),
                        onClick = { onOpenHost(backend) },
                    )
                } else {
                    BasicComponent(
                        title = nameOf(backend),
                        summary = summaryOf(backend),
                    )
                }
            }
        }
    }
}

private fun remainingMinutes(controller: PhoneKeepAliveController?): Int {
    val ms = controller?.temporaryRemainingMs() ?: 0L
    return if (ms > 0L) ((ms + 59_999L) / 60_000L).toInt().coerceAtLeast(1) else 0
}

private fun accessibilityState(connected: Boolean, working: Boolean, failed: Boolean): String =
    when {
        connected -> Strings.settingsPermConnected()
        working -> Strings.settingsPhoneTurningOn()
        failed -> Strings.settingsPhoneTurnOnFailed()
        else -> Strings.commonNotEnabled()
    }
