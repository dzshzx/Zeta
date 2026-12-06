package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.SettingsWriteGenerations
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.claude.parseAgySettings
import com.dzshzx.zeta.core.claude.toJsonObject
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.wire.ClaudeLocalSetParamsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.atomic.AtomicLong
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/**
 * 合并进统一 [HubBridge] 的配置与偏好操作子模块：
 * - 所有设置写操作走 [HubBridgeRuntime] 单一有序控制写队列，与会话/设备写及对话打开天然有序；
 * - 复用 [com.dzshzx.zeta.core.DeviceSettingsStore.writeGens] 单一写代次防旧，不再私藏多套写代次计数器。
 */
internal class HubConfigOps(
    private val hub: ConversationHub,
    private val runtime: HubBridgeRuntime,
) : ConfigHubBridge {
    private val writeGens: SettingsWriteGenerations
        get() = hub.deviceSettings.writeGens

    private val queuedRefreshGen = AtomicLong(NO_REFRESH_QUEUED)

    fun onStarted() {
        if (!runtime.closed.get()) refreshPrefs()
    }

    override fun callCore(
        backend: String,
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): JsonElement? {
        val client = readyClient()
        val request = buildJsonObject {
            put("backend", backend)
            put("method", method)
            if (params.isNotEmpty()) put("params", params)
        }
        val result = runCatching {
            client.call("core", request, timeoutMs)
        }
            .getOrElse { err ->
                throw ServeError(err.message ?: err.javaClass.simpleName)
            }
        return result.takeUnless { it is JsonNull }
    }

    override fun fetchModels(backend: String, harness: String): HubModelChoices {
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

    override fun refreshPrefs() {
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

    override fun readPrefs(): HubPrefs? =
        runtime.runObtainSyncOnControl(null) { client -> fetchPrefs(client, sync = true) }

    override fun readAndSyncPrefs(): HubPrefs? {
        if (runtime.closed.get()) return null
        val expectedGen = writeGens.current(SettingsWriteGenerations.PREFS)
        val prefs =
            runtime.runObtainSyncOnControl(null) { client -> fetchPrefs(client, sync = true) }
                ?: return null
        postPrefsIfCurrent(expectedGen, prefs)
        return prefs
    }

    override fun setPrefs(patch: HubPrefsPatch) {
        if (runtime.closed.get() || patch.isEmpty) return
        writeGens.advance(SettingsWriteGenerations.PREFS)
        val params = HubConfigDecoder.encodePrefsPatch(patch)
        submitAsync { client -> writePrefs(client, params) }
    }

    override fun setPrefsSync(patch: HubPrefsPatch): Boolean {
        if (runtime.closed.get()) return false
        if (patch.isEmpty) return true
        writeGens.advance(SettingsWriteGenerations.PREFS)
        val params = HubConfigDecoder.encodePrefsPatch(patch)
        return runtime.runObtainSyncOnControl(false) { client ->
            writePrefs(client, params, sync = true)
        }
    }

    override fun refreshLocalClaude(backend: String) {
        if (runtime.closed.get()) return
        val expectedGen = writeGens.current(SettingsWriteGenerations.localClaude(backend))
        submitAsync { client ->
            val local = fetchLocalClaude(client, backend) ?: return@submitAsync
            postLocalClaudeIfCurrent(expectedGen, backend, local)
        }
    }

    override fun readLocalClaude(backend: String): HubClaudeLocal? =
        runtime.runObtainSyncOnControl(null) { client ->
            fetchLocalClaude(client, backend, sync = true)
        }

    override fun setLocalClaude(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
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
            )
        submitAsync { client ->
            val local = writeLocalClaude(client, backend, params) ?: return@submitAsync
            postLocalClaudeIfCurrent(expectedGen, backend, local)
        }
    }

    override fun setLocalClaudeSync(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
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
            )
        return runtime.runObtainSyncOnControl(null) { client ->
            writeLocalClaude(client, backend, params, sync = true)
        }
    }

    override fun setDefaultHarness(backend: String, harness: String, ifUnset: Boolean) {
        if (runtime.closed.get()) return
        val params = defaultHarnessParams(backend, harness, ifUnset)
        submitAsync { client -> writeDefaultHarness(client, backend, params) }
    }

    override fun setDefaultHarnessSync(backend: String, harness: String): Boolean {
        if (runtime.closed.get()) return false
        val params = defaultHarnessParams(backend, harness, ifUnset = false)
        return runtime.runObtainSyncOnControl(false) { client ->
            writeDefaultHarness(client, backend, params)
        }
    }

    override fun readAgySettings(backend: String): AgySettings =
        callAgySettings("claudecfg.agy.read", buildJsonObject { put("backend", backend) })

    override fun updateAgySettings(backend: String, patch: AgySettingsPatch): AgySettings =
        callAgySettings(
            "claudecfg.agy.update",
            buildJsonObject {
                put("backend", backend)
                put("patch", patch.toJsonObject())
            },
        )

    override fun close() = runtime.close()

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
    ): Boolean = runCatching {
        client.call("device.setharness", params)
        true
    }
        .onFailure { err ->
            DiagLog.warn(DiagTopic.App, "zeta-hub 写入默认工具失败（$backend）：${err.message}")
        }
        .getOrDefault(false)

    private fun callAgySettings(method: String, params: JsonObject): AgySettings {
        val client = readyClient()
        val raw = runCatching {
            client.call(method, params, AGY_SETTINGS_TIMEOUT_MS)
        }
            .getOrElse { err ->
                throw ServeError(err.message ?: err.javaClass.simpleName)
            }
        val obj = raw as? JsonObject ?: throw ServeError(Strings.coreConfigBadReply(method))
        return parseAgySettings(obj)
    }

    private fun tryQueuePrefsRefresh(gen: Long): Boolean {
        while (true) {
            val current = queuedRefreshGen.get()
            if (current >= gen) return false
            if (queuedRefreshGen.compareAndSet(current, gen)) return true
        }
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
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub ${if (sync) "同步" else ""}写入本地 Claude 设置失败（$backend）：${err.message}",
            )
        }
        .getOrNull()

    private fun postPrefsIfCurrent(expectedGen: Long, prefs: HubPrefs) {
        runtime.main.post {
            if (!runtime.closed.get()) {
                hub.applyHubPrefs(prefs, expectedGen)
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
                hub.applyHubClaudeLocal(backend, local, expectedGen)
            }
        }
    }

    private fun encodeSetLocalParams(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ): JsonObject =
        HubWireJson.encodeObject(
            ClaudeLocalSetParamsWire.serializer(),
            ClaudeLocalSetParamsWire(
                backend = backend,
                autoCompact = autoCompact,
                compactPercent = if (clearCompactPercent) 0 else compactPercent,
                autoTitle = autoTitle,
            ),
        )

    private fun readyClient(): HubTransport {
        if (runtime.closed.get()) throw ServeError("zeta-hub config bridge is closed")
        return runtime.obtainClient() ?: throw ServeError("zeta-hub client unavailable")
    }

    companion object {
        private const val MODELS_TIMEOUT_MS = 65_000L
        private const val AGY_SETTINGS_TIMEOUT_MS = 65_000L
        private const val NO_REFRESH_QUEUED = -1L
    }
}
