package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.claude.parseAgySettings
import com.dzshzx.zeta.core.claude.toJsonObject
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.stringList
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/** 从 `zeta-hub` 的 `prefs` 返回的中枢偏好项（含只读的当前排序，写排序走 `sort`）。 */
data class HubPrefs(
    val dark: Boolean?,
    val autoLoadRemoteImages: Boolean,
    val autoUpdateCheck: Boolean,
    val updateCheckedAt: Long,
    val updateNotified: Int,
    val sessionSort: SessionSort,
)

/** 发往 `zeta-hub` `prefs.set` 的局部更新补丁；[darkSet]=true 且 [dark]=null 表示清空回跟随系统。 */
data class HubPrefsPatch(
    val darkSet: Boolean = false,
    val dark: Boolean? = null,
    val autoLoadRemoteImages: Boolean? = null,
    val autoUpdateCheck: Boolean? = null,
    val updateCheckedAt: Long? = null,
    val updateNotified: Int? = null,
) {
    val isEmpty: Boolean
        get() =
            !darkSet &&
                autoLoadRemoteImages == null &&
                autoUpdateCheck == null &&
                updateCheckedAt == null &&
                updateNotified == null
}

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
    /**
     * 完整 ID [id] 给人看的名字（中枢的 `chat.ReadableModel`：claude-opus-5-5 是 Opus 5.5，认不出时同 ID）；没有完整 ID 时为空。
     */
    val idName: String = "",
    val older: Boolean = false,
    val effortLevels: List<String>? = null,
    val orchestrator: Boolean = false,
    val preset: String = "",
) {
    /**
     * 按模型说是哪个模型时给人看的名字（按模型存的思考强度、主机那一行的默认模型）：中转（[relay]）用叫法 [label]；否则用中枢给的 [idName]，认不出完整 ID（和 ID
     * 一样或没有）时用 [label]。
     */
    fun shownName(relay: Boolean): String =
        if (!relay && idName.isNotEmpty() && idName != id) idName else label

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

    /** 完整模型 ID [id] 给人看的名字：清单里有这个 ID 时照那一项的 [HubModelChoice.shownName]，没有时照原样。 */
    fun idName(id: String): String = models.firstOrNull { it.id == id }?.shownName(isRelay) ?: id

    companion object {
        const val SOURCE_HARNESS = "harness"
        const val SOURCE_RELAY = "relay"
        const val SOURCE_UNKNOWN = "unknown"

        val UNKNOWN = HubModelChoices(source = SOURCE_UNKNOWN, models = emptyList())
    }
}

/** 配置页、用户偏好、模型清单与新对话默认值和 Go 共用中枢（`zeta-hub`）之间的命令通道抽象，便于单测替换。 */
interface ConfigHubBridge {
    /**
     * 将核心方法 [method] 经 `zeta-hub` 的 `core` RPC 转发到设备 [backend]（能转哪些见 hub/mobile/routes.go 的
     * `forwarded`）。
     */
    fun callCore(
        backend: String,
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): JsonElement?

    /** 拉取设备 [backend] 指定 [harness] 的模型来源与清单（`claudecfg.models`）。 */
    fun fetchModels(backend: String, harness: String): HubModelChoices

    /** 异步拉取中枢偏好项（`prefs`）并投射到 [ConversationHub]。 */
    fun refreshPrefs()

    /** 同步读取中枢偏好项（`prefs`，供备份与自动检查更新在后台线程调用）。 */
    fun readPrefs(): HubPrefs?

    /** 同步读取中枢偏好项（`prefs`），若期间无新的写入则在主线程投射到 [ConversationHub]（供自动检查更新调用）。 */
    fun readAndSyncPrefs(): HubPrefs?

    /** 异步局部更新中枢偏好项（`prefs.set`）。 */
    fun setPrefs(patch: HubPrefsPatch)

    /** 同步局部更新中枢偏好项（`prefs.set`，供备份导入在后台线程调用）。 */
    fun setPrefsSync(patch: HubPrefsPatch): Boolean

    /** 异步读取设备 [backend] 的本地 Claude 设置（`claudecfg.local`）并投射到 [ConversationHub]。 */
    fun refreshLocalClaude(backend: String)

