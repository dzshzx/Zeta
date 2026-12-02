package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import kotlinx.serialization.json.JsonObject

enum class QuotaSeverity {
    Normal,
    Warning,
    Critical,
}

/** 订阅额度的一个窗口：名字、已用比例和「什么时候重置」都是中枢按界面语言写好的（`hub/mobile` 的 `WindowView`）。 */
@Immutable
data class QuotaWindow(
    val label: String,
    val percent: Int,
    /** 已用比例，通常 0～1；超过上限后偶尔会大于 1。 */
    val used: Double,
    val severity: QuotaSeverity,
    /** 「45 分钟后重置」「周六 01:00 重置」；不知道重置时刻时为空。 */
    val reset: String = "",
)

/** 开着的额外用量（`hub/mobile` 的 `ExtraView`）：[amount] 是中枢写好的「已用 / 上限」，没有金额时为空。 */
@Immutable
data class ExtraUsage(
    val amount: String,
    val used: Double?,
    val isCredits: Boolean = false,
)

/**
 * 一台设备一种工具的订阅额度，是中枢按读的那一刻写好的样子（`hub/mobile` 的 `QuotaView`，见 docs/core.md「Android 共用中枢」）。
 * 几分钟后重置、几分钟前更新这些相对现在的话随时间变，界面看得见时每分钟重读一次（`QuotaService.reread`）。
 */
@Immutable
data class QuotaView(
    /** 套餐的显示名（Pro、Max、Ultra…）；不知道时为空。 */
    val plan: String = "",
    /** 这种登录方式没有订阅额度（API key、Bedrock、Vertex，或登录缺 profile 权限）。 */
    val unavailable: Boolean = false,
    /** 在用的登录已失效：没有窗口，[footnote] 是「登录已失效」。 */
    val loginEnded: Boolean = false,
    /** 请求已经被拒：到上限了，[blockedUntil] 是什么时候解除（不知道时为空）。 */
    val blocked: Boolean = false,
    val blockedUntil: String = "",
    val windows: List<QuotaWindow> = emptyList(),
    val extra: ExtraUsage? = null,
    /** 额度的一句说明：多久以前的数、有没有在刷新、上次为什么没取到。 */
    val footnote: String = "",
    val refreshing: Boolean = false,
    /** 只能显示一个窗口时显示的那个；没有窗口时为 null。 */
    val headline: QuotaWindow? = null,
)

/** 中枢 `accounts` 结果里的 `quota` 换成界面用的样子。纯函数，不依赖 Android。 */
object Quota {
    /** 中枢说不显示额度（`null`）或不是这个样子时返回 null。 */
    fun fromHub(o: JsonObject?): QuotaView? {
        o ?: return null
        return QuotaView(
            plan = o.str("plan").orEmpty(),
            unavailable = o.bool("unavailable") == true,
            loginEnded = o.bool("login_ended") == true,
            blocked = o.bool("blocked") == true,
            blockedUntil = o.str("blocked_until").orEmpty(),
            windows = o.arr("windows").orEmpty().mapNotNull { (it as? JsonObject)?.let(::window) },
            extra =
                o.obj("extra")?.let {
                    ExtraUsage(
                        amount = it.str("amount").orEmpty(),
                        used = it.double("used"),
                        isCredits = it.bool("is_credits") == true,
                    )
                },
            footnote = o.str("footnote").orEmpty(),
            refreshing = o.bool("refreshing") == true,
            headline = o.obj("headline")?.let(::window),
        )
    }

    private fun window(w: JsonObject): QuotaWindow? =
        QuotaWindow(
            label = w.str("label") ?: return null,
            percent = w.double("percent")?.toInt() ?: 0,
            used = w.double("used") ?: return null,
            severity =
                when (w.str("severity")) {
                    "critical" -> QuotaSeverity.Critical
                    "warning" -> QuotaSeverity.Warning
                    else -> QuotaSeverity.Normal
                },
            reset = w.str("reset").orEmpty(),
        )
}
