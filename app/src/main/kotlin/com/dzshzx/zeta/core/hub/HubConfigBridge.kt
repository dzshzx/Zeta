package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.claude.parseAgySettings
import com.dzshzx.zeta.core.claude.toJsonObject
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.stringList
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/** 从 `zeta-hub` 的 `claudecfg.local` 返回的单台设备本地 Claude 设置。 */
data class HubClaudeLocal(
    val autoCompact: Boolean,
    val compactPercent: Int?,
    val autoTitle: Boolean,
    val cwd: String,
)

/** 从 `zeta-hub` 的 `claudecfg.models` 返回的单个模型选项（对应 `hub/chat.ModelChoice`）。 */
@Immutable
data class HubModelChoice(
    val value: String,
    val label: String,
    val id: String = "",
    val older: Boolean = false,
    val effortLevels: List<String>? = null,
    val orchestrator: Boolean = false,
    val preset: String = "",
) {
    /** Orchestrator 二级菜单短名（如 `"Neon"`）；缺省回退 [label]。 */
    val presetLabel: String
        get() = preset.ifEmpty { label }
}

/** 从 `zeta-hub` 的 `claudecfg.models` 返回的模型来源与清单。 */
@Immutable
data class HubModelChoices(
    val source: String,
    val models: List<HubModelChoice>,
) {
    val isHarness: Boolean
        get() = source == SOURCE_HARNESS

    val isRelay: Boolean
        get() = source == SOURCE_RELAY

    val isUnknown: Boolean
        get() = source == SOURCE_UNKNOWN

    companion object {
        const val SOURCE_HARNESS = "harness"
        const val SOURCE_RELAY = "relay"
        const val SOURCE_UNKNOWN = "unknown"

        val UNKNOWN = HubModelChoices(source = SOURCE_UNKNOWN, models = emptyList())
    }
}

/** 配置页、模型清单与新对话默认值和 Go 共用中枢（`zeta-hub`）之间的命令通道抽象，便于单测替换。 */
interface ConfigHubBridge {
    /** 将 `config.*` / `system.*` / `diag.*` 请求经 `zeta-hub` 的 `core` RPC 转发到设备 [backend]。 */
    fun callCore(
        backend: String,
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): JsonElement?

    /** 拉取设备 [backend] 指定 [harness] 的模型来源与清单（`claudecfg.models`）。 */
    fun fetchModels(backend: String, harness: String): HubModelChoices

    /** 读取设备 [backend] 的本地 Claude 设置（`claudecfg.local`）并投射到 [com.dzshzx.zeta.core.Settings]。 */
    fun refreshLocalClaude(backend: String)

    /** 写入设备 [backend] 的本地 Claude 设置（`claudecfg.setlocal`）。 */
    fun setLocalClaude(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
    )

    /** 写入设备 [backend] 的新对话默认工具（`device.setharness`）。 */
    fun setDefaultHarness(backend: String, harness: String)

    /** 读取设备 [backend] 的 Antigravity 高级设置（`claudecfg.agy.read`）。 */
    fun readAgySettings(backend: String): AgySettings

    /** 按类型化补丁局部更新设备 [backend] 的 Antigravity 高级设置（`claudecfg.agy.update`）。 */
    fun updateAgySettings(backend: String, patch: AgySettingsPatch): AgySettings

    fun close()

    companion object {
        private val FORWARDED_PREFIXES =
            listOf("config.", "system.", "diag.", "storage.", "images.")
        private val FORWARDED_EXACT =
            setOf("sessions.image", "sessions.export", "sessions.lookup", "conv.image")

        /** 是否属于 `hub/mobile` `core` 路由允许透传给远端设备核心的方法。 */
        fun isForwardable(method: String): Boolean =
            method in FORWARDED_EXACT || FORWARDED_PREFIXES.any { method.startsWith(it) }
    }
}

/**
 * 将 Android 配置页（Claude Code / Antigravity 配置、新对话默认值、模型清单与本地 Claude 设置）桥接到 Go 共用中枢 `zeta-hub`：
 * - `config.*` / `system.*` / `diag.*`、`storage.*`、`images.*` 等核心方法经 `core` RPC 转发；
 * - 模型清单走 `claudecfg.models`，Antigravity 高级设置走 `claudecfg.agy.read` / `claudecfg.agy.update`，
 *   自动压缩/自动标题走 `claudecfg.local` / `claudecfg.setlocal`，默认工具走 `device.setharness`。
 */
