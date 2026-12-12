package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubDevicesPatch

internal fun DeviceSettingsStore.updateRemoteHosts(hosts: List<RemoteHost>) =
    applyHubDevices(
        HubDevicesPatch(
            full = false,
            remoteHosts = hosts,
            needsDebianByBackend =
                mapOf(Backends.LOCAL to true) +
                    hosts.associate { it.id to (it.via == RemoteHost.Via.Debian) },
        ),
    )
