package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable

enum class QuotaSeverity {
    Normal,
    Warning,
    Critical,
}

/** 订阅额度的一个窗口：名字、已用比例和「什么时候重置」都是中枢按界面语言写好的（`hub/mobile` 的 `WindowView`）。 */
@Immutable
data class QuotaWindow(
    val label: String,
    /** 已用百分比、剩余次数或额度数据不可用，由中枢写好，界面原样显示。 */
    val percent: String,
    /** 已用比例，通常 0～1；超过上限后偶尔会大于 1。 */
    val used: Double?,
    val severity: QuotaSeverity,
    /** 「45 分钟后重置」「周六 01:00 重置」；不知道重置时刻时为空。 */
    val reset: String = "",
)

/** 开着的额外付费额度（`hub/mobile` 的 `ExtraView`）：[label]、[amount] 与 [detail] 均由中枢按界面语言写好。 */
@Immutable
data class ExtraUsage(
    val amount: String,
    val used: Double?,
    val label: String = "",
    val detail: String = "",
)

@Immutable
data class ResetCredit(
    val label: String,
    val action: String,
    val title: String,
    val confirm: String,
    val key: String,
    val note: String,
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
    val resetCredit: ResetCredit? = null,
)
