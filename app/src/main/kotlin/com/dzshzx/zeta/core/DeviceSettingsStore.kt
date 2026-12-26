package com.dzshzx.zeta.core

import androidx.annotation.VisibleForTesting
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.harness.HarnessConfigCore
import com.dzshzx.zeta.core.harness.HarnessDefaults
import com.dzshzx.zeta.core.hub.AddedHost
import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubDeviceDefaults
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubHarnessLocal
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.HubPrefs
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.hub.RemoteDirPickerSnapshot
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlin.concurrent.thread
import kotlin.coroutines.resume
import kotlin.reflect.KMutableProperty1
import kotlinx.coroutines.suspendCancellableCoroutine

/** 等设备清单最多等多久：中枢起来通常一两秒，卡住时不能一直攥着唤醒锁。 */
private const val DEVICES_SYNC_TIMEOUT_MS = 20_000L

/** 强类型备份导入同步载荷：用于在备份写盘完成后一次性同步内存缓存并推进对应域写代次。 */
data class HubImportedSettings(
    val darkSet: Boolean = false,
    val dark: Boolean? = null,
    val autoLoadRemoteImages: Boolean? = null,
    val wrapLines: Boolean? = null,
    val busySendMode: String? = null,
    val pinnedSessions: Set<String>? = null,
) {
    val hasPrefsChanges: Boolean
        get() = darkSet || autoLoadRemoteImages != null || wrapLines != null || busySendMode != null
}

internal data class DeviceHarnessKey(val backend: String, val harness: String)

/** 单主机整机核心配置写请求在途句柄：在途期间暂存 `state.devices` 推送避免旧值覆盖缓存，结束时成对释放计数。 */
internal class CoreSettingsWriteHandle
internal constructor(
    private val onSuccess: (HubDeviceCoreSettings) -> Unit,
    private val onFinish: () -> Unit,
) {
    private val finished = AtomicBoolean(false)

    fun applySuccess(settings: HubDeviceCoreSettings) {
        if (!finished.compareAndSet(false, true)) return
        onSuccess(settings)
    }

    fun finish() {
        if (!finished.compareAndSet(false, true)) return
        onFinish()
    }
}

/** 统一单一写代次防旧器：按域键（偏好、单设备本地工具选项、设备工具模型状态）维护单调递增写代次，避免晚到的异步读取结果覆盖最新修改。 */
internal class SettingsWriteGenerations {
    private val gens = ConcurrentHashMap<String, AtomicLong>()

    fun current(domain: String): Long = gens[domain]?.get() ?: 0L

    fun advance(domain: String): Long =
        gens.computeIfAbsent(domain) { AtomicLong(0L) }.incrementAndGet()

    fun isCurrent(domain: String, expected: Long): Boolean = current(domain) == expected

    fun removePrefix(prefix: String) {
        gens.keys.removeIf { it.startsWith(prefix) }
    }

    companion object {
        const val PREFS = "prefs"

        fun localHarness(backend: String): String = "harness_local:$backend"

        fun defaultHarness(backend: String): String = "default_harness:$backend"

        fun idle(backend: String): String = "idle:$backend"

        fun coreSettings(backend: String): String = "core_settings:$backend"

        fun model(backend: String, harness: String): String =
            "model:$backend:${Harnesses.resolveOrDefault(harness)}"
    }
}

/**
 * 设备与设置缓存深度模块：统一管理远程主机清单、侧栏选中设备、中枢偏好、各设备本地工具选项、 模型清单与新对话默认值，并以 [SettingsWriteGenerations]
 * 单一写代次保护所有异步回写不覆盖最新修改。
 */
