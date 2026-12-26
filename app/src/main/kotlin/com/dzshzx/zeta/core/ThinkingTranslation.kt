package com.dzshzx.zeta.core

import android.os.Looper
import androidx.annotation.VisibleForTesting
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.i18n.Strings
import java.net.URI
import java.security.MessageDigest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.selects.select

/** `system.translate_thinking` / `system.test_thinking_translate` 的短护栏超时（ms，避免继承默认 7 分钟超时）。 */
const val THINKING_TRANSLATE_TIMEOUT_MS = 50_000L

/** `system.set_settings` 中思维链翻译写补丁（[apiKey]：`null` 保持不变，`""` 清空已存密钥，非空写入新密钥）。 */
@Immutable
data class ThinkingTranslatePatch(
    val enabled: Boolean? = null,
    val baseUrl: String? = null,
    val model: String? = null,
    val reasoningEffort: String? = null,
    val apiKey: String? = null,
)

/** `system.translate_thinking` 的 RPC 返回结果。 */
@Immutable
data class ThinkingTranslateReply(
    val status: String,
    val translation: String = "",
    val reason: String = "",
)

/** `system.test_thinking_translate` 的 RPC 返回结果。 */
@Immutable
data class ThinkingTranslateTestReply(
    val ok: Boolean,
    val error: String = "",
)

/** OpenAI 兼容端点配置（思维链翻译与 FastGUI 端点）共享的校验、源站归一化与三态密钥规则。 */
internal object OpenAiEndpointRules {
    private const val MAX_MODEL_LEN = 200

    private fun parseValidHttpUri(raw: String): URI? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.any { it.isWhitespace() || it.isISOControl() }) {
            return null
        }
        val uri = runCatching { URI(trimmed) }.getOrNull() ?: return null
        val scheme = uri.scheme?.lowercase() ?: return null
        return uri.takeIf {
            (scheme == "http" || scheme == "https") &&
                !uri.host.isNullOrEmpty() &&
                !uri.rawAuthority.isNullOrEmpty() &&
                uri.rawUserInfo == null &&
                uri.rawQuery == null &&
                uri.rawFragment == null
        }
    }

    /** 校验 OpenAI 兼容端点 Base URL：仅允许 http/https、非空 Host、无 userinfo、无查询参数或片段、无空白或控制字符。 */
    fun validBaseUrl(raw: String): Boolean = parseValidHttpUri(raw) != null

    /** 校验模型名：非空、`<= 200` 字符且不含空白或控制字符。 */
    fun validModel(raw: String): Boolean {
        val trimmed = raw.trim()
        return trimmed.isNotEmpty() &&
            trimmed.length <= MAX_MODEL_LEN &&
            trimmed.none { it.isWhitespace() || it.isISOControl() }
    }

    /** 校验 API Key：允许为空，非空经 trim 后不含空白或控制字符。 */
    fun validApiKey(raw: String): Boolean {
        val trimmed = raw.trim()
        return trimmed.none { it.isWhitespace() || it.isISOControl() }
    }

    /** 规范化源站（`scheme://host[:port]`，标准化大小写并剥离 http:80 / https:443 默认端口）。 */
    fun normalizedOrigin(raw: String): String? {
        val uri = parseValidHttpUri(raw) ?: return null
        val scheme = uri.scheme?.lowercase() ?: return null
        val host = uri.host?.lowercase()?.takeIf { it.isNotEmpty() } ?: return null
        val defaultPort = if (scheme == "https") 443 else 80
        val port = if (uri.port > 0 && uri.port != defaultPort) ":${uri.port}" else ""
        val hostPart = if (':' in host && !host.startsWith("[")) "[$host]" else host
        return "$scheme://$hostPart$port"
    }

    /** 当远端已有密钥记录且草稿与已存 Base URL 源站不同（或已存 URL 不可解析）时返回 true。 */
    fun originChanged(draftBaseUrl: String, savedBaseUrl: String, savedHasKey: Boolean): Boolean {
        if (!savedHasKey) return false
        val draftUrl = draftBaseUrl.trim()
        if (draftUrl.isEmpty()) return false
        val draftOrigin = normalizedOrigin(draftUrl) ?: return false
        val savedOrigin = normalizedOrigin(savedBaseUrl) ?: return true
        return draftOrigin != savedOrigin
    }

    /** 源站变更且既未输入新密钥也未显式清除旧密钥时，需要用户明确选择操作。 */
    fun needsOriginKeyAction(
        draftBaseUrl: String,
        savedBaseUrl: String,
        savedHasKey: Boolean,
        apiKey: String,
        clearApiKey: Boolean,
    ): Boolean =
        originChanged(draftBaseUrl, savedBaseUrl, savedHasKey) &&
            apiKey.trim().isEmpty() &&
            !clearApiKey

    /** 三态密钥参数：非空传 trim 后新密钥；显式清除传 `""`；否则传 `null`（省略键，同源站沿用已存密钥）。 */
    fun triStateApiKey(apiKey: String, clearApiKey: Boolean): String? {
        val key = apiKey.trim()
        return when {
            key.isNotEmpty() -> key
            clearApiKey -> ""
            else -> null
        }
    }
}

