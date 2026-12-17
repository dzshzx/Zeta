package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.ui.Fixtures

internal fun DeviceSettingsStore.updateRemoteHosts(hosts: List<RemoteHost>) =
    applyHubDevices(
        HubDevicesPatch(
            full = false,
            remoteHosts = hosts,
        ),
    )

/** 清单里只有 [host] 这一台远程主机，并切到它。 */
internal fun DeviceSettingsStore.useHost(host: RemoteHost = Fixtures.workstation) {
    updateRemoteHosts(listOf(host))
    selectBackend(host.id)
}