    /** 同步读取设备 [backend] 的本地 Claude 设置（`claudecfg.local`，供备份在后台线程调用）。 */
    fun readLocalClaude(backend: String): HubClaudeLocal?

    /** 异步写入设备 [backend] 的本地 Claude 设置（`claudecfg.setlocal`）。 */
    fun setLocalClaude(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
    )

    /** 同步写入设备 [backend] 的本地 Claude 设置（`claudecfg.setlocal`，供备份导入在后台线程调用）。 */
    fun setLocalClaudeSync(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
    ): HubClaudeLocal?

    /** 写入设备 [backend] 的新对话默认工具（`device.setharness`）；[ifUnset] 为真时仅在该设备尚未显式配置过时写入。 */
    fun setDefaultHarness(backend: String, harness: String, ifUnset: Boolean = false)

    /** 同步写入设备 [backend] 的新对话默认工具（`device.setharness`，供备份导入在后台线程调用）。 */
    fun setDefaultHarnessSync(backend: String, harness: String): Boolean

    /** 读取设备 [backend] 的 Antigravity 高级设置（`claudecfg.agy.read`）。 */
    fun readAgySettings(backend: String): AgySettings

    /** 按类型化补丁局部更新设备 [backend] 的 Antigravity 高级设置（`claudecfg.agy.update`）。 */
    fun updateAgySettings(backend: String, patch: AgySettingsPatch): AgySettings

    fun close()
}

/**
 * 将 Android 配置页与中枢偏好（深浅色、网络图、更新检查、模型清单、本地 Claude 选项与默认工具）桥接到 Go 共用中枢 `zeta-hub`：
 * - 核心方法经 `core` RPC 转发（能转哪些见 hub/mobile/routes.go 的 `forwarded`）；
 * - 用户偏好走 `prefs` / `prefs.set`，自动压缩/自动标题走 `claudecfg.local` / `claudecfg.setlocal`，默认工具走
 *   `device.setharness`，模型清单走 `claudecfg.models`，Antigravity 高级设置走 `claudecfg.agy.read` /
 *   `claudecfg.agy.update`。
 */