/** 思维链翻译配置页草稿：保存前不改主机配置，密钥不回显已存值，支持清除与源站变更防护。 */
@Immutable
data class ThinkingTranslateDraft(
    val enabled: Boolean = false,
    val baseUrl: String = "",
    val model: String = "",
    val reasoningEffort: String = "",
    val apiKey: String = "",
    val clearApiKey: Boolean = false,
) {
    fun normalizedBaseUrl(): String = baseUrl.trim()

    fun normalizedModel(): String = model.trim()

    fun normalizedReasoningEffort(): String = reasoningEffort.trim()

    fun normalizedApiKey(): String = apiKey.trim()

    fun originChanged(savedBaseUrl: String, savedHasKey: Boolean): Boolean =
        OpenAiEndpointRules.originChanged(baseUrl, savedBaseUrl, savedHasKey)

    fun needsOriginKeyAction(savedBaseUrl: String, savedHasKey: Boolean): Boolean =
        OpenAiEndpointRules.needsOriginKeyAction(
            baseUrl,
            savedBaseUrl,
            savedHasKey,
            apiKey,
            clearApiKey,
        )

    fun problem(savedBaseUrl: String, savedHasKey: Boolean): String? {
        val url = normalizedBaseUrl()
        val m = normalizedModel()
        val effort = normalizedReasoningEffort()
        val key = normalizedApiKey()
        return when {
            enabled && url.isEmpty() -> Strings.settingsThinkingTranslateErrBaseUrlRequired()
            url.isNotEmpty() && !validBaseUrl(url) ->
                Strings.settingsThinkingTranslateErrBaseUrlInvalid()
            enabled && m.isEmpty() -> Strings.settingsThinkingTranslateErrModelRequired()
            m.isNotEmpty() && !validModel(m) -> Strings.settingsThinkingTranslateErrModelInvalid()
            !validReasoningEffort(effort) -> Strings.settingsThinkingTranslateErrEffortInvalid()
            !validApiKey(key) -> Strings.settingsThinkingTranslateErrKeyInvalid()
            needsOriginKeyAction(savedBaseUrl, savedHasKey) ->
                Strings.settingsThinkingTranslateOriginChangedWarning()
            else -> null
        }
    }

    fun canTest(savedBaseUrl: String, savedHasKey: Boolean): Boolean {
        val url = normalizedBaseUrl()
        val m = normalizedModel()
        val effort = normalizedReasoningEffort()
        val key = normalizedApiKey()
        return validBaseUrl(url) &&
            validModel(m) &&
            validReasoningEffort(effort) &&
            validApiKey(key) &&
            !needsOriginKeyAction(savedBaseUrl, savedHasKey)
    }

    /** 构造 `system.set_settings` 补丁：未输入新密钥且未选择清除时省略 `api_key`。 */
    fun toSetPatch(): ThinkingTranslatePatch =
        ThinkingTranslatePatch(
            enabled = enabled,
            baseUrl = normalizedBaseUrl(),
            model = normalizedModel(),
            reasoningEffort = normalizedReasoningEffort(),
            apiKey = toTestApiKey(),
        )

    /**
     * 构造 `system.test_thinking_translate` 的 `api_key` 参数： 非空草稿传草稿密钥；显式清除传 `""`（无密钥探测）；否则传
     * `null`（省略键，同源站沿用已存密钥）。
     */
    fun toTestApiKey(): String? = OpenAiEndpointRules.triStateApiKey(apiKey, clearApiKey)

    companion object {
        /** 合法的 OpenAI 兼容思考强度枚举（含空串表示跟随默认，拒绝 `max`）。 */
        val VALID_REASONING_EFFORTS: Set<String> =
            setOf("", "none", "low", "medium", "high", "xhigh")

        fun of(settings: HubDeviceCoreSettings?): ThinkingTranslateDraft =
            if (settings == null) {
                ThinkingTranslateDraft()
            } else {
                ThinkingTranslateDraft(
                    enabled = settings.thinkingTranslateEnabled,
                    baseUrl = settings.thinkingTranslateBaseUrl,
                    model = settings.thinkingTranslateModel,
                    reasoningEffort = settings.thinkingTranslateReasoningEffort,
                )
            }

        /** 校验 OpenAI 兼容端点 Base URL：仅允许 http/https、非空 Host、无 userinfo、无查询参数或片段、无空白或控制字符。 */
        fun validBaseUrl(raw: String): Boolean = OpenAiEndpointRules.validBaseUrl(raw)

        /** 校验模型名：非空、`<= 200` 字符且不含空白或控制字符。 */
        fun validModel(raw: String): Boolean = OpenAiEndpointRules.validModel(raw)

        /** 校验思考强度：仅允许 `"" | "none" | "low" | "medium" | "high" | "xhigh"`（拒绝 `"max"`）。 */
        fun validReasoningEffort(raw: String): Boolean = raw.trim() in VALID_REASONING_EFFORTS

        /** 校验 API Key：允许为空，非空经 trim 后不含空白或控制字符。 */
        fun validApiKey(raw: String): Boolean = OpenAiEndpointRules.validApiKey(raw)

        /** 规范化源站（`scheme://host[:port]`，标准化大小写并剥离 http:80 / https:443 默认端口）。 */
        fun normalizedOrigin(raw: String): String? = OpenAiEndpointRules.normalizedOrigin(raw)
    }
}

