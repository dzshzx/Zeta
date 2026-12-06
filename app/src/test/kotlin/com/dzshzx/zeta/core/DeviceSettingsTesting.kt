package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubDevicesPatch

/**
 * 测试里把远程设备清单换成 [hosts]：走中枢推来设备清单时的同一条路径 [DeviceSettingsStore.applyHubDevices]，
 * 和真实运行一样按新旧清单重置模型状态、清理已删设备的缓存。
 */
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
