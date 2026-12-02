package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.i18n.Strings
import kotlinx.serialization.json.JsonObject

/**
 * 一台主机（[backend]）上登录着的账号的订阅额度，由 Go 共用中枢 `zeta-hub` 经 [com.dzshzx.zeta.core.hub.AccountsHubBridge]
 * 驱动并投射到界面状态，仅保存在内存中，以中枢实时推送为准。
 */
class QuotaService(
    private val hub: ConversationHub,
    private val backend: String,
    val harness: String = Harnesses.DEFAULT,
) {
    private val normalizedHarness = Harnesses.normalize(harness)

    /** 这台在用的中转名；在用订阅账号时为 null。不为 null 时不显示订阅额度。 */
    var relay by mutableStateOf<String?>(null)
        private set

    /** 在用订阅账号（不是中转）：有订阅额度可显示。 */
    val subscribed: Boolean
        get() = relay == null

    /** 在用账号的登录已失效（中枢说的）：没有额度可显示，只说一句。 */
    var loginEnded by mutableStateOf(false)
        private set

    /** 没有订阅额度可显示时界面只说的那一句：在用中转，或在用账号登录已失效；有额度可显示时为 null。 */
    val unavailableNote: String?
        get() =
            relay?.let { Strings.settingsAccountsQuotaRelay(it) }
                ?: Strings.settingsAccountsLoginEnded().takeIf { loginEnded }

    var snapshot by mutableStateOf<QuotaSnapshot?>(null)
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
            loginEnded = patch.quotaLoginEnded
            snapshot = patch.quotaSnapshot
            refreshing = patch.quotaRefreshing
            error = patch.quotaError
        }
    }

    /** 核心给的额度（供测试或离线状态设置）；在主线程上调用。 */
    fun received(core: JsonObject?, relay: String? = null) {
        noteRelay(relay)
        snapshot = if (this.relay != null) null else Quota.fromCore(core)
    }

    /** 设置页、用量弹窗打开时（[force] 为 false：数够新就不问），或者点了刷新。在主线程上调用。 */
    fun refresh(force: Boolean = false) {
        if (relay != null) return
        paused = false
        hub.accountsBridge?.refreshQuota(backend, normalizedHarness, force)
    }

    /** 换了账号：上一个账号的数不再算数。 */
    fun forget() {
        loginEnded = false
        snapshot = null
        error = null
    }

    /** 核心说的在用中转（空串、null 是在用账号）。换到中转时清掉内存里的额度。在主线程上调用。 */
    fun noteRelay(name: String?) {
        val next = name?.ifBlank { null }
        if (next == relay) return
        relay = next
        if (next != null) {
            loginEnded = false
            snapshot = null
            error = null
            refreshing = false
        }
    }
}