class HubConfigBridge(
    private val hub: ConversationHub,
    private val clientProvider: () -> ZetaHubClient,
) : ConfigHubBridge {
    private val main = MainHandler()
    private val closed = AtomicBoolean(false)
    private val prefsWriteGen = AtomicLong(0L)
    private val localClaudeWriteGen = AtomicLong(0L)
    private val queuedRefreshGen = AtomicLong(NO_REFRESH_QUEUED)
    private val pendingWrites = AtomicInteger(0)
    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-config").apply { isDaemon = true }
    }

    private val childObserver =
        object : ZetaHubClient.ChildObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get()) refreshPrefs()
            }
        }

    private val binding = HubClientBinding(closed, clientProvider, childObserver)

    /** 记下已创建的 [client]（幂等，不主动拉起子进程）。 */
    fun bindClient(client: ZetaHubClient) = binding.bind(client)

    /** 等待已排队的异步配置 RPC 执行完毕（供测试确定性等待）。 */
    fun flush(timeoutMs: Long = 10_000L) {
        if (closed.get()) return
        runCatching { rpcExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
    }

    /** 等待在途配置写操作执行完毕；无写操作排队时直接返回，不碰执行器。 */
    fun flushPendingWrites(timeoutMs: Long = 10_000L) {
        if (closed.get() || pendingWrites.get() == 0) return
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

    override fun refreshPrefs() {
        if (closed.get()) return
        val expectedGen = prefsWriteGen.get()
        if (!tryQueuePrefsRefresh(expectedGen)) return
        submitAsync(
            onFinish = { queuedRefreshGen.compareAndSet(expectedGen, NO_REFRESH_QUEUED) },
        ) { client ->
            val prefs = fetchPrefs(client) ?: return@submitAsync
            postPrefsIfCurrent(expectedGen, prefs)
        }
    }

    override fun readPrefs(): HubPrefs? =
        runSync(null) { client -> fetchPrefs(client, sync = true) }

    override fun readAndSyncPrefs(): HubPrefs? {
        if (closed.get()) return null
        val expectedGen = prefsWriteGen.get()
        val prefs = runSync(null) { client -> fetchPrefs(client, sync = true) } ?: return null
        postPrefsIfCurrent(expectedGen, prefs)
        return prefs
    }

    override fun setPrefs(patch: HubPrefsPatch) {
        if (closed.get() || patch.isEmpty) return
        prefsWriteGen.incrementAndGet()
        val params = HubConfigDecoder.encodePrefsPatch(patch)
        submitAsync(trackWrite = true) { client -> writePrefs(client, params) }
    }

    override fun setPrefsSync(patch: HubPrefsPatch): Boolean {
        if (closed.get()) return false
        if (patch.isEmpty) return true
        prefsWriteGen.incrementAndGet()
        val params = HubConfigDecoder.encodePrefsPatch(patch)
        return runSync(false, trackWrite = true) { client ->
            writePrefs(client, params, sync = true)
        }
    }

    override fun refreshLocalClaude(backend: String) {
        if (closed.get()) return
        val expectedGen = localClaudeWriteGen.get()
        submitAsync { client ->
            val local = fetchLocalClaude(client, backend) ?: return@submitAsync
            postLocalClaudeIfCurrent(expectedGen, backend, local)
        }
    }

    override fun readLocalClaude(backend: String): HubClaudeLocal? =
        runSync(null) { client -> fetchLocalClaude(client, backend, sync = true) }

    override fun setLocalClaude(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ) {
        if (closed.get()) return
        val expectedGen = localClaudeWriteGen.incrementAndGet()
        val params =
            encodeSetLocalParams(
                backend,
                autoCompact,
                compactPercent,
                clearCompactPercent,
                autoTitle,
            )
        submitAsync(trackWrite = true) { client ->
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
        if (closed.get()) return null
        localClaudeWriteGen.incrementAndGet()
        val params =
            encodeSetLocalParams(
                backend,
                autoCompact,
                compactPercent,
                clearCompactPercent,
                autoTitle,
            )
        return runSync(null, trackWrite = true) { client ->
            writeLocalClaude(client, backend, params, sync = true)
        }
    }

    override fun setDefaultHarness(backend: String, harness: String, ifUnset: Boolean) {
        if (closed.get()) return
        val normalized = Harnesses.normalize(harness)
        val params = buildJsonObject {
            put("id", backend)
            put("harness", normalized)
            if (ifUnset) put("if_unset", true)
        }
        submitAsync(trackWrite = true) { client ->
            runCatching { client.call("device.setharness", params) }
                .onFailure { err ->
                    DiagLog.warn(
                        DiagTopic.App,
                        "zeta-hub 写入默认工具失败（$backend）：${err.message}",
                    )
                }
        }
    }

    override fun setDefaultHarnessSync(backend: String, harness: String): Boolean {
        if (closed.get()) return false
        val normalized = Harnesses.normalize(harness)
        val params = buildJsonObject {
            put("id", backend)
            put("harness", normalized)
        }
        return runSync(false, trackWrite = true) { client ->
            runCatching {
                    client.call("device.setharness", params)
                    true
                }
                .onFailure { err ->
                    DiagLog.warn(
                        DiagTopic.App,
                        "zeta-hub 写入默认工具失败（$backend）：${err.message}",
                    )
                }
                .getOrDefault(false)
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

    private fun tryQueuePrefsRefresh(gen: Long): Boolean {
        while (true) {
            val current = queuedRefreshGen.get()
            if (current >= gen) return false
            if (queuedRefreshGen.compareAndSet(current, gen)) return true
        }
    }

    private fun submitAsync(
        trackWrite: Boolean = false,
        onFinish: (() -> Unit)? = null,
        block: (ZetaHubClient) -> Unit,
    ) {
        if (closed.get()) {
            onFinish?.invoke()
            return
        }
        if (trackWrite) pendingWrites.incrementAndGet()
        val submitted = runCatching {
            rpcExecutor.execute {
                try {
                    if (closed.get()) return@execute
                    val client = binding.obtain() ?: return@execute
                    block(client)
                } finally {
                    onFinish?.invoke()
                    if (trackWrite) pendingWrites.decrementAndGet()
                }
            }
        }
        if (submitted.isFailure) {
            onFinish?.invoke()
            if (trackWrite) pendingWrites.decrementAndGet()
        }
    }

    private fun <T> runSync(
        fallback: T,
        trackWrite: Boolean = false,
        block: (ZetaHubClient) -> T,
    ): T {
        if (closed.get()) return fallback
        if (trackWrite) pendingWrites.incrementAndGet()
        val future = runCatching {
            rpcExecutor.submit<T> {
                try {
                    if (closed.get()) return@submit fallback
                    val client = binding.obtain() ?: return@submit fallback
                    block(client)
                } finally {
                    if (trackWrite) pendingWrites.decrementAndGet()
                }
            }
        }
            .getOrElse {
                if (trackWrite) pendingWrites.decrementAndGet()
                return fallback
            }
        return runCatching { future.get() }
            .getOrElse {
                if (it is InterruptedException) Thread.currentThread().interrupt()
                fallback
            }
    }

    private fun fetchPrefs(client: ZetaHubClient, sync: Boolean = false): HubPrefs? = runCatching {
        HubConfigDecoder.decodePrefs(client.call("prefs").jsonObject)
    }
        .onFailure { err ->
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub ${if (sync) "同步" else ""}读取偏好设置失败：${err.message}",
            )
        }
        .getOrNull()

    private fun writePrefs(
        client: ZetaHubClient,
        params: JsonObject,
        sync: Boolean = false,
    ): Boolean = runCatching {
        client.call("prefs.set", params)
    }
        .onFailure { err ->
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub ${if (sync) "同步" else ""}写入偏好设置失败：${err.message}",
            )
        }
        .isSuccess

    private fun fetchLocalClaude(
        client: ZetaHubClient,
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
        client: ZetaHubClient,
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
        main.post {
            if (!closed.get() && prefsWriteGen.get() == expectedGen) {
                hub.applyHubPrefs(prefs)
            }
        }
    }

    private fun postLocalClaudeIfCurrent(
        expectedGen: Long,
        backend: String,
        local: HubClaudeLocal,
    ) {
        main.post {
            if (!closed.get() && localClaudeWriteGen.get() == expectedGen) {
                hub.applyHubClaudeLocal(backend, local)
            }
        }
    }

    private fun encodeSetLocalParams(
        backend: String,
        autoCompact: Boolean?,
        compactPercent: Int?,
        clearCompactPercent: Boolean,
        autoTitle: Boolean?,
    ): JsonObject = buildJsonObject {
        put("backend", backend)
        autoCompact?.let { put("autoCompact", it) }
        when {
            clearCompactPercent -> put("compactPercent", 0)
            compactPercent != null -> put("compactPercent", compactPercent)
        }
        autoTitle?.let { put("autoTitle", it) }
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
        private const val NO_REFRESH_QUEUED = -1L
    }
}

/** 解码 `prefs`、`claudecfg.local` 与 `claudecfg.models` 中的配置相关字段。 */
internal object HubConfigDecoder {
    fun decodePrefs(obj: JsonObject): HubPrefs {
        val dark = (obj["dark"] as? JsonPrimitive)?.takeUnless { it.isString }?.booleanOrNull
        val autoUpdate =
            (obj["auto_update_check"] as? JsonPrimitive)?.takeUnless { it.isString }?.booleanOrNull
                ?: true
        return HubPrefs(
            dark = dark,
            autoLoadRemoteImages = obj.flag("auto_load_remote_images"),
            autoUpdateCheck = autoUpdate,
            updateCheckedAt = obj.long("update_checked_at") ?: 0L,
            updateNotified = obj.int("update_notified") ?: 0,
            sessionSort = SessionSort.of(obj.str("session_sort")),
        )
    }

    fun encodePrefsPatch(patch: HubPrefsPatch): JsonObject = buildJsonObject {
        if (patch.darkSet) {
            if (patch.dark == null) put("dark", JsonNull) else put("dark", patch.dark)
        }
        patch.autoLoadRemoteImages?.let { put("auto_load_remote_images", it) }
        patch.autoUpdateCheck?.let { put("auto_update_check", it) }
        patch.updateCheckedAt?.let { put("update_checked_at", it) }
        patch.updateNotified?.let { put("update_notified", it) }
    }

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
                    idName = row.str("idName").orEmpty(),
                    older = row.flag("older"),
                    effortLevels = effortLevels,
                    orchestrator = row.flag("orchestrator"),
                    preset = row.str("preset").orEmpty(),
                )
        }
        return HubModelChoices(source = source, models = models)
    }
}
