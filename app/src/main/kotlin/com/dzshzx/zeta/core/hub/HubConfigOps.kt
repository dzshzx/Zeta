package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.SettingsWriteGenerations
import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.wire.ClaudeLocalSetParamsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import java.util.Collections
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/**
 * 合并进统一 [HubBridge] 的配置与偏好操作子模块：
 * - 所有设置写操作走 [HubBridgeRuntime] 单一有序控制写队列，与会话/设备写及对话打开天然有序；
 * - 同步只读调用不进控制队列，在调用方线程上等已提交的配置写落地后读取；
 * - 复用 [com.dzshzx.zeta.core.DeviceSettingsStore.writeGens] 单一写代次防旧，不再私藏多套写代次计数器。
 */
class HubConfigOps
internal constructor(
    private val deviceSettings: DeviceSettingsStore?,
    private val isForeground: () -> Boolean = { false },
    private val toast: (String, Boolean) -> Unit = { _, _ -> },
    private val runtime: HubBridgeRuntime,
) {
    private val fallbackWriteGens = SettingsWriteGenerations()
    private val writeGens: SettingsWriteGenerations
        get() = deviceSettings?.writeGens ?: fallbackWriteGens

    private val queuedRefreshGen = AtomicLong(NO_REFRESH_QUEUED)
    private val pendingLocalClaudeWrites = ConcurrentHashMap<String, AtomicInteger>()
    private val pendingDefaultHarnessWrites = ConcurrentHashMap<String, AtomicInteger>()

    internal fun hasPendingLocalClaudeWrite(backend: String): Boolean =
        (pendingLocalClaudeWrites[backend]?.get() ?: 0) > 0

    internal fun hasPendingDefaultHarnessWrite(backend: String): Boolean =
        (pendingDefaultHarnessWrites[backend]?.get() ?: 0) > 0

    private fun incPending(map: ConcurrentHashMap<String, AtomicInteger>, key: String) {
        map.computeIfAbsent(key) { AtomicInteger(0) }.incrementAndGet()
    }

    private fun decPending(map: ConcurrentHashMap<String, AtomicInteger>, key: String) {
        map[key]?.let { counter ->
            if (counter.decrementAndGet() <= 0) map.remove(key, counter)
        }
    }

    internal fun onStarted() {
        if (!runtime.closed.get() && deviceSettings != null) refreshPrefs()
    }

    fun callCore(
        backend: String,
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): JsonElement? = readyClient().callCore(backend, method, params, timeoutMs)

    fun fetchModels(backend: String, harness: String): HubModelChoices {
        val normalized = Harnesses.normalize(harness)
        val client = readyClient()
        val params = buildJsonObject {
            put("backend", backend)
            put("harness", normalized)
        }
        val result = runCatching {
            client.call("claudecfg.models", params, MODELS_TIMEOUT_MS).jsonObject
        }
            .getOrElse { err ->
                throw ServeError(err.message ?: err.javaClass.simpleName)
            }
        return HubConfigDecoder.decodeModels(result)
    }

    fun fetchDeviceDefaults(backend: String, harness: String): HubDeviceDefaults {
        val normalized = Harnesses.normalize(harness)
        val client = readyClient()
        val params = buildJsonObject {
            put("backend", backend)
            put("harness", normalized)
        }
        val result = runCatching {
            client.call("claudecfg.defaults", params, MODELS_TIMEOUT_MS).jsonObject
        }
            .getOrElse { err ->
                throw ServeError(err.message ?: err.javaClass.simpleName)
            }
        return HubConfigDecoder.decodeDeviceDefaults(result)
    }

    fun fetchEffortConfig(
        backend: String,
        harness: String,
        defaults: ClaudeDefaults,
    ): HubEffortConfig {
        val normalized = Harnesses.normalize(harness)
        val client = readyClient()
        val params = HubConfigDecoder.encodeEffortConfigParams(backend, normalized, defaults)
        val result = runCatching {
            client.call("claudecfg.effort", params, READ_WAIT_TIMEOUT_MS).jsonObject
        }
            .getOrElse { err ->
                throw ServeError(err.message ?: err.javaClass.simpleName)
            }
        return HubConfigDecoder.decodeEffortConfig(result)
    }

    fun refreshPrefs() {
        if (runtime.closed.get()) return
        val expectedGen = writeGens.current(SettingsWriteGenerations.PREFS)
        if (!tryQueuePrefsRefresh(expectedGen)) return
        submitAsync(
            onFinish = { queuedRefreshGen.compareAndSet(expectedGen, NO_REFRESH_QUEUED) },
        ) { client ->
            val prefs = fetchPrefs(client) ?: return@submitAsync
            postPrefsIfCurrent(expectedGen, prefs)
        }
    }

    fun readPrefs(): HubPrefs? = readAfterWrites(null) { client -> fetchPrefs(client, sync = true) }

    fun setPrefs(patch: HubPrefsPatch) {
        if (runtime.closed.get() || patch.isEmpty) return
        writeGens.advance(SettingsWriteGenerations.PREFS)
        val params = HubConfigDecoder.encodePrefsPatch(patch)
        submitWrite { client -> writePrefs(client, params) }
    }

    fun setPrefsSync(patch: HubPrefsPatch): Boolean {
        if (runtime.closed.get()) return false
        if (patch.isEmpty) return true
        writeGens.advance(SettingsWriteGenerations.PREFS)
        val params = HubConfigDecoder.encodePrefsPatch(patch)
        return runWriteSync(false) { client ->
            writePrefs(client, params, sync = true)
        }
    }

    fun refreshLocalClaude(backend: String) {
        if (runtime.closed.get()) return
        val expectedGen = writeGens.current(SettingsWriteGenerations.localClaude(backend))
        submitAsync { client ->
            val local = fetchLocalClaude(client, backend) ?: return@submitAsync
            postLocalClaudeIfCurrent(expectedGen, backend, local)
        }
    }

    fun readLocalClaude(backend: String): HubClaudeLocal? =
        readAfterWrites(null) { client ->
            fetchLocalClaude(client, backend, sync = true)
        }

    fun setLocalClaude(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
        harness: String? = null,
    ) {
        if (runtime.closed.get()) return
        val expectedGen = writeGens.advance(SettingsWriteGenerations.localClaude(backend))
        val params =
            encodeSetLocalParams(
                backend,
                autoCompact,
                compactPercent,
                clearCompactPercent,
                autoTitle,
                harness,
            )
        incPending(pendingLocalClaudeWrites, backend)
        submitWrite { client ->
            try {
                val local = writeLocalClaude(client, backend, params)
                if (local != null) {
                    postLocalClaudeIfCurrent(expectedGen, backend, local)
                } else {
                    fetchLocalClaude(client, backend)?.let {
                        postLocalClaudeIfCurrent(expectedGen, backend, it)
                    }
                    client.requestSnapshot()
                }
            } finally {
                decPending(pendingLocalClaudeWrites, backend)
            }
        }
    }

    fun setLocalClaudeSync(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
        harness: String? = null,
    ): HubClaudeLocal? {
        if (runtime.closed.get()) return null
        writeGens.advance(SettingsWriteGenerations.localClaude(backend))
        val params =
            encodeSetLocalParams(
                backend,
                autoCompact,
                compactPercent,
                clearCompactPercent,
                autoTitle,
                harness,
            )
        return runWriteSync(null) { client ->
            writeLocalClaude(client, backend, params, sync = true)
        }
    }

    fun setDefaultHarness(backend: String, harness: String, ifUnset: Boolean = false) {
        if (runtime.closed.get()) return
        val params = defaultHarnessParams(backend, harness, ifUnset)
        incPending(pendingDefaultHarnessWrites, backend)
        submitWrite { client ->
            try {
                if (!writeDefaultHarness(client, backend, params, notifyOnError = !ifUnset)) {
                    client.requestSnapshot()
                }
            } finally {
                decPending(pendingDefaultHarnessWrites, backend)
            }
        }
    }

    fun setDefaultHarnessSync(backend: String, harness: String): Boolean {
        if (runtime.closed.get()) return false
        val params = defaultHarnessParams(backend, harness, ifUnset = false)
        return runWriteSync(false) { client ->
            writeDefaultHarness(client, backend, params, notifyOnError = false)
        }
    }

    private fun defaultHarnessParams(backend: String, harness: String, ifUnset: Boolean) =
        buildJsonObject {
            put("id", backend)
            put("harness", Harnesses.normalize(harness))
            if (ifUnset) put("if_unset", true)
        }

    private fun writeDefaultHarness(
        client: HubTransport,
        backend: String,
        params: JsonObject,
        notifyOnError: Boolean,
    ): Boolean = runCatching {
        client.call("device.setharness", params)
        true
    }
        .onFailure { err ->
            val detail = err.message ?: err.javaClass.simpleName
            DiagLog.warn(DiagTopic.App, "zeta-hub 写入默认工具失败（$backend）：$detail")
            if (notifyOnError) notifyWriteError(detail)
        }
        .getOrDefault(false)

    private fun notifyWriteError(detail: String) {
        runtime.main.post {
            if (!runtime.closed.get() && isForeground()) toast(detail, true)
        }
    }

    private fun tryQueuePrefsRefresh(gen: Long): Boolean {
        while (true) {
            val current = queuedRefreshGen.get()
            if (current >= gen) return false
            if (queuedRefreshGen.compareAndSet(current, gen)) return true
        }
    }

    private val writesSettled =
        AtomicReference<CompletableFuture<*>>(CompletableFuture.completedFuture(Unit))

    private val pendingWrites =
        Collections.newSetFromMap(ConcurrentHashMap<CompletableFuture<Unit>, Boolean>())

    internal fun onClosed() {
        writesSettled.set(CompletableFuture.completedFuture(Unit))
        for (pending in pendingWrites) {
            pending.complete(Unit)
        }
        pendingWrites.clear()
    }

    private fun beginWrite(): CompletableFuture<Unit> {
        val mine = CompletableFuture<Unit>()
        if (runtime.closed.get()) {
            mine.complete(Unit)
            return mine
        }
        pendingWrites.add(mine)
        mine.whenComplete { _, _ -> pendingWrites.remove(mine) }
        writesSettled.updateAndGet { prev ->
            if (prev.isDone) mine else CompletableFuture.allOf(prev, mine)
        }
        if (runtime.closed.get()) {
            mine.complete(Unit)
        }
        return mine
    }

    private fun submitWrite(block: (HubTransport) -> Unit) {
        val done = beginWrite()
        submitAsync(onFinish = { done.complete(Unit) }, block = block)
    }

    private fun <T> runWriteSync(fallback: T, block: (HubTransport) -> T): T {
        val done = beginWrite()
        return runtime.runObtainSyncOnControl(fallback, onFinish = { done.complete(Unit) }, block)
    }

    private fun <T> readAfterWrites(fallback: T, block: (HubTransport) -> T): T {
        if (runtime.closed.get()) return fallback
        if (!runtime.isControlThread()) {
            val settled = runCatching {
                writesSettled.get().get(READ_WAIT_TIMEOUT_MS, TimeUnit.MILLISECONDS)
            }
            if (settled.isFailure) {
                if (settled.exceptionOrNull() is InterruptedException) {
                    Thread.currentThread().interrupt()
                }
                return fallback
            }
            if (runtime.closed.get()) return fallback
        }
        val client = runtime.obtainClient() ?: return fallback
        return block(client)
    }

    private fun submitAsync(
        onFinish: (() -> Unit)? = null,
        block: (HubTransport) -> Unit,
    ) {
        if (runtime.closed.get()) {
            onFinish?.invoke()
            return
        }
        runtime.executeOnControl(onRejected = onFinish) {
            try {
                if (runtime.closed.get()) return@executeOnControl
                val client = runtime.obtainClient() ?: return@executeOnControl
                block(client)
            } finally {
                onFinish?.invoke()
            }
        }
    }

    private fun fetchPrefs(client: HubTransport, sync: Boolean = false): HubPrefs? = runCatching {
        HubConfigDecoder.decodePrefs(client.call("prefs").jsonObject)
    }
        .onFailure { err ->
            DiagLog.warn(DiagTopic.App, "zeta-hub ${if (sync) "同步" else ""}读取偏好设置失败：${err.message}")
        }
        .getOrNull()

    private fun writePrefs(
        client: HubTransport,
        params: JsonObject,
        sync: Boolean = false,
    ): Boolean = runCatching {
        client.call("prefs.set", params)
    }
        .onFailure { err ->
            DiagLog.warn(DiagTopic.App, "zeta-hub ${if (sync) "同步" else ""}写入偏好设置失败：${err.message}")
        }
        .isSuccess

    private fun fetchLocalClaude(
        client: HubTransport,
        backend: String,
        sync: Boolean = false,
    ): HubClaudeLocal? = runCatching {
        val params = buildJsonObject { put("backend", backend) }
        HubConfigDecoder.decodeLocal(client.call("claudecfg.local", params).jsonObject)
    }
        .onFailure { err ->
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub ${if (sync) "同步" else ""}读取本地 Claude 设置失败（$backend）：${err.message}",
            )
        }
        .getOrNull()

    private fun writeLocalClaude(
        client: HubTransport,
        backend: String,
        params: JsonObject,
        sync: Boolean = false,
    ): HubClaudeLocal? = runCatching {
        HubConfigDecoder.decodeLocal(client.call("claudecfg.setlocal", params).jsonObject)
    }
        .onFailure { err ->
            val detail = err.message ?: err.javaClass.simpleName
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub ${if (sync) "同步" else ""}写入本地 Claude 设置失败（$backend）：$detail",
            )
            if (!sync) notifyWriteError(detail)
        }
        .getOrNull()

    private fun postPrefsIfCurrent(expectedGen: Long, prefs: HubPrefs) {
        runtime.main.post {
            if (!runtime.closed.get()) {
                deviceSettings?.applyHubPrefs(prefs, expectedGen)
            }
        }
    }

    private fun postLocalClaudeIfCurrent(
        expectedGen: Long,
        backend: String,
        local: HubClaudeLocal,
    ) {
        runtime.main.post {
            if (!runtime.closed.get()) {
                deviceSettings?.applyHubClaudeLocal(backend, local, expectedGen)
            }
        }
    }

    private fun encodeSetLocalParams(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
        harness: String?,
    ): JsonObject =
        HubWireJson.encodeObject(
            ClaudeLocalSetParamsWire.serializer(),
            ClaudeLocalSetParamsWire(
                backend = backend,
                harness = harness?.let(Harnesses::normalize),
                autoCompact = autoCompact,
                compactPercent = if (clearCompactPercent) 0 else compactPercent,
                autoTitle = autoTitle,
            ),
        )

    private fun readyClient(): HubTransport {
        if (runtime.closed.get()) throw ServeError("zeta-hub config bridge is closed")
        return runCatching { runtime.obtainClientOrThrow() }
            .getOrElse { err -> throw ServeError(err.message ?: err.javaClass.simpleName) }
    }

    companion object {
        private const val MODELS_TIMEOUT_MS = 65_000L
        private const val NO_REFRESH_QUEUED = -1L
        private const val READ_WAIT_TIMEOUT_MS = 60_000L
    }
}