class HubConfigBridge(
    private val hub: ConversationHub,
    private val clientProvider: () -> ZetaHubClient,
) : ConfigHubBridge {
    private val main = MainHandler()
    private val closed = AtomicBoolean(false)
    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-config").apply { isDaemon = true }
    }

    private val binding = HubClientBinding(closed, clientProvider)

    /** 记下已创建的 [client]（幂等，不主动拉起子进程）。 */
    fun bindClient(client: ZetaHubClient) = binding.bind(client)

    /** 等待已排队的异步配置 RPC 执行完毕（供测试确定性等待）。 */
    fun flush(timeoutMs: Long = 10_000L) {
        if (closed.get()) return
        runCatching { rpcExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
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

    override fun refreshLocalClaude(backend: String) {
        if (closed.get()) return
        runCatching {
            rpcExecutor.execute {
                val client = binding.obtain() ?: return@execute
                val params = buildJsonObject { put("backend", backend) }
                val raw =
                    runCatching { client.call("claudecfg.local", params).jsonObject }
                        .onFailure { err ->
                            DiagLog.warn(
                                DiagTopic.App,
                                "zeta-hub 读取本地 Claude 设置失败（$backend）：${err.message}",
                            )
                        }
                        .getOrNull() ?: return@execute
                val local = HubConfigDecoder.decodeLocal(raw)
                main.post { applyLocalClaude(backend, local) }
            }
        }
    }

    override fun setLocalClaude(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ) {
        if (closed.get()) return
        applyLocalPatchToSettings(
            backend,
            autoCompact,
            compactPercent,
            clearCompactPercent,
            autoTitle,
        )
        val params = buildJsonObject {
            put("backend", backend)
            autoCompact?.let { put("autoCompact", it) }
            when {
                clearCompactPercent -> put("compactPercent", 0)
                compactPercent != null -> put("compactPercent", compactPercent)
            }
            autoTitle?.let { put("autoTitle", it) }
        }
        runCatching {
            rpcExecutor.execute {
                val client = binding.obtain() ?: return@execute
                val raw =
                    runCatching { client.call("claudecfg.setlocal", params).jsonObject }
                        .onFailure { err ->
                            DiagLog.warn(
                                DiagTopic.App,
                                "zeta-hub 写入本地 Claude 设置失败（$backend）：${err.message}",
                            )
                        }
                        .getOrNull() ?: return@execute
                val local = HubConfigDecoder.decodeLocal(raw)
                main.post { applyLocalClaude(backend, local) }
            }
        }
    }

    override fun setDefaultHarness(backend: String, harness: String) {
        if (closed.get()) return
        val normalized = Harnesses.normalize(harness)
        hub.settings.withoutHubSync { hub.settings.setDefaultHarness(backend, normalized) }
        val params = buildJsonObject {
            put("id", backend)
            put("harness", normalized)
        }
        runCatching {
            rpcExecutor.execute {
                val client = binding.obtain() ?: return@execute
                runCatching { client.call("device.setharness", params) }
                    .onFailure { err ->
                        DiagLog.warn(
                            DiagTopic.App,
                            "zeta-hub 写入默认工具失败（$backend）：${err.message}",
                        )
                    }
            }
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

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        binding.unbind()
        rpcExecutor.shutdownNow()
    }

    private fun applyLocalPatchToSettings(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ) {
        hub.settings.withoutHubSync {
            val claude = hub.settings.claude(backend)
            autoCompact?.let { claude.autoCompact = it }
            if (clearCompactPercent) claude.autoCompactPercent = null
            else if (compactPercent != null) claude.autoCompactPercent = compactPercent
            autoTitle?.let { claude.autoTitle = it }
        }
    }

    private fun applyLocalClaude(backend: String, local: HubClaudeLocal) {
        if (closed.get()) return
        hub.settings.withoutHubSync {
            val claude = hub.settings.claude(backend)
            claude.autoCompact = local.autoCompact
            claude.autoCompactPercent = local.compactPercent
            claude.autoTitle = local.autoTitle
        }
    }

    private fun readyClient(): ZetaHubClient {
        if (closed.get()) throw ServeError("zeta-hub config bridge is closed")
        val client =
            runCatching(clientProvider).getOrElse { err ->
                throw ServeError(err.message ?: err.javaClass.simpleName)
            }
        binding.bind(client)
        return client
    }

    companion object {
        private const val MODELS_TIMEOUT_MS = 65_000L
        private const val AGY_SETTINGS_TIMEOUT_MS = 65_000L
    }
}

/** 解码 `claudecfg.local`、`claudecfg.models` 与 `devices` 中的配置相关字段。 */
internal object HubConfigDecoder {
    fun decodeLocal(obj: JsonObject): HubClaudeLocal {
        val rawPercent = obj.int("compactPercent") ?: 0
        return HubClaudeLocal(
            autoCompact = obj.flag("autoCompact"),
            compactPercent = rawPercent.takeIf { it in 1..100 },
            autoTitle = obj.flag("autoTitle"),
            cwd = obj.str("cwd").orEmpty(),
        )
    }

    fun decodeModels(obj: JsonObject): HubModelChoices {
        val source = obj.str("source").orEmpty().ifEmpty { HubModelChoices.SOURCE_UNKNOWN }
        val array = obj["models"] as? JsonArray
        val models = ArrayList<HubModelChoice>(array?.size ?: 0)
        for (item in array.orEmpty()) {
            val row = item as? JsonObject ?: continue
            val value = row.str("value").orEmpty()
            val id = row.str("id").orEmpty()
            if (value.isEmpty() && id.isEmpty()) continue
            val label = row.str("label").orEmpty().ifEmpty { id.ifEmpty { value } }
            val effortLevels =
                if (row["effortLevels"] is JsonArray) row.stringList("effortLevels") else null
            models +=
                HubModelChoice(
                    value = value.ifEmpty { id },
                    label = label,
                    id = id,
                    older = row.flag("older"),
                    effortLevels = effortLevels,
                    orchestrator = row.flag("orchestrator"),
                    preset = row.str("preset").orEmpty(),
                )
        }
        return HubModelChoices(source = source, models = models)
    }

    fun decodeDeviceHarnesses(array: JsonArray): Map<String, String> {
        val out = LinkedHashMap<String, String>()
        for (item in array) {
            val obj = item as? JsonObject ?: continue
            val id = obj.str("id")?.takeIf { it.isNotEmpty() } ?: continue
            val harness = obj.str("default_harness")?.takeIf { it.isNotEmpty() } ?: continue
            if (id == Backends.LOCAL || id.isNotEmpty()) {
                out[id] = Harnesses.normalize(harness)
            }
        }
        return out
    }
}
