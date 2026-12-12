package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.AccountsState
import com.dzshzx.zeta.core.ClaudeAccount
import com.dzshzx.zeta.core.ClaudeRelay
import com.dzshzx.zeta.core.ExtraUsage
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.core.ResetCredit
import com.dzshzx.zeta.core.hub.wire.AccountRowWire
import com.dzshzx.zeta.core.hub.wire.AccountsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.QuotaViewWire
import com.dzshzx.zeta.core.hub.wire.QuotaWindowWire
import com.dzshzx.zeta.core.hub.wire.RelayRowWire
import kotlinx.serialization.json.JsonObject

/** 从 `zeta-hub` 的 `accounts` RPC 解码出的单台设备单工具账号与额度补丁。 */
internal data class HubAccountsPatch(
    val loaded: Boolean,
    val state: AccountsState?,
    val working: String?,
    val problem: String?,
    val loginUrl: String?,
    val loginNotice: String?,
    /** 刚结束的那次登录记下的新号名：中枢说登录成功了（贴码完成或登录命令自己完成）。 */
    val loginSaved: String? = null,
    val relay: String?,
    /** 中枢写好的订阅额度（`quota`）；在用中转、中枢说不显示时为 null。 */
    val quota: QuotaView?,
    /** 中枢仍在重读账号列表（`accounts.open` / `accounts.refresh` 尚未应答）。 */
    val reading: Boolean = false,
)

/** 将 `hub/mobile` 的 `accounts` JSON 经 `core/hub/wire` 解码为 [HubAccountsPatch]。 */
internal object HubAccountsDecoder {
    fun decode(obj: JsonObject): HubAccountsPatch {
        val wire = HubWireJson.decode(AccountsWire.serializer(), obj, "accounts")
        val state = if (wire.loaded) toState(wire) else null
        val relay = wire.relay.ifBlank { null }
        return HubAccountsPatch(
            loaded = wire.loaded,
            state = state,
            working = wire.working.ifBlank { null },
            problem = wire.problem.ifBlank { null },
            loginUrl = wire.login?.url?.ifBlank { null },
            loginNotice = wire.login?.notice?.ifBlank { null },
            loginSaved = wire.loginSaved.ifBlank { null },
            relay = relay,
            quota = if (relay == null) wire.quota?.let(::toQuotaView) else null,
            reading = wire.reading,
        )
    }

    private fun toState(wire: AccountsWire): AccountsState {
        val rows = wire.accounts.orEmpty()
        val accounts = rows.map(::toAccount)
        val currentRow =
            rows.firstOrNull { it.current }?.let(::toAccount)
                ?: wire.currentAccount?.let(::toAccount)
        val relays = wire.relays.orEmpty().mapNotNull(::toRelay)
        return AccountsState(
            current = currentRow,
            all = accounts,
            blocker = wire.blocker.ifBlank { null },
            relays = relays,
        )
    }

    private fun toAccount(row: AccountRowWire): ClaudeAccount {
        val displayName =
            row.displayName.ifEmpty { null }
                ?: row.title.takeUnless { it == row.email || it == row.name }
                ?: ""
        return ClaudeAccount(
            id = row.name,
            email = row.email,
            organization = row.organization,
            displayName = displayName,
            subscription = row.subscription,
            planName = row.plan,
            expired = row.expired,
        )
    }

    private fun toRelay(row: RelayRowWire): ClaudeRelay? {
        val name = row.name.ifBlank { null } ?: return null
        return ClaudeRelay(
            name = name,
            baseUrl = row.baseUrl,
            model = row.model,
            hasKey = row.hasKey,
            keyEditable = row.keyEditable,
            current = row.current,
        )
    }

    internal fun decodeQuota(obj: JsonObject?): QuotaView? {
        obj ?: return null
        val wire = HubWireJson.decode(QuotaViewWire.serializer(), obj, "quota")
        return toQuotaView(wire)
    }

    private fun toQuotaView(wire: QuotaViewWire): QuotaView =
        QuotaView(
            plan = wire.plan,
            unavailable = wire.unavailable,
            loginEnded = wire.loginEnded,
            blocked = wire.blocked,
            blockedUntil = wire.blockedUntil,
            windows = wire.windows.orEmpty().filterNotNull().mapNotNull(::toQuotaWindow),
            extra =
                wire.extra
                    ?.takeIf { it.label.isNotBlank() || it.amount.isNotBlank() }
                    ?.let {
                        ExtraUsage(
                            amount = it.amount,
                            used = it.used,
                            label = it.label,
                            detail = it.detail,
                        )
                    },
            footnote = wire.footnote,
            refreshing = wire.refreshing,
            headline = wire.headline?.let(::toQuotaWindow),
            resetCredit =
                wire.resetCredit?.let {
                    ResetCredit(it.label, it.action, it.title, it.confirm, it.key, it.note)
                },
        )

    private fun toQuotaWindow(wire: QuotaWindowWire): QuotaWindow? {
        val label = wire.label ?: return null
        val value = wire.percent ?: return null
        val severity =
            when (wire.severity) {
                "critical" -> QuotaSeverity.Critical
                "warning" -> QuotaSeverity.Warning
                else -> QuotaSeverity.Normal
            }
        return QuotaWindow(
            label = label,
            percent = value,
            used = wire.used,
            severity = severity,
            reset = wire.reset,
        )
    }
}