/** 思维链译文缓存键：包含主机、目标语言、端点、模型、思考强度、密钥修订号与原文 SHA-256 哈希。 */
@Immutable
data class ThinkingTranslationKey(
    val backend: String,
    val targetLocale: String,
    val baseUrl: String,
    val model: String,
    val keyRev: Long,
    val contentHash: String,
    val reasoningEffort: String = "",
)

/** 单个闭合正文段的调度请求。 */
@Immutable
data class ThinkingSegmentRequest(
    val key: ThinkingTranslationKey,
    val text: String,
)

/** 单思考块内可翻译闭合正文段及其自动预算归属。 */
@Immutable
data class ThinkingBudgetSegment(
    val segmentIndex: Int,
    val segment: ThinkingSegment,
    val runes: Int,
    val withinAutoBudget: Boolean,
)

/** 按顺序标记哪些闭合正文段处于自动翻译预算上限（默认 24,000 code points）之内。 */
fun assignThinkingAutoBudget(
    segments: List<ThinkingSegment>,
    maxAutoRunes: Int = ThinkingTranslationStore.DEFAULT_MAX_AUTO_RUNES,
): List<ThinkingBudgetSegment> {
    val result = ArrayList<ThinkingBudgetSegment>()
    var usedRunes = 0
    var exceeded = false
    for (idx in segments.indices) {
        val seg = segments[idx]
        if (seg.open || seg.passthrough || seg.text.isBlank()) continue
        val runes = seg.text.codePointCount(0, seg.text.length)
        val within =
            if (exceeded || usedRunes + runes > maxAutoRunes) {
                exceeded = true
                false
            } else {
                usedRunes += runes
                true
            }
        result.add(
            ThinkingBudgetSegment(
                segmentIndex = idx,
                segment = seg,
                runes = runes,
                withinAutoBudget = within,
            ),
        )
    }
    return result
}

/** 单条思维链段落或步骤的翻译与展示状态（保存在长生命周期 [ThinkingTranslationStore] 中，不依赖局部 `remember`）。 */
@Immutable
sealed interface ThinkingTranslationState {
    data object Idle : ThinkingTranslationState

    data object Loading : ThinkingTranslationState

    @Immutable
    data class Translated(
        val text: String,
        val showOriginal: Boolean = false,
    ) : ThinkingTranslationState

    data object Skipped : ThinkingTranslationState

    data object TooLong : ThinkingTranslationState

    data object Disabled : ThinkingTranslationState

    @Immutable data class Failed(val manual: Boolean) : ThinkingTranslationState
}

