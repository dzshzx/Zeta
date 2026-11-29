package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import kotlinx.serialization.json.JsonObject

/**
 * 一台主机（[backend]）上登录着的账号的订阅额度，由 Go 共用中枢 `zeta-hub` 经 [com.dzshzx.zeta.core.hub.AccountsHubBridge]
 * 驱动并投射到界面状态；另在 SharedPreferences 中缓存最近一次快照，重开应用时先行展示。
 */
class QuotaService(
    private val hub: ConversationHub,
    private val backend: String,
    val harness: String = Harnesses.CLAUDE,
) {
    private val normalizedHarness = Harnesses.normalize(harness)
    private val isAgy = normalizedHarness == Harnesses.AGY
    private val prefs = hub.platform.prefs("quota")

    /** 存上次的数用的键：各台主机与各工具分开（[HostKeys]）。 */
    private val key = HostKeys.key(backend, if (isAgy) "agy_$KEY" else KEY)
    private val relayKey = HostKeys.key(backend, if (isAgy) "agy_$RELAY_KEY" else RELAY_KEY)

    /** 这台在用的中转名；在用订阅账号时为 null。不为 null 时不显示订阅额度。 */
    var relay by mutableStateOf(prefs.getString(relayKey, null))
        private set

    /** 在用订阅账号（不是中转）：有订阅额度可显示。 */
    val subscribed: Boolean
        get() = relay == null

    var snapshot by mutableStateOf(Quota.fromSaved(prefs.getString(key, null)))
        private set

    var refreshing by mutableStateOf(false)
        private set

    /** 上一次刷新没取到数的原因；取到了就清掉。 */
    var error by mutableStateOf<String?>(null)
        private set

    private var paused = false

    /** 订阅那台的额度：界面用到额度时调用，在主线程上。 */
    fun watch() {
        paused = false
        hub.accountsBridge?.watchQuota(backend, normalizedHarness)
    }

    /** 界面退到后台：暂停订阅。在主线程上调用。 */
    fun pause() {
        paused = true
        refreshing = false
        hub.accountsBridge?.pauseQuota(backend, normalizedHarness)
    }

    /** 回到前台：恢复订阅。在主线程上调用。 */
    fun resume() {
        if (!paused) return
        paused = false
        hub.accountsBridge?.resumeQuota(backend, normalizedHarness)
    }

    /** 这台主机删了：断开订阅。在主线程上调用。 */
    fun close() {
        hub.accountsBridge?.closeQuota(backend, normalizedHarness)
        paused = false
    }

    /** 将 `zeta-hub` 推来的额度状态补丁投射到主线程状态。 */
    internal fun applyHubPatch(patch: HubAccountsPatch) {
        noteRelay(patch.relay)
        if (this.relay == null) {
            patch.quotaSnapshot?.let { snapshot = it }
            refreshing = patch.quotaRefreshing
            error = patch.quotaError
        }
    }

    /** 核心给的额度（供测试或离线状态设置）；在主线程上调用。 */
    fun received(core: JsonObject?, relay: String? = null) {
        noteRelay(relay)
        val next = if (this.relay != null) null else Quota.fromCore(core)
        snapshot = next
        if (next == null) prefs.edit().remove(key).apply()
        else prefs.edit().putString(key, core.toString()).apply()
    }

    /** 设置页、用量弹窗打开时（[force] 为 false：数够新就不问），或者点了刷新。在主线程上调用。 */
    fun refresh(force: Boolean = false) {
        if (relay != null) return
        paused = false
        hub.accountsBridge?.refreshQuota(backend, normalizedHarness, force)
    }

    /** 换了账号：上一个账号的数不再算数。 */
    fun forget() {
        snapshot = null
        error = null
        prefs.edit().remove(key).apply()
    }

    /** 核心说的在用中转（空串、null 是在用账号）。换到中转时清掉存着的额度。在主线程上调用。 */
    fun noteRelay(name: String?) {
        val next = name?.ifBlank { null }
        if (next == relay) return
        relay = next
        if (next != null) {
            snapshot = null
            error = null
            refreshing = false
            prefs.edit().remove(key).putString(relayKey, next).apply()
        } else prefs.edit().remove(relayKey).apply()
    }

    companion object {
        private const val KEY = "snapshot"
        private const val RELAY_KEY = "relay"

        /** 打开页面时，数比这旧才去问。 */
        const val STALE_MS = 2 * 60_000L

        /** 点刷新的最短间隔：Claude Code 取额度的接口会限流。 */
        const val MANUAL_MS = 15_000L
    }
}
