package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.time.Duration
import org.robolectric.Shadows.shadowOf

internal fun Conversation.core(change: (ConvState) -> ConvState) {
    val next = change(view.state)
    val given = next.background.extra
    val extra =
        if (given.isNotEmpty() && given != view.state.background.extra) given
        else next.tasks.filter { it.type != "local_workflow" }.map { it.id }
    val background = next.background.copy(extra = extra)
    mirror(view.copy(state = next.copy(background = background), connected = true))
}

internal fun Conversation.coreItems(items: List<ChatItem>) =
    mirror(view.copy(items = items, connected = true))

internal class TestDeviceHarness(
    val settings: Settings,
    val transport: InMemoryHubTransport,
    val deviceSettings: DeviceSettingsStore,
    val bridge: HubBridge,
) : AutoCloseable {
    fun flush(timeoutMs: Long = 10_000L) {
        bridge.flush(timeoutMs)
        shadowOf(Looper.getMainLooper()).idle()
    }

    override fun close() {
        bridge.close()
        transport.shutdown()
    }
}

internal fun testDeviceHarness(
    app: Application,
    transport: InMemoryHubTransport = InMemoryHubTransport(),
    onRenewBlank: () -> Unit = {},
    onStartNew: () -> Unit = {},
): TestDeviceHarness {
    val settings = Settings.of(app)
    lateinit var bridge: HubBridge
    val deviceSettings =
        DeviceSettingsStore(
            settings = settings,
            bridgeProvider = { bridge },
            onRenewBlank = onRenewBlank,
            onStartNew = onStartNew,
        )
    bridge = HubBridge(deviceSettings = deviceSettings) { transport }
    bridge.bindClient(transport)
    return TestDeviceHarness(settings, transport, deviceSettings, bridge)
}

internal fun testRuntime(
    app: Application,
    transport: InMemoryHubTransport = InMemoryHubTransport(),
    attachHubBridge: Boolean = true,
    syncInitialSnapshot: Boolean = true,
    startAndroidServices: Boolean = false,
    keyFactory: () -> SshKey = HubHost.zetaKey(app),
    keyStore: ImportedKeyStore = HubHost.importedKeys(app),
    hubProgram: () -> File = { File(app.cacheDir, "unused-zeta-hub") },
    turnEvents: TurnEvents? = null,
    phoneRegistry: PhoneRegistry? = null,
    focusCoordinator: FocusCoordinator = FocusCoordinator(),
    registerProcess: Boolean = false,
): ZetaRuntime =
    ZetaRuntime(
            context = app,
            keyFactory = keyFactory,
            keyStore = keyStore,
            attachHubBridge = attachHubBridge,
            startAndroidServices = startAndroidServices,
            transportOverride = if (attachHubBridge) transport else null,
            hubProgram = hubProgram,
            turnEventsOverride = turnEvents,
            phoneRegistryOverride = phoneRegistry,
            focusCoordinator = focusCoordinator,
        )
        .also { runtime ->
            if (registerProcess) ZetaRuntime.setForTest(runtime)
            if (attachHubBridge && syncInitialSnapshot) {
                runtime.bridge.start()
                runtime.bridge.flush()
                shadowOf(Looper.getMainLooper()).idle()
            }
        }

/**
 * Robolectric 测试里等后台线程投回主线程的结果（Handler.post、读会话、跑 helper）。测试线程就是主线程，排队的消息要测试自己执行， Thread.sleep 和
 * Compose 的 waitUntil 都不执行它们：结果晚于上一次执行就一直等不到。这里每轮先执行一遍主线程排队的消息再看 [condition]，[timeoutMs] 毫秒内等不到就失败。
 */
internal fun awaitMain(timeoutMs: Long = 20_000, condition: () -> Boolean) {
    val deadline = System.currentTimeMillis() + timeoutMs
    while (true) {
        shadowOf(Looper.getMainLooper()).idle()
        if (condition()) return
        if (System.currentTimeMillis() > deadline)
            throw AssertionError("等了 ${timeoutMs / 1000} 秒还没等到")
        Thread.sleep(10)
    }
}

internal fun awaitCore(timeoutMs: Long = 20_000, condition: () -> Boolean) {
    val deadline = System.currentTimeMillis() + timeoutMs
    while (true) {
        shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(150))
        if (condition()) return
        if (System.currentTimeMillis() > deadline)
            throw AssertionError("等了 ${timeoutMs / 1000} 秒还没等到")
        Thread.sleep(10)
    }
}

/**
 * 按 [pollMs] 毫秒间隔轮询 [condition]，最多等 [seconds] 秒；等到了返回 true。不执行主线程排队的消息，要等它们用 [awaitMain]。 默认的 60
 * 秒只防卡死：条件一成立就返回，不拿它量快慢，机器忙时也不会误判。
 */
internal fun waitUntil(seconds: Int = 60, pollMs: Long = 100L, condition: () -> Boolean): Boolean {
    val deadline = System.nanoTime() + seconds.toLong() * 1_000_000_000L
    while (true) {
        if (condition()) return true
        if (System.nanoTime() >= deadline) return false
        Thread.sleep(pollMs)
    }
}

internal fun joinThreadsNamed(name: String, seconds: Long = 30) {
    Thread.getAllStackTraces().keys.filter { it.name == name }.forEach { it.join(seconds * 1000) }
}