/**
 * 思维链展开懒翻译的长生命周期有界状态容器：
 * - 维护 `2048` 条 / `4 MiB` 双上限 LRU 缓存（含段级译文与步级原文/译文切换态），防止分段后过早淘汰；
 * - 同 [ThinkingTranslationKey] 在途请求严格单飞去重；
 * - 提供 [driveSegments] 按索引自上而下最多 `2` 并发段流式调度，支持折叠/离开/退后台立即停止后续派发队列；
 * - 监听主机配置变更（`baseUrl`/`model`/`reasoningEffort`/`keyRev`/`enabled`）定向取消在途请求与失效陈旧缓存；
 * - 按键分发状态变更给订阅者，避免无关聊天条目重组。
 */
class ThinkingTranslationStore
internal constructor(
    val maxEntries: Int = DEFAULT_MAX_ENTRIES,
    val maxBytes: Long = DEFAULT_MAX_BYTES,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val publish: (() -> Unit) -> Unit = ::publishOnMainOrImmediate,
    private val translateCall:
        (HubBridge, String, String, String, Boolean) -> ThinkingTranslateReply =
        { bridge, backend, text, lang, manual ->
            bridge.translateThinking(backend, text, lang, manual)
        },
) {
    private class CacheEntry(
        val state: ThinkingTranslationState,
        val bytes: Long,
    )

    private class InFlightCall {
        @Volatile var job: Job? = null
    }

    private data class HostStamp(
        val enabled: Boolean,
        val baseUrl: String,
        val model: String,
        val reasoningEffort: String,
        val keyRev: Long,
    )

    private data class StepKey(val backend: String, val stepId: String)

    private val lock = Any()
    private val scope = CoroutineScope(SupervisorJob() + ioDispatcher)
    private val entries = LinkedHashMap<ThinkingTranslationKey, CacheEntry>(32, 0.75f, true)
    private val inFlight = HashMap<ThinkingTranslationKey, InFlightCall>()
    private val observers =
        HashMap<ThinkingTranslationKey, LinkedHashSet<MutableState<ThinkingTranslationState>>>()
    private val stepShowOriginal = HashMap<StepKey, Boolean>()
    private val stepViewObservers = HashMap<StepKey, LinkedHashSet<MutableState<Boolean>>>()
    private val hostStamps = HashMap<String, HostStamp>()
    private var usedBytes: Long = 0L

    val entryCount: Int
        get() = synchronized(lock) { entries.size }

    val sizeBytes: Long
        get() = synchronized(lock) { usedBytes }

    val inFlightCount: Int
        get() = synchronized(lock) { inFlight.size }

    /** 读取指定键的当前状态（不触发网络请求）。 */
    fun peekState(key: ThinkingTranslationKey): ThinkingTranslationState =
        synchronized(lock) { stateForLocked(key) }

    /** 读取指定思考步是否处于「显示原文」视图模式（长生命周期保存，随配置变更清除）。 */
    fun isStepShowingOriginal(backend: String, stepId: String): Boolean =
        synchronized(lock) { stepShowOriginal[StepKey(backend, stepId)] == true }

    /** 切换指定思考步的「原文 / 译文」视图模式。 */
    fun toggleStepShowOriginal(backend: String, stepId: String) {
        val key = StepKey(backend, stepId)
        val next =
            synchronized(lock) {
                val updated = !(stepShowOriginal[key] ?: false)
                if (updated) {
                    stepShowOriginal[key] = true
                } else {
                    stepShowOriginal.remove(key)
                }
                updated
            }
        notifyStepView(key, next)
    }

    /** 在 Compose 中订阅指定思考步的原文/译文视图开关。 */
    @Composable
    fun observeStepShowOriginal(backend: String, stepId: String): Boolean {
        val key = remember(backend, stepId) { StepKey(backend, stepId) }
        val state = remember(this, key) { mutableStateOf(isStepShowingOriginal(backend, stepId)) }
        DisposableEffect(this, key) {
            val current =
                synchronized(lock) {
                    stepViewObservers.getOrPut(key) { LinkedHashSet() }.add(state)
                    stepShowOriginal[key] == true
                }
            state.value = current
            onDispose {
                synchronized(lock) {
                    val set = stepViewObservers[key] ?: return@synchronized
                    set.remove(state)
                    if (set.isEmpty()) stepViewObservers.remove(key)
                }
            }
        }
        return state.value
    }

    /** 在 Compose 中按精确键订阅译文状态：仅该键变化时重组，列表回收离开后自动反注册且缓存保留在 LRU 中。 */
    @Composable
    fun observe(key: ThinkingTranslationKey): ThinkingTranslationState {
        val state = remember(this, key) { mutableStateOf(peekState(key)) }
        DisposableEffect(this, key) {
            val current = registerObserver(key, state)
            state.value = current
            onDispose { unregisterObserver(key, state) }
        }
        return state.value
    }

    /** 在 Compose 中批量订阅同一思考步的多个段键状态：任意段更新即触发当前思考步局部重组，离开时反注册且缓存保留。 */
    @Composable
    fun observeAll(keys: List<ThinkingTranslationKey>): List<ThinkingTranslationState> {
        if (keys.isEmpty()) return emptyList()
        val holders =
            remember(this, keys) {
                keys.map { k -> mutableStateOf(peekState(k)) }
            }
        DisposableEffect(this, keys) {
            for (i in keys.indices) {
                val k = keys[i]
                val holder = holders[i]
                holder.value = registerObserver(k, holder)
            }
            onDispose {
                for (i in keys.indices) {
                    unregisterObserver(keys[i], holders[i])
                }
            }
        }
        return holders.map { it.value }
    }

    /** 实时思考步首次展开自动懒翻译（`manual = false`）：已有缓存态或同键在途时严格跳过。 */
    fun requestAuto(key: ThinkingTranslationKey, text: String, bridge: HubBridge) {
        startRequest(key, text, manual = false, bridge = bridge)
    }

    /** 历史思考步主动翻译或失败重试（`manual = true`）：仅当已有有效译文或同键在途时跳过。 */
    fun requestManual(key: ThinkingTranslationKey, text: String, bridge: HubBridge) {
        startRequest(key, text, manual = true, bridge = bridge)
    }

    /**
     * 段级流式调度：按 [requests] 顺序自上而下最多并发 [maxConcurrent] 段执行翻译。
     * - 协程被取消（折叠 / 离开 / `occluded` / 退后台）时立即停止派发后续未发出段；
     * - 已发出的单段请求运行在 [scope] 中按单飞解耦，完成后照常写入 LRU 缓存；
     * - [retryOnlyFailed] 为 `true` 时仅补翻当前处于 `Failed` 的段（及已在途的单飞段）。
     */
    suspend fun driveSegments(
        requests: List<ThinkingSegmentRequest>,
        manual: Boolean,
        bridge: HubBridge,
        maxConcurrent: Int = DEFAULT_MAX_BLOCK_CONCURRENT,
        retryOnlyFailed: Boolean = false,
    ) {
        if (requests.isEmpty() || maxConcurrent <= 0) return
        val activeJobs = ArrayList<Job>(maxConcurrent)
        for (req in requests) {
            if (req.text.isBlank()) continue
            val job =
                resolveDispatchJob(
                    req = req,
                    manual = manual,
                    bridge = bridge,
                    retryOnlyFailed = retryOnlyFailed,
                ) ?: continue
            if (job.isActive) {
                activeJobs.add(job)
            }
            while (activeJobs.size >= maxConcurrent) {
                awaitFirstCompleted(activeJobs)
            }
        }
        while (activeJobs.isNotEmpty()) {
            awaitFirstCompleted(activeJobs)
        }
    }

    private fun resolveDispatchJob(
        req: ThinkingSegmentRequest,
        manual: Boolean,
        bridge: HubBridge,
        retryOnlyFailed: Boolean,
    ): Job? {
        val existingInFlight = synchronized(lock) { inFlight[req.key]?.job }
        if (existingInFlight != null) return existingInFlight
        val existingState = synchronized(lock) { entries[req.key]?.state }
        if (retryOnlyFailed) {
            if (existingState !is ThinkingTranslationState.Failed) return null
        } else if (!manual) {
            if (existingState != null) return null
        } else {
            if (
                existingState is ThinkingTranslationState.Translated ||
                    existingState is ThinkingTranslationState.Failed
            ) {
                return null
            }
        }
        return startRequest(req.key, req.text, manual = manual, bridge = bridge)
    }

    private suspend fun awaitFirstCompleted(activeJobs: MutableList<Job>) {
        activeJobs.removeAll { !it.isActive }
        if (activeJobs.isEmpty()) return
        val done =
            select<Job> {
                for (job in activeJobs) {
                    job.onJoin { job }
                }
            }
        activeJobs.remove(done)
    }

    /** 单点切换单键的原文/译文视图模式（保存在长生命周期 LRU 条目中）。 */
    fun toggleShowOriginal(key: ThinkingTranslationKey) {
        val changed =
            synchronized(lock) {
                val entry = entries[key] ?: return
                val cur = entry.state as? ThinkingTranslationState.Translated ?: return
                val updated = cur.copy(showOriginal = !cur.showOriginal)
                entries[key] = CacheEntry(updated, entry.bytes)
                true
            }
        if (changed) notifyKey(key)
    }

    /**
     * 主机思维链翻译配置变化时定向协调：
     * - `baseUrl` / `model` / `reasoningEffort` / `keyRev` 变化：取消该主机全部在途请求、清空陈旧缓存槽位并重置步级视图模式；
     * - 仅关闭开关（`enabled`: true -> false）：取消在途请求，保留同配置已有缓存译文；
     * - 仅重新开启开关（`enabled`: false -> true）：清除该主机已缓存的 `Disabled` 条目并通知观察者回到 `Idle`，保留有效译文。
     */
    fun reconcileHostSettings(backend: String, settings: HubDeviceCoreSettings) {
        val next =
            HostStamp(
                enabled = settings.thinkingTranslateEnabled,
                baseUrl = settings.thinkingTranslateBaseUrl,
                model = settings.thinkingTranslateModel,
                reasoningEffort = settings.thinkingTranslateReasoningEffort,
                keyRev = settings.thinkingTranslateKeyRev,
            )
        val toCancel = ArrayList<Job>()
        val notifyKeys = LinkedHashSet<ThinkingTranslationKey>()
        val resetStepKeys = ArrayList<StepKey>()
        synchronized(lock) {
            val prev = hostStamps.put(backend, next)
            if (prev == null || prev == next) return
            val configChanged =
                prev.baseUrl != next.baseUrl ||
                    prev.model != next.model ||
                    prev.reasoningEffort != next.reasoningEffort ||
                    prev.keyRev != next.keyRev
            val disabledNow = prev.enabled && !next.enabled
            val enabledNow = !prev.enabled && next.enabled
            if (!configChanged && !disabledNow && !enabledNow) return
            if (configChanged || disabledNow) {
                cancelInFlightForBackendLocked(backend, toCancel, notifyKeys)
            }
            if (configChanged) {
                evictBackendEntriesLocked(backend, notifyKeys)
                clearStepViewsForBackendLocked(backend, resetStepKeys)
            } else if (enabledNow) {
                evictBackendEntriesLocked(backend, notifyKeys, onlyDisabled = true)
            }
        }
        toCancel.forEach { it.cancel() }
        notifyKeys(notifyKeys)
        resetStepKeys.forEach { notifyStepView(it, false) }
    }

    /** 清理已删除主机的全部缓存、步级视图态与在途请求。 */
    fun retainBackends(activeBackends: Set<String>) {
        val toCancel = ArrayList<Job>()
        val notifyKeys = LinkedHashSet<ThinkingTranslationKey>()
        val resetStepKeys = ArrayList<StepKey>()
        synchronized(lock) {
            val removed = hostStamps.keys.filterNot { it in activeBackends }.toMutableSet()
            entries.keys.forEach { if (it.backend !in activeBackends) removed.add(it.backend) }
            inFlight.keys.forEach { if (it.backend !in activeBackends) removed.add(it.backend) }
            stepShowOriginal.keys.forEach {
                if (it.backend !in activeBackends) removed.add(it.backend)
            }
            for (backend in removed) {
                hostStamps.remove(backend)
                cancelInFlightForBackendLocked(backend, toCancel, notifyKeys)
                evictBackendEntriesLocked(backend, notifyKeys)
                clearStepViewsForBackendLocked(backend, resetStepKeys)
            }
        }
        toCancel.forEach { it.cancel() }
        notifyKeys(notifyKeys)
        resetStepKeys.forEach { notifyStepView(it, false) }
    }

    /** 清空全部缓存并取消全部在途请求（供测试隔离或重置使用）。 */
    @VisibleForTesting
    fun clear() {
        val toCancel = ArrayList<Job>()
        val notifyKeys = LinkedHashSet<ThinkingTranslationKey>()
        val resetStepKeys = ArrayList<StepKey>()
        synchronized(lock) {
            inFlight.values.forEach { it.job?.let(toCancel::add) }
            inFlight.clear()
            entries.clear()
            usedBytes = 0L
            hostStamps.clear()
            notifyKeys.addAll(observers.keys)
            resetStepKeys.addAll(stepShowOriginal.keys)
            resetStepKeys.addAll(stepViewObservers.keys)
            stepShowOriginal.clear()
        }
        toCancel.forEach { it.cancel() }
        notifyKeys(notifyKeys)
        resetStepKeys.distinct().forEach { notifyStepView(it, false) }
    }

    @VisibleForTesting
    internal fun putForTest(key: ThinkingTranslationKey, state: ThinkingTranslationState) {
        synchronized(lock) { putEntryLocked(key, state) }
        notifyKey(key)
    }

    private fun startRequest(
        key: ThinkingTranslationKey,
        text: String,
        manual: Boolean,
        bridge: HubBridge,
    ): Job? {
        if (text.isBlank()) return null
        val call = InFlightCall()
        val launched: Job
        synchronized(lock) {
            val existingCall = inFlight[key]
            if (existingCall != null) return existingCall.job
            val existing = entries[key]?.state
            if (!manual && existing != null) return null
            if (manual && existing is ThinkingTranslationState.Translated) return null
            launched =
                scope.launch(ioDispatcher, start = CoroutineStart.LAZY) {
                    val outcome =
                        try {
                            val reply =
                                translateCall(bridge, key.backend, text, key.targetLocale, manual)
                            mapReply(reply, manual)
                        } catch (e: CancellationException) {
                            finishCancelled(key, call)
                            throw e
                        } catch (_: Throwable) {
                            ThinkingTranslationState.Failed(manual = manual)
                        }
                    finishRequest(key, call, outcome)
                }
            call.job = launched
            inFlight[key] = call
        }
        notifyKey(key)
        launched.start()
        return launched
    }

    private fun finishCancelled(key: ThinkingTranslationKey, call: InFlightCall) {
        val removed =
            synchronized(lock) {
                if (inFlight[key] !== call) return
                inFlight.remove(key)
                true
            }
        if (removed) notifyKey(key)
    }

    private fun finishRequest(
        key: ThinkingTranslationKey,
        call: InFlightCall,
        outcome: ThinkingTranslationState,
    ) {
        val committed =
            synchronized(lock) {
                if (inFlight[key] !== call) return
                inFlight.remove(key)
                putEntryLocked(key, outcome)
                true
            }
        if (committed) notifyKey(key)
    }

    private fun putEntryLocked(key: ThinkingTranslationKey, state: ThinkingTranslationState) {
        entries.remove(key)?.let { usedBytes -= it.bytes }
        val bytes = estimateBytes(key, state)
        if (bytes > maxBytes || maxEntries <= 0) return
        entries[key] = CacheEntry(state, bytes)
        usedBytes += bytes
        val iter = entries.entries.iterator()
        while ((entries.size > maxEntries || usedBytes > maxBytes) && iter.hasNext()) {
            val eldest = iter.next()
            usedBytes -= eldest.value.bytes
            iter.remove()
        }
    }

    private fun cancelInFlightForBackendLocked(
        backend: String,
        toCancel: MutableList<Job>,
        notifyKeys: MutableSet<ThinkingTranslationKey>,
    ) {
        val iter = inFlight.entries.iterator()
        while (iter.hasNext()) {
            val (key, call) = iter.next()
            if (key.backend != backend) continue
            call.job?.let(toCancel::add)
            iter.remove()
            if (!observers[key].isNullOrEmpty()) {
                notifyKeys.add(key)
            }
        }
    }

    private fun evictBackendEntriesLocked(
        backend: String,
        notifyKeys: MutableSet<ThinkingTranslationKey>,
        onlyDisabled: Boolean = false,
    ) {
        val iter = entries.entries.iterator()
        while (iter.hasNext()) {
            val (key, entry) = iter.next()
            if (key.backend != backend) continue
            if (onlyDisabled && entry.state !is ThinkingTranslationState.Disabled) continue
            usedBytes -= entry.bytes
            iter.remove()
            if (!observers[key].isNullOrEmpty()) {
                notifyKeys.add(key)
            }
        }
    }

    private fun clearStepViewsForBackendLocked(
        backend: String,
        resetStepKeys: MutableList<StepKey>,
    ) {
        val iter = stepShowOriginal.keys.iterator()
        while (iter.hasNext()) {
            val key = iter.next()
            if (key.backend != backend) continue
            iter.remove()
            if (!stepViewObservers[key].isNullOrEmpty()) {
                resetStepKeys.add(key)
            }
        }
    }

    private fun stateForLocked(key: ThinkingTranslationKey): ThinkingTranslationState =
        when {
            inFlight.containsKey(key) -> ThinkingTranslationState.Loading
            else -> entries[key]?.state ?: ThinkingTranslationState.Idle
        }

    @VisibleForTesting
    internal fun registerObserver(
        key: ThinkingTranslationKey,
        state: MutableState<ThinkingTranslationState>,
    ): ThinkingTranslationState =
        synchronized(lock) {
            observers.getOrPut(key) { LinkedHashSet() }.add(state)
            stateForLocked(key)
        }

    @VisibleForTesting
    internal fun unregisterObserver(
        key: ThinkingTranslationKey,
        state: MutableState<ThinkingTranslationState>,
    ) {
        synchronized(lock) {
            val set = observers[key] ?: return
            set.remove(state)
            if (set.isEmpty()) observers.remove(key)
        }
    }

    private fun notifyKey(key: ThinkingTranslationKey) = notifyKeys(setOf(key))

    private fun notifyKeys(keys: Collection<ThinkingTranslationKey>) {
        if (keys.isEmpty()) return
        val uniqueKeys = if (keys is Set) keys else keys.toSet()
        val activeKeys = synchronized(lock) { uniqueKeys.filter { !observers[it].isNullOrEmpty() } }
        if (activeKeys.isEmpty()) return
        publish {
            val snapshot =
                synchronized(lock) {
                    activeKeys.mapNotNull { key ->
                        val set = observers[key]
                        if (set.isNullOrEmpty()) null else set.toList() to stateForLocked(key)
                    }
                }
            for ((targets, currentState) in snapshot) {
                for (target in targets) {
                    target.value = currentState
                }
            }
        }
    }

    private fun notifyStepView(key: StepKey, value: Boolean) {
        val hasObs = synchronized(lock) { !stepViewObservers[key].isNullOrEmpty() }
        if (!hasObs) return
        publish {
            val targets = synchronized(lock) { stepViewObservers[key]?.toList().orEmpty() }
            val current = synchronized(lock) { stepShowOriginal[key] == true }
            val resolved = if (targets.isNotEmpty()) current else value
            for (target in targets) {
                target.value = resolved
            }
        }
    }

    companion object {
        const val DEFAULT_MAX_ENTRIES: Int = 2048
        const val DEFAULT_MAX_BYTES: Long = 4L * 1024L * 1024L
        const val DEFAULT_MAX_BLOCK_CONCURRENT: Int = 2
        const val DEFAULT_MAX_AUTO_RUNES: Int = 24_000

        fun hashContent(text: String): String =
            MessageDigest.getInstance("SHA-256")
                .digest(text.toByteArray(Charsets.UTF_8))
                .toHexString()

        internal fun mapReply(
            reply: ThinkingTranslateReply,
            manual: Boolean,
        ): ThinkingTranslationState =
            when (reply.status) {
                "translated" ->
                    if (reply.translation.isNotBlank()) {
                        ThinkingTranslationState.Translated(reply.translation, showOriginal = false)
                    } else {
                        ThinkingTranslationState.Failed(manual = manual)
                    }
                "skipped" -> ThinkingTranslationState.Skipped
                "too_long" -> ThinkingTranslationState.TooLong
                "disabled" -> ThinkingTranslationState.Disabled
                else -> ThinkingTranslationState.Failed(manual = manual)
            }

        internal fun estimateBytes(
            key: ThinkingTranslationKey,
            state: ThinkingTranslationState,
        ): Long {
            var n =
                128L +
                    (key.backend.length +
                            key.targetLocale.length +
                            key.baseUrl.length +
                            key.model.length +
                            key.reasoningEffort.length +
                            key.contentHash.length)
                        .toLong() * 2L
            if (state is ThinkingTranslationState.Translated) {
                n += state.text.length.toLong() * 2L
            }
            return n
        }
    }
}

private fun publishOnMainOrImmediate(action: () -> Unit) {
    val hasMainLooper = runCatching { Looper.getMainLooper() != null }.getOrDefault(false)
    if (!hasMainLooper || MainLoop.isMainThread()) {
        action()
    } else {
        MainLoop.post(action)
    }
}
