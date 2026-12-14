package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.hostCpu
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val HOST_CPU_POLL_MS = 5_000L

private val DIGIT_SIZE = 14.dp

private val DIGIT_RAISE = (-0.45).dp

/**
 * 主机 [backend]（手机本机的 Debian 或远程主机）整机的 CPU 使用率：[active]（对话里有了消息）且聊天页看得见（生命周期至少 STARTED）时 每
 * [HOST_CPU_POLL_MS] 问一次那台主机上的核心（[hostCpu]），别的时候不问。还没问到、问不成、不问时为 null。 交出去的是 State：只在读它的按钮和说明里重组。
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

@Composable
fun HostCpuButton(cpu: () -> HostCpu?, onClick: () -> Unit) {
    val percent = cpu()?.percent ?: return
    BarButton(description = Strings.chatDeviceLoadCpu(percent), onClick = onClick) {
        Box(Modifier.size(IconButtonSize.Medium.icon), contentAlignment = Alignment.Center) {
            Text(
                modifier = Modifier.offset(y = DIGIT_RAISE),
                text = percent.coerceAtMost(99).toString(),
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = with(LocalDensity.current) { DIGIT_SIZE.toSp() },
                        fontWeight = ZetaFontWeight.Action,
                        letterSpacing = 0.sp,
                    ),
                color = LocalContentColor.current,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
fun HostCpuDialog(
    visible: Boolean,
    host: String,
    cpu: () -> HostCpu?,
    onDismissRequest: () -> Unit,
) {
    val reading = cpu()
    val percent = reading?.percent
    val text =
        when {
            reading == null -> Strings.chatCpuNotRead()
            percent == null -> Strings.chatCpuNoAccess()
            else -> Strings.chatCpuUsage(percent, reading.cores)
        }
    NoticeDialog(
        show = visible,
        title = Strings.chatDeviceLoad(),
        summary = Strings.chatCpuExplain(host, text, (HOST_CPU_POLL_MS / 1000).toInt()),
        onDismissRequest = onDismissRequest,
    )
}
