package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.AccountsState
import com.dzshzx.zeta.core.ClaudeAccount
import com.dzshzx.zeta.core.ClaudeRelay
import com.dzshzx.zeta.core.Quota
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.RelayModel
import com.dzshzx.zeta.core.hub.wire.AccountRowWire
import com.dzshzx.zeta.core.hub.wire.AccountsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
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
    val relay: String?,
    /** 中枢写好的订阅额度（`quota`）；在用中转、中枢说不显示时为 null。 */
    val quota: QuotaView?,
    /** 中枢仍在重读账号列表（`accounts.open` / `accounts.refresh` 尚未应答）。 */
    val reading: Boolean = false,
)

/** 账号、中转、登录与额度和 Go 共用中枢（`zeta-hub`）之间的命令通道抽象，便于单测替换。 */
interface AccountsHubBridge {
    fun openSettings()

    fun refreshAccounts(backend: String, harness: String, then: (AccountsState?) -> Unit)

    fun dismissProblem(backend: String, harness: String)

    fun switchAccount(backend: String, harness: String, name: String)

    fun switchRelay(backend: String, harness: String, name: String)

    fun removeAccount(backend: String, harness: String, name: String)

    fun saveAccount(backend: String, harness: String)

    fun startLogin(backend: String, harness: String)

    fun submitLoginCode(backend: String, harness: String, code: String)

    fun cancelLogin(backend: String, harness: String)

    fun saveRelay(
        backend: String,
        harness: String,
        draft: RelayDraft,
        create: Boolean,
        onDone: (String?) -> Unit,
    )

    fun removeRelay(
        backend: String,
        harness: String,
        name: String,
        onDone: (String?) -> Unit,
    )

    fun relayModels(
        backend: String,
        harness: String,
        draft: RelayDraft,
        existingRelay: Boolean,
        onDone: (Result<List<RelayModel>>) -> Unit,
    )

    fun watchQuota(backend: String, harness: String)

    fun refreshQuota(backend: String, harness: String, force: Boolean)

    /** 不问 Claude Code，只向中枢重读开着的几台的账号页：额度里相对现在的话（几分钟后重置）是中枢按读的那一刻写的。 */
    fun rereadQuota()

    fun pauseQuota(backend: String, harness: String)

    fun resumeQuota(backend: String, harness: String)

    fun closeQuota(backend: String, harness: String)

    /**
     * 退出主机 [backend] 上工具 [harness] 在用的登录（中枢 `accounts.logout`：怎么退由核心按工具定，做完中枢重读账号与额度）。
     * 阻塞到退完，别在主线程上调用；没退成时抛出，message 是原因。
     */
    fun logout(backend: String, harness: String)

    /** 异步退出主机 [backend] 上工具 [harness] 在用的登录，做完在主线程上调 [onDone]（没成时带原因）。 */
    fun logoutAsync(backend: String, harness: String, onDone: (String?) -> Unit) {
        onDone(runCatching { logout(backend, harness) }.exceptionOrNull()?.let { it.message ?: "" })
    }

    /** 界面进入或离开前台：退后台时取消节流同步并暂停被动增量同步，回到前台对观察目标补同步。 */
    fun setForeground(foreground: Boolean) {}

    fun close()
}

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
            relay = relay,
            quota = if (relay == null) Quota.fromHub(wire.quota) else null,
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
}
