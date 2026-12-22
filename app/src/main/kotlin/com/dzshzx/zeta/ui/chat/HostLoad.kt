package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.hostCpu
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.statusColor
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.LinearProgressIndicator
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal const val HOST_CPU_POLL_MS = 5_000L

/**
 * 远程主机 [backend] 整机的 CPU 使用率：仅在 [active]（用量面板展开）且生命周期至少 STARTED 时 每 [HOST_CPU_POLL_MS]
 * 按需问一次那台主机上的核心（[hostCpu]），面板收起或页面退后台即刻停止轮询、零后台请求。 还没问到、问不成或不问时为 null。交出去的是 State：只在读它的区块里重组。
 */
@Composable
fun rememberHostCpu(backend: String, active: Boolean): State<HostCpu?> {
    val bridge = LocalHubBridge.current
    val cpu = remember(backend) { mutableStateOf<HostCpu?>(null) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(bridge, backend, lifecycle, active) {
        if (!active || bridge == null) {
            cpu.value = null
            return@LaunchedEffect
        }
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                cpu.value = withContext(Dispatchers.IO) { bridge.hostCpu(backend) }
                delay(HOST_CPU_POLL_MS)
            }
        }
    }
    return cpu
}

internal fun cpuLoadTone(percent: Int): StatusTone =
    when {
        percent >= 90 -> StatusTone.Error
        percent >= 70 -> StatusTone.Warning
        else -> StatusTone.Success
    }

/** 用量面板顶部的「设备负载」实时区块：随面板展开按需轮询远程主机 CPU 使用率。 */
@Composable
internal fun HostCpuSection(host: String, cpu: HostCpu?) {
    UsageSectionHeader(
        title = Strings.chatDeviceLoad(),
        value = host.ifEmpty { null },
        valueColor = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
    val percent = cpu?.percent
    if (percent != null) {
        val colors = MiuixTheme.colorScheme
        val fraction = (percent / 100f).coerceIn(0f, 1f)
        LinearProgressIndicator(
            progress = { fraction },
            modifier =
                Modifier.semantics {
                    progressBarRangeInfo = ProgressBarRangeInfo(fraction, 0f..1f)
                },
            colors =
                ProgressIndicatorDefaults.progressIndicatorColors(
                    foregroundColor = statusColor(cpuLoadTone(percent)),
                    backgroundColor =
                        colors.onBackground.copy(alpha = if (colors.isDark) 0.12f else 0.07f),
                ),
            height = 6.dp,
        )
        Spacer(Modifier.height(8.dp))
        SmallNote(
            Strings.chatCpuUsage(percent, cpu.cores) +
                "\n" +
                Strings.chatCpuRefreshNote((HOST_CPU_POLL_MS / 1000).toInt()),
        )
    } else {
        val reading = if (cpu == null) Strings.chatCpuNotRead() else Strings.chatCpuNoAccess()
        SmallNote(reading)
    }
}
