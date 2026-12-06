package com.dzshzx.zeta.core.diag

import android.app.Application
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.ssh.SshBridge
import java.util.Locale
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonObject

/**
 * 量每条核心 RPC 从发出到收齐结果要多久：手机本机的 Debian 和设置里的每台远程主机统一经 Go 中枢调用 `system.cpu`（[callCore]）。
 * 几条路轮流跑，网络时好时坏不会只落在一条上。每条路先跑一次预热（还没连上的这时连上），再复用常驻连接跑 warm 次（每轮记录 `warm` 与 `plain` 两组）；
 * 远程的再每次经中枢断开连接（[SshBridge.dropAll]）、跑 cold 次（每次重新握手）。跑完关掉连接。
 *
 * 结果写进 logcat（标签 [TAG]）：每次一行 `sample <连法> <warmup|warm|plain|cold> <毫秒> <退出码>`（连法是
 * local、debian、direct）， 用不了的路一行 `skip`，最后一行 `done`。tools/phone-probes/remote-latency.sh 发起并收集。
 * 只在测试版的 manifest 里登记（app/src/debug），不导出，只有 root、system 发得进来： am broadcast -n
 * com.dzshzx.zeta.dev/com.dzshzx.zeta.core.diag.LatencyBench [--ei warm 20] [--ei cold 5]
 */
class LatencyBench : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val runtime = ZetaRuntime.get(context.applicationContext as Application)
        val warm = intent.getIntExtra("warm", 20)
        val cold = intent.getIntExtra("cold", 5)
        thread(name = "zeta-latency-bench", isDaemon = true) {
            runCatching {
                bench(runtime.deviceSettings, runtime.host.hubBridge, runtime.host.ssh, warm, cold)
            }
                .onFailure { Log.e(TAG, "出错", it) }
            Log.i(TAG, "done")
        }
    }

    private fun bench(
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        ssh: SshBridge,
        warm: Int,
        cold: Int,
    ) {
        bridge?.sessions?.ensureSynced()
        // 刚启动时手机的 Debian 与中枢设备清单可能还在初始化
        val deadline = System.nanoTime() + 30_000_000_000L
        while (bridge != null && !deviceSettings.devicesSynced && System.nanoTime() < deadline) {
            Thread.sleep(100)
        }
        val backends = listOf(Backends.LOCAL) + deviceSettings.remoteHosts.map { it.id }
        while (backends.any { !deviceSettings.usable(it) } && System.nanoTime() < deadline) {
            Thread.sleep(500)
        }
        val ready = backends.filter { deviceSettings.usable(it) }
        backends
            .filterNot { it in ready }
            .forEach {
                Log.w(TAG, "skip ${via(deviceSettings, it)} ${deviceSettings.unavailable(it)}")
            }
        ready.forEach { sample(deviceSettings, bridge, it, "warmup") }
        repeat(warm) {
            ready.forEach {
                sample(deviceSettings, bridge, it, "warm")
                sample(deviceSettings, bridge, it, "plain")
            }
        }
        val remote = ready.filter { it != Backends.LOCAL }
        repeat(cold) {
            remote.forEach {
                drop(deviceSettings, ssh, it)
                sample(deviceSettings, bridge, it, "cold")
            }
        }
        remote.forEach { drop(deviceSettings, ssh, it) }
    }

    private fun sample(
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        backend: String,
        kind: String,
    ) {
        val start = System.nanoTime()
        val (exitCode, stderr) =
            runCatching {
                requireNotNull(bridge) { "hub bridge unavailable" }
                    .callCore(backend, "system.cpu", JsonObject(emptyMap()), 30_000L)
                0 to ""
            }
                .getOrElse { 1 to (it.message ?: it.javaClass.simpleName) }
        val ms = (System.nanoTime() - start) / 1_000_000.0
        Log.i(
            TAG,
            "sample ${via(deviceSettings, backend)} $kind ${String.format(Locale.ROOT, "%.1f", ms)} $exitCode",
        )
        if (exitCode != 0)
            Log.w(
                TAG,
                "stderr ${via(deviceSettings, backend)} ${DiagEvents.tail(stderr, lines = 2)}",
            )
    }

    /** 关掉到 [backend] 的连接（中枢 `drop_all` 会一并断开直连 SSH 与经 Debian 的主连接），下一条请求重新握手。 */
    private fun drop(deviceSettings: DeviceSettingsStore, ssh: SshBridge, backend: String) {
        if (deviceSettings.remoteHost(backend) == null) return
        ssh.dropAll()
    }

    private fun via(deviceSettings: DeviceSettingsStore, backend: String): String =
        deviceSettings.remoteHost(backend)?.via?.key ?: "local"

    companion object {
        const val TAG = "ZetaLatency"
    }
}
