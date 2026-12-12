package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.time.Duration
import org.robolectric.Shadows.shadowOf

/**
 * 摆出核心推来的样子：当前状态经 [change] 改过后照到对话上（[Conversation.mirror]，和真推送走同一条路，存储与提醒一样收到通知）。
 * 不连核心，只看界面、提醒这些怎么跟着变。后台任务除工作流外都当成要单独列出的；有任务已在执行树或工作板里时，自己给 [BackgroundStatus.extra]。
 */
internal fun Conversation.core(change: (ConvState) -> ConvState) {
    val next = change(view.state)
    val given = next.background.extra
    val extra =
        if (given.isNotEmpty() && given != view.state.background.extra) given
        else next.tasks.filter { it.type != "local_workflow" }.map { it.id }
    val background = next.background.copy(extra = extra)
    mirror(view.copy(state = next.copy(background = background), connected = true))
}

/** 摆出核心推来的条目。 */
internal fun Conversation.coreItems(items: List<ChatItem>) =
    mirror(view.copy(items = items, connected = true))

/**
 * 独立设备与设置模块测试夹具：仅装配 [Settings]、[DeviceSettingsStore]、[HubBridge] 与 [InMemoryHubTransport]，不挂载
 * Debian 与手机工具。
 */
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

/** 构造独立设备与设置模块测试环境（供设置页、主题、模型与设备管理单元测试使用）。 */
internal fun testDeviceHarness(
    app: Application,
    transport: InMemoryHubTransport = InMemoryHubTransport(),
    isLocalDebianReady: () -> Boolean = { true },
    onRenewBlank: () -> Unit = {},
    onStartNew: () -> Unit = {},
): TestDeviceHarness {
    val settings = Settings.of(app)
    lateinit var bridge: HubBridge
    val deviceSettings =
        DeviceSettingsStore(
            settings = settings,
            isLocalDebianReady = isLocalDebianReady,
            bridgeProvider = { bridge },
            onRenewBlank = onRenewBlank,
            onStartNew = onStartNew,
        )
    bridge = HubBridge(deviceSettings = deviceSettings) { transport }
    bridge.bindClient(transport)
    return TestDeviceHarness(settings, transport, deviceSettings, bridge)
}

/** 构造基于 [InMemoryHubTransport] 的测试用 [ZetaRuntime]，不拉起真实 `zeta-hub` 子进程。 */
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

/** 同 [awaitMain]，每轮另把主线程的时钟往前拨一点：核心推来的变化要攒一会儿（延后投递）才照到对话上。 */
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
 * 每 0.1 秒看一次 [condition]，最多等 [seconds] 秒；等到了返回 true。不执行主线程排队的消息，要等它们用 [awaitMain]。 默认的 60
 * 秒只防卡死：条件一成立就返回，不拿它量快慢，机器忙时也不会误判。
 */
internal fun waitUntil(seconds: Int = 60, condition: () -> Boolean): Boolean {
    repeat(seconds * 10) {
        if (condition()) return true
        Thread.sleep(100)
    }
    return false
}

/**
 * 等名叫 [name] 的线程都结束。被测代码在调用里同步决定要不要起这样一条线程、起了再去做事时，用它确认「什么也没发生」：调用返回后等这些线程收尾，
 * 再看有没有多出的请求或改动，不靠睡一段固定时长。
 */
internal fun joinThreadsNamed(name: String, seconds: Long = 30) {
    Thread.getAllStackTraces().keys.filter { it.name == name }.forEach { it.join(seconds * 1000) }
}
