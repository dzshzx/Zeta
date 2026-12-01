package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable

/** 一个 Claude 账号（账号逻辑记下的身份加上套餐信息）。令牌不在这里：它们只在主机上由核心搬。 */
@Immutable
data class ClaudeAccount(
    val id: String,
    val email: String,
    val organization: String,
    val displayName: String,
    val subscription: String,
    val refreshExpiresAt: Long?,
    val planName: String = "",
    /** 核心判定这个账号的登录已失效（续期令牌没了或被判无效）。 */
    val loginEnded: Boolean = false,
) {
    val title: String
        get() = email.ifBlank { displayName.ifBlank { id } }

    val plan: String
        get() = planLabel(planName, subscription)

    /** 登录已失效：核心说的 [loginEnded]，或续期令牌已到期。 */
    fun expired(now: Long): Boolean =
        loginEnded || (refreshExpiresAt != null && refreshExpiresAt <= now)
}

/** 套餐的显示名：核心给的展示名 [plan] 不为空就用它，否则把订阅类型 [subscription] 首字母大写。 */
fun planLabel(plan: String?, subscription: String?): String =
    plan?.trim().orEmpty().ifEmpty { subscription.orEmpty().replaceFirstChar { it.uppercase() } }

/** 一台主机上的账号状态。 */
@Immutable
data class AccountsState(
    val current: ClaudeAccount?,
    val all: List<ClaudeAccount>,
    val blocker: String? = null,
    val relays: List<ClaudeRelay> = emptyList(),
) {
    val loggedIn: Boolean
        get() = current != null

    val relay: ClaudeRelay?
        get() = relays.firstOrNull { it.current }

    val names: Set<String>
        get() = (all.map { it.id } + relays.map { it.name }).filter { it.isNotEmpty() }.toSet()
}

/** 开始登录的结果：授权网址与新号名称。 */
@Immutable data class LoginStarted(val url: String, val name: String)
