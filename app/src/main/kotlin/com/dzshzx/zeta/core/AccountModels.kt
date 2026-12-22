package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable

/** 一个 CLI 工具账号（账号逻辑记下的身份加上套餐信息）。令牌不在这里：它们只在主机上由核心搬。 */
@Immutable
data class HarnessAccount(
    val id: String,
    val email: String,
    val organization: String,
    val displayName: String,
    val subscription: String,
    val planName: String = "",
    /** 登录已失效，只能重新登录（中枢判的 `expired`：CLI 结束了这份登录，或续期凭证到期）。 */
    val expired: Boolean = false,
) {
    val title: String
        get() = email.ifBlank { displayName.ifBlank { id } }

    val plan: String
        get() = planLabel(planName, subscription)
}

/** 套餐的显示名：核心给的展示名 [plan] 不为空就用它，否则把订阅类型 [subscription] 首字母大写。 */
fun planLabel(plan: String?, subscription: String?): String =
    plan?.trim().orEmpty().ifEmpty { subscription.orEmpty().replaceFirstChar { it.uppercase() } }

@Immutable
data class AccountsState(
    val current: HarnessAccount?,
    val all: List<HarnessAccount>,
    val blocker: String? = null,
    val relays: List<HarnessRelay> = emptyList(),
) {
    val loggedIn: Boolean
        get() = current != null

    val relay: HarnessRelay?
        get() = relays.firstOrNull { it.current }

    val names: Set<String>
        get() = (all.map { it.id } + relays.map { it.name }).filter { it.isNotEmpty() }.toSet()
}