class DeviceSettingsStore
internal constructor(
    private val settings: Settings,
    private val bridgeProvider: () -> HubBridge? = { null },
    private val configCoreProvider: (backend: String, harness: String) -> HarnessConfigCore =
        { backend, harness ->
            HarnessConfigCore(Harnesses.require(harness)) { method, params, timeoutMs ->
                val active = bridgeProvider() ?: throw ServeError(Strings.coreNotConnected())
                active.callCore(backend, method, params, timeoutMs)
            }
        },
    private val onDisconnectHost: (RemoteHost) -> Unit = {},
    private val onReconnectHost: (String) -> Unit = {},
    private val onCleanupRemovedHosts: (Set<String>) -> Unit = {},
    private val onRenewBlank: () -> Unit = {},
    private val onStartNew: () -> Unit = {},
    private val onSelectCurrentBackendIfUnusable: (String) -> Unit = {},
    private val onCurrentBackend: () -> String = { "" },
    private val onRelistBackend: (String) -> Unit = {},
    private val onListAllSessions: () -> Unit = {},
    private val onApplyImportedSessionState: (pins: Set<String>?) -> Unit = {},
    private val onDirectStartedQuery: () -> Boolean = { false },
    private val onDeleteImportedKeyFromStore: (String) -> Unit = {},
    private val onCoreSettingsChanged: (String, HubDeviceCoreSettings) -> Unit = { _, _ -> },
) {
    private val main = MainHandler()

    internal val writeGens = SettingsWriteGenerations()

    /** 中枢设备清单是否已同步过至少一次全量/设备快照（可观察，供聊天页等待首帧设备态后再开空白对话）。 */
    var devicesSynced by mutableStateOf(false)
        internal set

    private val syncWaiters = LinkedHashSet<Runnable>()

    /**
     * 设备清单到了再跑 [task]：已经有清单时当场跑；进程刚起来还没有时先叫起中枢，等清单应用完再跑，最多等 [timeoutMs]（到点也跑，由它自己判断主机能不能用）。
     * 主线程调用，[task] 也在主线程上。
     */
    fun whenDevicesSynced(timeoutMs: Long = DEVICES_SYNC_TIMEOUT_MS, task: () -> Unit) {
        val bridge = bridgeProvider()
        if (devicesSynced || bridge == null) return task()
        val waiter =
            object : Runnable {
                override fun run() {
                    if (!syncWaiters.remove(this)) return
                    main.removeCallbacks(this)
                    task()
                }
            }
        syncWaiters += waiter
        main.postDelayed(waiter, timeoutMs)
        bridge.startAsync()
    }

    /** 同 [whenDevicesSynced]，挂起到清单到了或等够了为止。在主线程的协程里调用。 */
    suspend fun awaitDevices() {
        if (devicesSynced) return
        suspendCancellableCoroutine { waiting ->
            whenDevicesSynced { if (waiting.isActive) waiting.resume(Unit) }
        }
    }

    /** 中枢用户偏好（`prefs`）是否已同步过至少一次。 */
    @Volatile
    var prefsSynced: Boolean = false
        internal set

    private var hubRemoteHosts by mutableStateOf<List<RemoteHost>>(emptyList())
    private var rawBackend by mutableStateOf("")
    private var rawPaneAll by mutableStateOf(false)
    private var hubDarkTheme by mutableStateOf(settings.readDarkThemeSeed())
    private var hubAutoLoadRemoteImages by mutableStateOf(false)
    private var hubWrapLines by mutableStateOf(true)
    private var hubBusySendMode by mutableStateOf(BusySendModes.AFTER_STEP)
    private val hubHarnessLocals = mutableStateMapOf<String, HubHarnessLocal>()
    private val hubDefaultHarnesses = mutableStateMapOf<String, String>()
    private val hubCoreIdleMinutes = mutableStateMapOf<String, Int>()

    private class CoreSettingsWriteBatch {
        val activeTokens = LinkedHashSet<Any>()
        var anySuccess: Boolean = false
        var needsVerify: Boolean = false
    }

    private class PendingCoreSettingsRead(
        val bridge: HubBridge?,
        val waiters: MutableList<(Result<HubDeviceCoreSettings>) -> Unit>,
        val apply: (HubDeviceCoreSettings) -> Unit,
    )

    private val coreSettingsWriteLock = Any()
    private val coreSettingsReadLock = Any()
    private val pendingCoreSettingsReads = mutableMapOf<String, PendingCoreSettingsRead>()
    private val hubCoreSettings = mutableStateMapOf<String, HubDeviceCoreSettings>()
    private val deferredCoreSettings = mutableMapOf<String, HubDeviceCoreSettings>()
    private val coreSettingsWriteBatches = mutableMapOf<String, CoreSettingsWriteBatch>()
    private val coreSettingsReadSeq = ConcurrentHashMap<String, AtomicLong>()
    private val coreSettingsAppliedReadSeq = ConcurrentHashMap<String, AtomicLong>()
    private var descriptions by mutableStateOf<Map<DeviceHarnessKey, HarnessDesc>>(emptyMap())
    private val modelStates = mutableStateMapOf<DeviceHarnessKey, DeviceModelState>()

    /** 当前所有远程主机（由中枢 `state.devices` 投影）。 */
    val remoteHosts: List<RemoteHost>
        get() = hubRemoteHosts

    /** 外观深浅色（null 跟随系统，true 深色，false 浅色）。 */
    val darkTheme: Boolean?
        get() = hubDarkTheme

    /** 回答里的网络图片是否自动加载。 */
    val autoLoadRemoteImages: Boolean
        get() = hubAutoLoadRemoteImages

    /** 代码块、改动对比与等宽文本框是否自动折行。 */
    val wrapLines: Boolean
        get() = hubWrapLines

    /** 回复进行中发新消息的默认行为（after_step 当前步骤完成后 / interrupt 立即打断 / after_turn 整轮回复完成后）。 */
    val busySendMode: String
        get() = hubBusySendMode

    /** 侧栏正看着的主机；已删除或未配置时用 [fallbackBackend]。 */
    val backend: String
        get() = rawBackend.takeIf { it in backends } ?: fallbackBackend()

    /** 没选主机、选的那台删掉了时改看哪台：第一台开着「连接」的，都关着时第一台，没有主机时为空；和中枢的 `Hub.Backend` 一致。 */
    private fun fallbackBackend(): String =
        (remoteHosts.firstOrNull { it.connected } ?: remoteHosts.firstOrNull())?.id.orEmpty()

    /** 侧栏会话列表是否列出全部主机。 */
    val allHosts: Boolean
        get() = rawPaneAll && remoteHosts.size >= 2

    /** 侧栏会话列表当前列出的主机集合。 */
    val listedBackends: List<String>
        get() = if (allHosts) backends else listOfNotNull(backend.takeIf { it.isNotEmpty() })

    /** 全部已配置的远程主机。 */
    val backends: List<String>
        get() = remoteHosts.map { it.id }

    fun remoteHost(id: String): RemoteHost? = remoteHosts.firstOrNull { it.id == id }

    fun usable(backend: String): Boolean {
        if (backend.isEmpty()) return false
        return remoteHost(backend)?.connected == true
    }

    /** 同 [unavailable]，可用时也给一句通用兜底原因。 */
    fun unavailableReason(backend: String): String =
        unavailable(backend) ?: Strings.coreNotConnected()

    /** 主机 [backend] 不可用原因；可用返回 null。 */
    fun unavailable(backend: String): String? {
        if (usable(backend)) return null
        val host = remoteHost(backend)
        return when {
            host != null -> Strings.coreHubHostOff(host.name)
            !devicesSynced -> Strings.coreHubNotRunning()
            backend.isEmpty() -> Strings.coreNoDevice()
            else -> Strings.coreHubHostRemoved()
        }
    }

    fun setDarkTheme(dark: Boolean?) {
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubDarkTheme = dark
        settings.writeDarkThemeSeed(dark)
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(darkSet = true, dark = dark))
    }

    fun setAutoLoadRemoteImages(enabled: Boolean) {
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubAutoLoadRemoteImages = enabled
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(autoLoadRemoteImages = enabled))
    }

    fun setWrapLines(enabled: Boolean) {
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubWrapLines = enabled
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(wrapLines = enabled))
    }

    fun setBusySendMode(mode: String) {
        val normalized = BusySendModes.normalize(mode)
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubBusySendMode = normalized
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(busySendMode = normalized))
    }

    /** 接收中枢 `prefs` 快照并单向刷新冷启动主题缓存；若 [expectedGen] 已过期则忽略。在主线程调用。 */
    internal fun applyHubPrefs(prefs: HubPrefs, expectedGen: Long? = null) {
        if (
            expectedGen != null && !writeGens.isCurrent(SettingsWriteGenerations.PREFS, expectedGen)
        ) {
            return
        }
        hubDarkTheme = prefs.dark
        settings.writeDarkThemeSeed(prefs.dark)
        hubAutoLoadRemoteImages = prefs.autoLoadRemoteImages
        hubWrapLines = prefs.wrapLines
        hubBusySendMode = prefs.busySendMode
        prefsSynced = true
    }

    /** 核心推送缓存的该主机闲置自动结束时长（分钟）；尚未收到该主机核心推送时为 null。 */
    fun coreIdleMinutes(backend: String): Int? = hubCoreIdleMinutes[backend]

    /** 核心推送或最近读写缓存的该主机整机核心配置（含思维链翻译与 FastGUI 只读字段）；尚未收到时为 null。 */
    fun coreSettings(backend: String): HubDeviceCoreSettings? = hubCoreSettings[backend]

    internal fun hasPendingCoreSettingsWrite(backend: String): Boolean =
        synchronized(coreSettingsWriteLock) { hasPendingCoreSettingsWriteLocked(backend) }

    private fun hasPendingCoreSettingsWriteLocked(backend: String): Boolean =
        coreSettingsWriteBatches[backend]?.activeTokens?.isNotEmpty() == true

    /**
     * 读取指定主机整机核心配置；同主机、同 [bridge] 已有读请求在途时合并回调共用单次 RPC，避免 `HostSettingsScreen` 同时挂载多个入口时双发
     * `system.settings`。当 [onlyIfMissing] 为真且本地已有缓存时直接跳过。
     */
    internal fun requestCoreSettings(
        backend: String,
        bridge: HubBridge?,
        onlyIfMissing: Boolean = false,
        onResult: (Result<HubDeviceCoreSettings>) -> Unit,
    ) {
        if (onlyIfMissing && coreSettings(backend) != null) return
        val pending: PendingCoreSettingsRead
        synchronized(coreSettingsReadLock) {
            val existing = pendingCoreSettingsReads[backend]
            if (existing != null && existing.bridge === bridge) {
                existing.waiters.add(onResult)
                return
            }
            pending =
                PendingCoreSettingsRead(
                    bridge = bridge,
                    waiters = mutableListOf(onResult),
                    apply = beginCoreSettingsRequest(backend),
                )
            pendingCoreSettingsReads[backend] = pending
        }
        thread(name = "zeta-core-settings-read", isDaemon = true) {
            val result = runCatching {
                (bridge ?: throw ServeError(Strings.coreNotConnected())).coreSettings(backend)
            }
            main.post {
                val waiters =
                    synchronized(coreSettingsReadLock) {
                        if (pendingCoreSettingsReads[backend] === pending) {
                            pendingCoreSettingsReads.remove(backend)
                        }
                        pending.waiters.toList()
                    }
                result.onSuccess { pending.apply(it) }
                waiters.forEach { it(result) }
            }
        }
    }

    /** 只接收该主机不早于最近已应用读取的整机核心配置结果；不推进写代次以避免作废在途写入，新的写入、设备推送或删除主机都会使旧回调失效。 */
    internal fun beginCoreSettingsRequest(backend: String): (HubDeviceCoreSettings) -> Unit {
        val domain = SettingsWriteGenerations.coreSettings(backend)
        val generation = writeGens.current(domain)
        val readSeq =
            coreSettingsReadSeq.computeIfAbsent(backend) { AtomicLong(0L) }.incrementAndGet()
        return { cs ->
            val applied = coreSettingsAppliedReadSeq.computeIfAbsent(backend) { AtomicLong(0L) }
            if (
                backend in backends &&
                    !hasPendingCoreSettingsWrite(backend) &&
                    writeGens.isCurrent(domain, generation) &&
                    readSeq >= applied.get()
            ) {
                applied.set(readSeq)
                hubCoreSettings[backend] = cs
                onCoreSettingsChanged(backend, cs)
            }
        }
    }

    /** 写成功期间若遭遇过与写结果不同的跨端并发推送或重叠写乱序完成，触发一次轻量化 `system.settings` 核实回读，消除并发丢更新。 */
    private fun verifyCoreSettings(backend: String) {
        val activeBridge = bridgeProvider() ?: return
        if (backend !in backends || hasPendingCoreSettingsWrite(backend)) return
        val apply = beginCoreSettingsRequest(backend)
        thread(name = "zeta-core-settings-verify", isDaemon = true) {
            val latest =
                runCatching { activeBridge.coreSettings(backend) }.getOrNull() ?: return@thread
            main.post { apply(latest) }
        }
    }

    /**
     * 标记单主机整机核心配置写请求在途：按每句柄唯一 token 跟踪在途写批次，在途期间暂存 `state.devices` 推送并阻止其过早覆盖缓存或作废本次写代次；
     * 仅在最后一个在途写结束时结算 `deferred`（批次内曾有成功写时绝不以旧推送盲覆，改在冲突或乱序时触发一次核实回读），且已清理主机上的旧句柄不会误扣重加后新写批次。 结束时务必调用
     * [CoreSettingsWriteHandle.applySuccess] 或 [CoreSettingsWriteHandle.finish]。
     */
    internal fun beginCoreSettingsWrite(backend: String): CoreSettingsWriteHandle {
        val domain = SettingsWriteGenerations.coreSettings(backend)
        val token = Any()
        val generation: Long
        synchronized(coreSettingsWriteLock) {
            generation = writeGens.advance(domain)
            coreSettingsWriteBatches
                .getOrPut(backend) { CoreSettingsWriteBatch() }
                .activeTokens
                .add(token)
        }
        fun settleBatchLocked(
            batch: CoreSettingsWriteBatch,
        ): Pair<HubDeviceCoreSettings?, Boolean> {
            if (batch.activeTokens.isNotEmpty()) return null to false
            coreSettingsWriteBatches.remove(backend)
            val deferred = deferredCoreSettings.remove(backend)
            if (backend !in backends) return null to false
            if (!batch.anySuccess) {
                if (deferred == null) return null to false
                writeGens.advance(domain)
                hubCoreSettings[backend] = deferred
                return deferred to false
            }
            val current = hubCoreSettings[backend]
            return null to (batch.needsVerify || (deferred != null && deferred != current))
        }
        return CoreSettingsWriteHandle(
            onSuccess = { cs ->
                var notify: HubDeviceCoreSettings? = null
                var shouldVerify = false
                synchronized(coreSettingsWriteLock) {
                    val batch = coreSettingsWriteBatches[backend] ?: return@synchronized
                    if (!batch.activeTokens.remove(token)) return@synchronized
                    batch.anySuccess = true
                    val hostPresent = backend in backends
                    if (hostPresent && writeGens.isCurrent(domain, generation)) {
                        writeGens.advance(domain)
                        hubCoreSettings[backend] = cs
                        notify = cs
                        val deferred = deferredCoreSettings[backend]
                        if (deferred != null && deferred != cs) {
                            batch.needsVerify = true
                        }
                    } else if (hostPresent) {
                        // 重叠写乱序成功：无法单凭本地顺序判定远端最终胜出者，批次清空后需核实回读
                        batch.needsVerify = true
                    }
                    shouldVerify = settleBatchLocked(batch).second
                }
                notify?.let { onCoreSettingsChanged(backend, it) }
                if (shouldVerify) verifyCoreSettings(backend)
            },
            onFinish = {
                var replay: HubDeviceCoreSettings? = null
                var shouldVerify = false
                synchronized(coreSettingsWriteLock) {
                    val batch = coreSettingsWriteBatches[backend] ?: return@synchronized
                    if (!batch.activeTokens.remove(token)) return@synchronized
                    val settled = settleBatchLocked(batch)
                    replay = settled.first
                    shouldVerify = settled.second
                }
                replay?.let { onCoreSettingsChanged(backend, it) }
                if (shouldVerify) verifyCoreSettings(backend)
            },
        )
    }

    /** 提交单主机整机核心配置写请求：在独立守护线程执行阻塞 RPC 并经主线程结算，不随设置子页卸载取消，确保已发出的写请求成功回包仍能更新本地缓存。 */
    internal fun writeCoreSettings(
        backend: String,
        threadName: String,
        bridge: HubBridge?,
        onResult: (Result<HubDeviceCoreSettings>) -> Unit,
        action: (HubBridge) -> HubDeviceCoreSettings,
    ) {
        val write = beginCoreSettingsWrite(backend)
        thread(name = threadName, isDaemon = true) {
            val result = runCatching {
                action(bridge ?: throw ServeError(Strings.coreNotConnected()))
            }
            main.post {
                result
                    .onSuccess { updated -> write.applySuccess(updated) }
                    .onFailure { write.finish() }
                onResult(result)
            }
        }
    }

    /** 提交单主机思维链翻译配置补丁。 */
    internal fun saveThinkingTranslateSettings(
        backend: String,
        patch: ThinkingTranslatePatch,
        bridge: HubBridge?,
        onResult: (Result<HubDeviceCoreSettings>) -> Unit,
    ) =
        writeCoreSettings(backend, "zeta-thinking-translate-save", bridge, onResult) {
            it.setThinkingTranslateSettings(backend, patch)
        }

    /** 提交单主机 FastGUI 顶层配置补丁（开关、激活端点、最大轮数）。 */
    internal fun saveFastGuiSettings(
        backend: String,
        patch: FastGuiSettingsPatch,
        bridge: HubBridge?,
        onResult: (Result<HubDeviceCoreSettings>) -> Unit,
    ) =
        writeCoreSettings(backend, "zeta-fastgui-save-settings", bridge, onResult) {
            it.setFastGuiSettings(backend, patch)
        }

    /** 提交单主机 FastGUI 端点新增或编辑。 */
    internal fun saveFastGuiEndpoint(
        backend: String,
        params: FastGuiEndpointSaveParams,
        bridge: HubBridge?,
        onResult: (Result<HubDeviceCoreSettings>) -> Unit,
    ) =
        writeCoreSettings(backend, "zeta-fastgui-save-endpoint", bridge, onResult) {
            it.saveFastGuiEndpoint(backend, params)
        }

    /** 提交单主机 FastGUI 端点删除。 */
    internal fun deleteFastGuiEndpoint(
        backend: String,
        endpointId: String,
        bridge: HubBridge?,
        onResult: (Result<HubDeviceCoreSettings>) -> Unit,
    ) =
        writeCoreSettings(backend, "zeta-fastgui-delete-endpoint", bridge, onResult) {
            it.deleteFastGuiEndpoint(backend, endpointId)
        }

    /** 只接收该主机最近一次闲置时长请求的结果。新的读写、设备推送或删除主机都会使旧回调失效。 */
    internal fun beginIdleRequest(backend: String): (Int) -> Unit {
        val domain = SettingsWriteGenerations.idle(backend)
        val generation = writeGens.advance(domain)
        return { minutes ->
            if (backend in backends && writeGens.isCurrent(domain, generation)) {
                hubCoreIdleMinutes[backend] = minutes
            }
        }
    }

    fun harnessLocal(backend: String): HubHarnessLocal =
        hubHarnessLocals[backend]
            ?: HubHarnessLocal(
                autoTitle = true,
                cwd = defaultCwd(backend),
                nextSuggestion = true,
            )

    fun setLocalHarness(
        backend: String,
        autoTitle: Boolean? = null,
        nextSuggestion: Boolean? = null,
        harness: String? = null,
    ) {
        writeGens.advance(SettingsWriteGenerations.localHarness(backend))
        val current = harnessLocal(backend)
        hubHarnessLocals[backend] =
            current.copy(
                autoTitle = autoTitle ?: current.autoTitle,
                nextSuggestion = nextSuggestion ?: current.nextSuggestion,
            )
        bridgeProvider()
            ?.config
            ?.setLocalHarness(
                backend = backend,
                autoTitle = autoTitle,
                nextSuggestion = nextSuggestion,
                harness = harness,
            )
    }

    /** 接收中枢 `harnesscfg.local` / `harnesscfg.setlocal` 返回；若 [expectedGen] 已过期则忽略。在主线程调用。 */
    internal fun applyHubHarnessLocal(
        backend: String,
        local: HubHarnessLocal,
        expectedGen: Long? = null,
    ) {
        if (backend !in backends) return
        val domain = SettingsWriteGenerations.localHarness(backend)
        if (expectedGen != null && !writeGens.isCurrent(domain, expectedGen)) return
        hubHarnessLocals[backend] = local
    }

    fun defaultHarness(backend: String): String = hubDefaultHarnesses[backend] ?: Harnesses.DEFAULT

    fun setDefaultHarness(backend: String, harness: String) {
        val validated = Harnesses.require(harness)
        hubDefaultHarnesses[backend] = validated
        bridgeProvider()?.config?.setDefaultHarness(backend, validated)
    }

    /** 强类型备份导入写盘完成后同步内存状态并推进对应写代次（不重复发 RPC）。在主线程调用。 */
    fun applyImported(imported: HubImportedSettings) {
        if (imported.hasPrefsChanges) {
            writeGens.advance(SettingsWriteGenerations.PREFS)
        }
        if (imported.darkSet) {
            hubDarkTheme = imported.dark
            settings.writeDarkThemeSeed(imported.dark)
        }
        imported.autoLoadRemoteImages?.let { hubAutoLoadRemoteImages = it }
        imported.wrapLines?.let { hubWrapLines = it }
        imported.busySendMode?.let { hubBusySendMode = BusySendModes.normalize(it) }
        onApplyImportedSessionState(imported.pinnedSessions)
    }

    /** 把刚探测成功的主机（[RemoteHosts.Probe.Ok.token]）加进清单。 */
    fun addRemoteHost(token: String): Result<AddedHost> {
        val bridge =
            bridgeProvider()?.sessions
                ?: return Result.failure(IllegalStateException("hub bridge not attached"))
        return bridge.addProbed(token)
    }

    fun onRemoteHostAdded(added: AddedHost) {
        val host = added.host
        if (hubRemoteHosts.none { it.id == host.id }) hubRemoteHosts = hubRemoteHosts + host
        Harnesses.ALL.forEach { h -> initFreshModelState(host.id, h) }
        val before = defaultHarness(host.id)
        hubDefaultHarnesses[host.id] = added.defaultHarness
        if (before != added.defaultHarness && onCurrentBackend() == host.id) onRenewBlank()
        onSelectCurrentBackendIfUnusable(host.id)
    }

    fun removeRemoteHost(id: String) {
        if (remoteHost(id) == null) return
        hubRemoteHosts = hubRemoteHosts.filterNot { it.id == id }
        cleanupRemovedDeviceCaches()
        bridgeProvider()?.sessions?.removeDevice(id)
    }

    fun trustHostKey(id: String, hostKey: String) {
        val host = remoteHost(id) ?: return
        if (host.hostKey == hostKey) return
        hubRemoteHosts = hubRemoteHosts.map {
            if (it.id == id) it.copy(hostKey = hostKey) else it
        }
        bridgeProvider()?.sessions?.trustHostKey(id, hostKey)
    }

    fun setHostKey(id: String, key: String?) {
        val clean = key?.trim()?.ifEmpty { null }
        val host = remoteHost(id) ?: return
        if (host.key == clean) return
        hubRemoteHosts = hubRemoteHosts.map { if (it.id == id) it.copy(key = clean) else it }
        bridgeProvider()?.sessions?.setDeviceKey(id, clean)
    }

    fun hostsUsingKey(keyId: String): List<RemoteHost> = remoteHosts.filter { it.key == keyId }

    fun deleteImportedKey(keyId: String) {
        onDeleteImportedKeyFromStore(keyId)
        if (hubRemoteHosts.any { it.key == keyId }) {
            hubRemoteHosts = hubRemoteHosts.map {
                if (it.key == keyId) it.copy(key = null) else it
            }
        }
        bridgeProvider()?.sessions?.clearDeviceKey(keyId)
    }

    fun checkRemoteHost(id: String): DeviceCheckResult =
        bridgeProvider()?.sessions?.checkDevice(id)
            ?: DeviceCheckResult.Failed(unavailableReason(id))

    fun openDirPicker(
        id: String,
        mode: RemoteDirPickerMode,
        current: String = "",
    ): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.openDirPicker(id, mode, current)
            ?: Result.failure(IllegalStateException(unavailableReason(id)))

    fun goDirPicker(
        pickerId: String,
        action: String = "",
        path: String = "",
        name: String = "",
        input: String? = null,
    ): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.goDirPicker(pickerId, action, path, name, input)
            ?: Result.failure(IllegalStateException(Strings.coreNotConnected()))

    fun setDirPicker(
        pickerId: String,
        input: String? = null,
        showHidden: Boolean? = null,
    ): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.setDirPicker(pickerId, input, showHidden)
            ?: Result.failure(IllegalStateException(Strings.coreNotConnected()))

    fun confirmDirPicker(pickerId: String, input: String? = null): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.confirmDirPicker(pickerId, input)
            ?: Result.failure(IllegalStateException(Strings.coreNotConnected()))

    fun closeDirPicker(pickerId: String) {
        bridgeProvider()?.sessions?.closeDirPicker(pickerId)
    }

    fun home(backend: String): String? = remoteHost(backend)?.home

    fun backendName(backend: String): String =
        remoteHost(backend)?.name ?: Strings.coreHubDeletedDevice()

    fun originalName(backend: String): String =
        remoteHost(backend)?.let { it.hostname ?: RemoteHosts.displayTarget(it.target) }
            ?: Strings.coreHubDeletedDevice()

    fun customName(backend: String): String? = remoteHost(backend)?.customName

    fun rename(backend: String, name: String?) {
        val clean = name?.trim()?.ifEmpty { null }
        hubRemoteHosts = hubRemoteHosts.map {
            if (it.id == backend) it.copy(customName = clean) else it
        }
        bridgeProvider()?.sessions?.renameDevice(backend, clean.orEmpty())
    }

    fun defaultCwd(backend: String): String = remoteHost(backend)?.defaultCwd ?: "/"

    fun setDefaultCwd(backend: String, path: String) {
        applyDefaultCwdLocally(backend, path)
        bridgeProvider()?.sessions?.setDeviceCwd(backend, path)
    }

    fun applyDefaultCwdLocally(backend: String, path: String) {
        hubRemoteHosts = hubRemoteHosts.map {
            if (it.id == backend) it.copy(defaultCwd = path) else it
        }
        onRenewBlank()
    }

    fun setConnected(id: String, connected: Boolean) {
        val host = remoteHost(id)?.takeIf { it.connected != connected } ?: return
        if (!connected) onDisconnectHost(host)
        hubRemoteHosts = hubRemoteHosts.map {
            if (it.id == id) it.copy(connected = connected) else it
        }
        Harnesses.ALL.forEach { h -> resetModels(id, h) }
        val bridge = bridgeProvider()?.sessions
        if (bridge != null) {
            bridge.setConnected(
                id,
                connected,
                onDone = if (connected) ({ onReconnectHost(id) }) else null,
            )
        } else if (connected) {
            onReconnectHost(id)
        }
    }

    fun selectBackend(backend: String) {
        if (backend !in backends) return
        if (backend == rawBackend && onCurrentBackend() == backend) return
        followBackend(backend)
        if (onCurrentBackend() != backend) onStartNew()
    }

    fun listOnly(backend: String) {
        if (backend !in backends) return
        val wasAll = rawPaneAll // 只剩一台时 allHosts 为假，中枢那边可能还记着「全部」
        rawPaneAll = false
        if (wasAll && backend == rawBackend) onRelistBackend(backend)
        selectBackend(backend)
    }

    fun selectAllHosts() {
        if (rawPaneAll || remoteHosts.size < 2) return
        rawPaneAll = true
        onListAllSessions()
    }

    internal fun followBackend(backend: String) {
        if (backend == rawBackend) return
        rawBackend = backend
        if (allHosts) bridgeProvider()?.sessions?.selectBackend(backend)
        else onRelistBackend(backend)
        if (devicesSynced && backend in hubDefaultHarnesses) {
            refreshHarnessDefaults(backend)
        }
    }

    internal fun applyHubDevices(patch: HubDevicesPatch) {
        val firstSync = !devicesSynced
        val before = hubRemoteHosts.associateBy { it.id }
        val remoteHosts = patch.remoteHosts
        if (remoteHosts != null) {
            val configOps = bridgeProvider()?.config
            hubRemoteHosts = remoteHosts
            if (patch.defaultHarnesses.isNotEmpty()) {
                patch.defaultHarnesses.forEach { (id, harness) ->
                    if (configOps?.hasPendingDefaultHarnessWrite(id) != true) {
                        hubDefaultHarnesses[id] = harness
                    }
                }
            }
            if (patch.coreSettingsByBackend.isNotEmpty()) {
                patch.coreSettingsByBackend.forEach { (id, cs) ->
                    writeGens.advance(SettingsWriteGenerations.idle(id))
                    hubCoreIdleMinutes[id] = cs.idleMinutes
                    val appliedNow =
                        synchronized(coreSettingsWriteLock) {
                            if (!hasPendingCoreSettingsWriteLocked(id)) {
                                writeGens.advance(SettingsWriteGenerations.coreSettings(id))
                                deferredCoreSettings.remove(id)
                                hubCoreSettings[id] = cs
                                true
                            } else {
                                deferredCoreSettings[id] = cs
                                false
                            }
                        }
                    if (appliedNow) {
                        onCoreSettingsChanged(id, cs)
                    }
                    if (configOps?.hasPendingLocalHarnessWrite(id) != true) {
                        val cur = harnessLocal(id)
                        hubHarnessLocals[id] =
                            cur.copy(
                                autoTitle = cs.autoTitle,
                                nextSuggestion = cs.nextSuggestion,
                                cwd = defaultCwd(id),
                            )
                    }
                }
            }
        }
        applyHubSelection(patch)
        if (remoteHosts != null || patch.full) devicesSynced = true
        if (remoteHosts != null) {
            reconcileHubHostChanges(before, hubRemoteHosts, firstSync, patch.devicesDegraded)
            updateDescriptions(patch.descriptions)
        } else if (patch.backend != null && onCurrentBackend() != backend) {
            onRenewBlank()
        }
        if (devicesSynced) syncWaiters.toList().forEach { it.run() }
    }

    internal fun harnessDescription(backend: String, harness: String): HarnessDesc =
        descriptions[harnessKey(backend, harness)] ?: Harnesses.desc(harness)

    private fun updateDescriptions(next: Map<DeviceHarnessKey, HarnessDesc>) {
        val previous = descriptions
        if (previous == next) return
        descriptions = next
        for ((key, state) in modelStates) {
            if (state.choices == null && state.readingChoices == null) continue
            val old = previous[key] ?: Harnesses.desc(key.harness)
            val new = next[key] ?: Harnesses.desc(key.harness)
            if (
                old.caps.subagentDeviceModels == new.caps.subagentDeviceModels &&
                    old.subagentModels == new.subagentModels &&
                    old.caps.effort == new.caps.effort &&
                    old.effortMenu == new.effortMenu
            )
                continue
            state.readingChoices = null
            state.choices = null
            refreshModelChoices(key.backend, key.harness)
        }
    }

    private fun applyHubSelection(patch: HubDevicesPatch) {
        if (!patch.backend.isNullOrEmpty()) rawBackend = patch.backend
        patch.listed?.let { rawPaneAll = it.isEmpty() }
    }

    private fun reconcileHubHostChanges(
        before: Map<String, RemoteHost>,
        after: List<RemoteHost>,
        firstSync: Boolean,
        devicesDegraded: Boolean,
    ) {
        val afterIds = after.mapTo(HashSet()) { it.id }
        val removed = before.keys - afterIds
        if (!firstSync) resetChangedHostModels(before, after)
        if (!devicesDegraded && (firstSync || removed.isNotEmpty())) cleanupRemovedDeviceCaches()
        val cwdChanged = after.any { host -> before[host.id]?.defaultCwd != host.defaultCwd }
        if (firstSync || cwdChanged || onCurrentBackend() != backend) {
            onRenewBlank()
        }
        if (firstSync && onDirectStartedQuery() && backend.isNotEmpty()) {
            refreshHarnessDefaults(backend)
        }
    }

    private fun resetChangedHostModels(before: Map<String, RemoteHost>, after: List<RemoteHost>) {
        after
            .filter { it.id !in before }
            .forEach { host -> Harnesses.ALL.forEach { h -> initFreshModelState(host.id, h) } }
        after
            .filter { host ->
                before[host.id]?.let {
                    it.connected != host.connected || it.target != host.target
                } == true
            }
            .forEach { host -> Harnesses.ALL.forEach { h -> resetModels(host.id, h) } }
    }

    internal fun cleanupRemovedDeviceCaches() {
        val ids = backends.toSet()
        val removedBackends = LinkedHashSet<String>()
        modelStates.keys.forEach { if (it.backend !in ids) removedBackends.add(it.backend) }
        hubHarnessLocals.keys.forEach { if (it !in ids) removedBackends.add(it) }
        hubDefaultHarnesses.keys.forEach { if (it !in ids) removedBackends.add(it) }
        hubCoreIdleMinutes.keys.forEach { if (it !in ids) removedBackends.add(it) }
        hubCoreSettings.keys.forEach { if (it !in ids) removedBackends.add(it) }
        synchronized(coreSettingsReadLock) {
            pendingCoreSettingsReads.keys.retainAll { it in ids }
        }
        synchronized(coreSettingsWriteLock) {
            coreSettingsWriteBatches.keys.forEach { if (it !in ids) removedBackends.add(it) }
            deferredCoreSettings.keys.forEach { if (it !in ids) removedBackends.add(it) }
            deferredCoreSettings.keys.retainAll { it in ids }
            coreSettingsWriteBatches.keys.retainAll { it in ids }
        }
        removedBackends.forEach { id ->
            writeGens.advance(SettingsWriteGenerations.coreSettings(id))
            writeGens.advance(SettingsWriteGenerations.idle(id))
            writeGens.advance(SettingsWriteGenerations.localHarness(id))
            writeGens.advance(SettingsWriteGenerations.defaultHarness(id))
            Harnesses.ALL.forEach { h ->
                writeGens.advance(SettingsWriteGenerations.model(id, h))
            }
        }
        modelStates.keys.retainAll { it.backend in ids }
        hubHarnessLocals.keys.retainAll { it in ids }
        hubDefaultHarnesses.keys.retainAll { it in ids }
        hubCoreIdleMinutes.keys.retainAll { it in ids }
        hubCoreSettings.keys.retainAll { it in ids }
        coreSettingsReadSeq.keys.retainAll { it in ids }
        coreSettingsAppliedReadSeq.keys.retainAll { it in ids }
        onCleanupRemovedHosts(ids)
        if (rawBackend !in ids) {
            val next = fallbackBackend()
            if (next.isNotEmpty()) {
                selectBackend(next)
            } else {
                rawBackend = ""
                onRenewBlank()
            }
        } else {
            onRenewBlank()
        }
    }

    private fun harnessKey(backend: String, harness: String = Harnesses.DEFAULT): DeviceHarnessKey =
        DeviceHarnessKey(backend, Harnesses.resolveOrDefault(harness))

    private fun modelState(backend: String, harness: String = Harnesses.DEFAULT): DeviceModelState =
        modelStates.getOrPut(harnessKey(backend, harness)) { DeviceModelState() }

    private fun initFreshModelState(backend: String, harness: String) {
        writeGens.advance(SettingsWriteGenerations.model(backend, harness))
        modelStates[harnessKey(backend, harness)] = DeviceModelState()
    }

    fun harnessDefaults(backend: String, harness: String = Harnesses.DEFAULT): HarnessDefaults? =
        modelStates[harnessKey(backend, harness)]?.defaults

    fun effortConfig(backend: String, harness: String = Harnesses.DEFAULT): HubEffortConfig? =
        modelStates[harnessKey(backend, harness)]?.effortConfig

    fun harnessDefaultsError(backend: String, harness: String = Harnesses.DEFAULT): String? =
        modelStates[harnessKey(backend, harness)]?.defaultsError

    fun defaultPermissionMode(backend: String, harness: String = Harnesses.DEFAULT): String? =
        harnessDefaults(backend, harness)?.let {
            it.permissionMode ?: Harnesses.desc(harness).defaultMode.ifEmpty { "default" }
        }

    /** 测试直接塞入某台设备的默认配置与思考强度投影，并作废在途的读取；生产代码只采用中枢的回包（[acceptDefaults]）。 */
    @VisibleForTesting
    fun updateHarnessDefaults(
        backend: String,
        defaults: HarnessDefaults,
        harness: String = Harnesses.DEFAULT,
        effortConfig: HubEffortConfig = HubEffortConfig(),
    ) {
        val state = modelState(backend, harness)
        state.readingDefaults = null
        state.defaultsError = null
        state.defaults = defaults
        state.effortConfig = effortConfig
    }

    /** 采用一次默认配置写入的回包。 */
    fun acceptDefaults(backend: String, harness: String, next: HubDeviceDefaults) {
        val state = modelState(backend, harness)
        state.readingDefaults = null
        state.adopt(next)
    }

    fun ensureHarnessDefaults(
        backend: String,
        harness: String = defaultHarness(backend),
    ) {
        if (harnessDefaults(backend, harness) != null) return
        ensureModelChoices(backend, harness)
        readHarnessDefaults(backend, harness)
    }

    fun refreshHarnessDefaults(
        backend: String,
        harness: String = defaultHarness(backend),
    ) {
        refreshModelChoices(backend, harness)
        readHarnessDefaults(backend, harness)
    }

    private fun readHarnessDefaults(backend: String, harness: String = Harnesses.DEFAULT) {
        val validated = Harnesses.parseOrNull(harness) ?: return
        val key = harnessKey(backend, validated)
        if (modelStates[key]?.readingDefaults != null) return
        val activeBridge = bridgeProvider()?.config ?: return
        if (!usable(backend)) return
        val state = modelState(backend, validated)
        state.defaultsError = null
        val localGen = writeGens.current(SettingsWriteGenerations.localHarness(backend))
        readOnce(
            backend,
            validated,
            "zeta-defaults",
            { activeBridge.fetchDeviceDefaults(backend, validated) },
            DeviceModelState::readingDefaults,
            onFailure = { err ->
                defaultsError = err.message?.trim().orEmpty().ifEmpty { err.javaClass.simpleName }
            },
        ) { merged ->
            adopt(merged)
            merged.local?.let { applyHubHarnessLocal(backend, it, localGen) }
        }
    }

    fun modelEpoch(backend: String, harness: String = Harnesses.DEFAULT): Any =
        writeGens.current(SettingsWriteGenerations.model(backend, harness))

    fun isCurrentModelEpoch(
        backend: String,
        epoch: Any?,
        harness: String = Harnesses.DEFAULT,
    ): Boolean {
        val cur = writeGens.current(SettingsWriteGenerations.model(backend, harness))
        return when (epoch) {
            null -> cur == 0L
            is Long -> cur == epoch
            else -> false
        }
    }

    fun modelChoices(
        backend: String,
        harness: String = Harnesses.DEFAULT,
    ): HubModelChoices =
        modelStates[harnessKey(backend, harness)]?.choices ?: HubModelChoices.UNKNOWN

    /**
     * 测试直接塞入设备上报的模型清单，并作废在途的读取。生产代码只经 [refreshModelChoices] 的读取回调写入：
     * 那里还要比对新旧来源、来源变了时重读默认值，与这里的直接覆盖不是同一件事，所以不合并。
     */
    @VisibleForTesting
    fun updateModelChoices(
        backend: String,
        choices: HubModelChoices,
        harness: String = Harnesses.DEFAULT,
    ) {
        val state = modelState(backend, harness)
        state.readingChoices = null
        state.choices = choices
    }

    fun modelChoiceSelectable(
        backend: String,
        value: String?,
        harness: String = Harnesses.DEFAULT,
    ): Boolean {
        val choices = modelChoices(backend, harness)
        return !choices.isUnknown && (value == null || choices.models.any { it.value == value })
    }

    fun ensureModelChoices(backend: String, harness: String = Harnesses.DEFAULT) {
        if (modelChoices(backend, harness).isUnknown) refreshModelChoices(backend, harness)
    }

    fun refreshModelChoices(backend: String, harness: String = Harnesses.DEFAULT) {
        val validated = Harnesses.parseOrNull(harness) ?: return
        val key = harnessKey(backend, validated)
        if (modelStates[key]?.readingChoices != null || !usable(backend)) return
        val activeBridge = bridgeProvider()?.config ?: return
        readOnce(
            backend,
            validated,
            "zeta-models",
            { activeBridge.fetchModels(backend, validated) },
            DeviceModelState::readingChoices,
        ) { reply ->
            val prev = choices
            val next = reply.choices
            choices = next
            if (prev != null && !prev.isUnknown && !next.isUnknown && prev.source != next.source) {
                writeGens.advance(SettingsWriteGenerations.model(backend, validated))
                defaults = null
                effortConfig = null
                // 在途的读取属于旧来源，上面换了代次后会被丢弃；不清掉这一格，重读就发不出去
                readingDefaults = null
                readHarnessDefaults(backend, validated)
            } else if (reply.effort != null) {
                adoptEffort(reply.effort, reply.rev)
            }
        }
    }

    internal fun resetModels(
        backend: String,
        harness: String = Harnesses.DEFAULT,
    ) {
        if (backend !in backends) return
        initFreshModelState(backend, harness)
        refreshHarnessDefaults(backend, harness)
    }

    private fun <T : Any> readOnce(
        backend: String,
        harness: String,
        name: String,
        read: (HarnessConfigCore) -> T,
        pending: KMutableProperty1<DeviceModelState, Any?>,
        onFailure: DeviceModelState.(Throwable) -> Unit = {},
        accept: DeviceModelState.(T) -> Unit,
    ) {
        val domain = SettingsWriteGenerations.model(backend, harness)
        val gen = writeGens.current(domain)
        val state = modelState(backend, harness)
        val request = Any()
        pending.set(state, request)
        val config = configCoreProvider(backend, harness)
        thread(name = name, isDaemon = true) {
            val result = runCatching { read(config) }
            main.post {
                if (
                    backend in backends &&
                        writeGens.isCurrent(domain, gen) &&
                        pending.get(state) === request
                ) {
                    pending.set(state, null)
                    result.fold(
                        onSuccess = { state.accept(it) },
                        onFailure = { state.onFailure(it) },
                    )
                }
            }
        }
    }

    private class DeviceModelState {
        var defaults by mutableStateOf<HarnessDefaults?>(null)
        var effortConfig by mutableStateOf<HubEffortConfig?>(null)
        var defaultsError by mutableStateOf<String?>(null)
        var choices by mutableStateOf<HubModelChoices?>(null)
        var readingDefaults by mutableStateOf<Any?>(null)
        var readingChoices by mutableStateOf<Any?>(null)

        // 最近采用的默认配置与思考强度投影各自的中枢编号（HubDeviceDefaults.rev）：模型清单的回包只带后一样，两个分开比
        private var defaultsRev = 0L
        private var effortRev = 0L

        fun adopt(next: HubDeviceDefaults) {
            defaultsError = null
            if (next.rev >= defaultsRev) {
                defaultsRev = next.rev
                defaults = next.defaults
            }
            adoptEffort(next.effort, next.rev)
        }

        fun adoptEffort(next: HubEffortConfig, rev: Long) {
            if (rev < effortRev) return
            effortRev = rev
            effortConfig = next
        }
    }
}
