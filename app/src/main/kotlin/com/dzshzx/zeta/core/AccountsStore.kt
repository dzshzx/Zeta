package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubBridge

/**
 * 独立账号与订阅额度服务仓库：按 `(backend, harness)` 缓存 [AccountService] 与 [QuotaService]， 并承接前后台切换、远程主机断连/删除与
 * Debian 换环境时的联动清理。
 */
class AccountsStore
internal constructor(
    private val deviceSettings: DeviceSettingsStore,
    private val bridgeProvider: () -> HubBridge?,
    private val canChangeLogin: (backend: String, harness: String?) -> Boolean = { _, _ -> true },
    private val closeIdleConversations: (backend: String, harness: String?) -> Boolean = { _, _ ->
        true
    },
    private val syncLocalAccountView: (harness: String, state: AccountsState) -> Unit = { _, _ -> },
) {
    private val quotas = HashMap<DeviceHarnessKey, QuotaService>()
    private val accountServices = HashMap<DeviceHarnessKey, AccountService>()

    /** 获取设备 [backend] 上工具 [harness] 的订阅额度服务。 */
    fun quota(backend: String, harness: String = Harnesses.DEFAULT): QuotaService {
        val key = DeviceHarnessKey(backend, Harnesses.normalize(harness))
        return quotas.getOrPut(key) { QuotaService(bridgeProvider, backend, key.harness) }
    }

    /** 获取设备 [backend] 上工具 [harness] 的账号与中转服务。 */
    fun accounts(backend: String, harness: String = Harnesses.DEFAULT): AccountService {
        val key = DeviceHarnessKey(backend, Harnesses.normalize(harness))
        return accountServices.getOrPut(key) {
            AccountService(
                bridgeProvider = bridgeProvider,
                deviceSettings = deviceSettings,
                backend = backend,
                harness = key.harness,
                quotaProvider = { quota(backend, key.harness) },
                canChangeLogin = canChangeLogin,
                closeIdleConversations = closeIdleConversations,
                onAccountSourceChanged = { service -> accountSourceChanged(backend, service) },
                syncLocalAccountView = { state -> syncLocalAccountView(key.harness, state) },
            )
        }
    }

    /** 退出设备 [backend] 上工具 [harness] 在用的登录（`accounts.logout`）。阻塞，别在主线程调用。 */
    fun logoutAccount(backend: String, harness: String) {
        val bridge = bridgeProvider() ?: throw ServeError(deviceSettings.unavailableReason(backend))
        bridge.accounts.logout(backend, harness)
    }

    internal fun accountSourceChanged(backend: String, service: AccountService) {
        val key = DeviceHarnessKey(backend, Harnesses.normalize(service.harness))
        if (accountServices[key] === service) deviceSettings.resetModels(backend, service.harness)
    }

    internal fun onForegroundChanged(foreground: Boolean) {
        if (foreground) {
            bridgeProvider()?.accounts?.setForeground(true)
            quotas.values.forEach { it.resume() }
        } else {
            quotas.values.forEach { it.pause() }
            bridgeProvider()?.accounts?.setForeground(false)
        }
    }

    internal fun disconnectHost(hostId: String) {
        quotas.keys.filter { it.backend == hostId }.forEach { quotas.remove(it)?.close() }
    }

    internal fun retainHosts(ids: Set<String>) {
        quotas.filterKeys { it.backend !in ids }.values.forEach(QuotaService::close)
        quotas.keys.retainAll { it.backend in ids }
        accountServices.keys.retainAll { it.backend in ids }
    }

    internal fun dropDebian() {
        accountServices.keys.removeAll { deviceSettings.needsDebian(it.backend) }
    }
}
