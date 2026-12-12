package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings

/**
 * 一台主机（[backend]）上登录着的账号的订阅额度，由 Go 共用中枢 `zeta-hub` 经 [HubBridge.accounts]
 * 驱动并投射到界面状态，仅保存在内存中，以中枢实时推送为准。显示的字都是中枢写好的（[QuotaView]）。
 */
class QuotaService(
    private val bridgeProvider: () -> HubBridge?,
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

    /** 中枢写好的订阅额度；在用中转、中枢说不显示（还不知道是不是订阅账号）时为 null。 */
    var view by mutableStateOf<QuotaView?>(null)
        private set

    /** 在用账号的登录已失效（中枢说的）：没有额度可显示，只说一句。 */
    val loginEnded: Boolean
        get() = view?.loginEnded == true

    val refreshing: Boolean
        get() = view?.refreshing == true

    /** 没有订阅额度可显示时界面只说的那一句：在用中转，或在用账号登录已失效；有额度可显示时为 null。 */
    val unavailableNote: String?
        get() =
            relay?.let { Strings.settingsAccountsQuotaRelay(it) }
                ?: view?.takeIf { it.loginEnded }?.footnote

    /** 订阅那台的额度：界面用到额度时调用，在主线程上。 */
    fun watch() {
        bridgeProvider()?.accounts?.watchQuota(backend, normalizedHarness)
    }

    /** 界面退到后台：暂停订阅。在主线程上调用。 */
    fun pause() {
        bridgeProvider()?.accounts?.pauseQuota(backend, normalizedHarness)
    }

    /** 回到前台：恢复订阅。在主线程上调用。 */
    fun resume() {
        bridgeProvider()?.accounts?.resumeQuota(backend, normalizedHarness)
    }

    /** 这台主机删了：断开订阅。在主线程上调用。 */
    fun close() {
        bridgeProvider()?.accounts?.closeQuota(backend, normalizedHarness)
    }

    /** 将 `zeta-hub` 推来的额度状态补丁投射到主线程状态。 */
    internal fun applyHubPatch(patch: HubAccountsPatch) {
        received(patch.quota, patch.relay)
    }

    /** 中枢给的额度和在用中转（供测试或离线状态设置）；在主线程上调用。 */
    fun received(quota: QuotaView?, relay: String? = null) {
        noteRelay(relay)
        view = if (this.relay != null) null else quota
    }

    fun consumeResetCredit(key: String) {
        if (key.isNotEmpty() && key == view?.resetCredit?.key) {
            bridgeProvider()?.accounts?.consumeResetCredit(backend, normalizedHarness, key)
        }
    }

    /** 设置页、用量弹窗打开时（[force] 为 false：数够新就不问），或者点了刷新。在主线程上调用。 */
    fun refresh(force: Boolean = false) {
        if (relay != null) return
        bridgeProvider()?.accounts?.refreshQuota(backend, normalizedHarness, force)
    }

    /** 不问 Claude Code，只向中枢重读一遍写好的额度：相对现在的话（几分钟后重置、几分钟前更新）跟上时间。在主线程上调用。 */
    fun reread() {
        if (relay != null) return
        bridgeProvider()?.accounts?.rereadQuota()
    }

    /** 换了账号：上一个账号的数不再算数。 */
    fun forget() {
        view = null
    }

    /** 核心说的在用中转（空串、null 是在用账号）。换到中转时清掉内存里的额度。在主线程上调用。 */
    fun noteRelay(name: String?) {
        val next = name?.ifBlank { null }
        if (next == relay) return
        relay = next
        if (next != null) view = null
    }
}
