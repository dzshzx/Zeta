package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject

/** `device.check` 的结果：检查连接成功（已在中枢刷新元信息）、主机指纹变化，或失败。 */
sealed interface DeviceCheckResult {
    data class Ok(
        val summary: String,
        val home: String = "",
        val hostname: String? = null,
        val claude: String = "",
        val agy: String = "",
        val system: String = "",
        val matchedKey: String? = null,
    ) : DeviceCheckResult

    data class HostKeyChanged(val hostKey: String, val fingerprint: String) : DeviceCheckResult

    data class Failed(val reason: String) : DeviceCheckResult
}

/** 设备清单与本机自定义名/默认工作目录的 Go 中枢（`zeta-hub`）命令通道，与 [SessionHubBridge] 共用同一状态流。 */
interface DeviceHubBridge {
    /** 经 `probe.via` 凭据 [token] 添加远程设备；阻塞，在后台线程调用。 */
    fun addProbed(token: String): Result<RemoteHost>

    /** 直接传入已探测的远程主机参数添加设备（供 Debian SSH 配置转直连流程）；阻塞，在后台线程调用。 */
    fun addDirect(
        target: String,
        via: RemoteHost.Via,
        home: String,
        hostname: String?,
        hostKey: String?,
        key: String?,
        claude: String = "",
        agy: String = "",
        system: String = "",
    ): Result<RemoteHost>

    /** 删除远程设备 [id]。 */
    fun removeDevice(id: String)

    /** 切换远程设备 [id] 的「连接」开关；[onDone] 在主线程于中枢完成切换后回调。 */
    fun setConnected(id: String, connected: Boolean, onDone: (() -> Unit)? = null)

    /** 修改设备 [id]（含 `local`）的自定义设备名；空串表示清除。 */
    fun renameDevice(id: String, name: String)

    /** 修改设备 [id]（含 `local`）的默认工作目录（绝对路径）。 */
    fun setDeviceCwd(id: String, path: String)

    /** 同步修改设备 [id]（含 `local`）的默认工作目录（供备份导入）；阻塞，在后台线程调用。 */
    fun setDeviceCwdSync(id: String, path: String): Boolean

    /** 仅切换默认设备（不退出全设备视图，对应 `backend` RPC）。 */
    fun selectBackend(backend: String)

    /** 切换远程设备 [id] 的连接方式；阻塞，在后台线程调用。 */
    fun setDeviceVia(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String?,
    ): Result<Unit>

    /** 信任直连设备 [id] 变更后的新主机公钥 [hostKey]。 */
    fun trustHostKey(id: String, hostKey: String)

    /** 修改直连设备 [id] 的登录密钥（null 或空串为自动）。 */
    fun setDeviceKey(id: String, key: String?)

    /** 删除导入密钥 [keyId] 后清掉中枢缓存、断开相关直连并把绑定该密钥的设备改回自动。 */
    fun clearDeviceKey(keyId: String)

    /** 检查远程设备 [id] 的连接并在中枢刷新其元信息；阻塞，在后台线程调用。 */
    fun checkDevice(id: String): DeviceCheckResult

    /** 经中枢读取本机 Debian `~/.ssh/config`（含 Include 与 config.local）里能选的主机别名；阻塞，在后台线程调用。 */
    fun configHosts(): Result<List<String>>

    /** 确保中枢已启动并拉取首份设备快照（供无 UI 入口使用）；阻塞，在后台线程调用。 */
    fun ensureSynced(): Boolean

    fun close()
}

/** 从 `zeta-hub` 的 `state.snapshot` / `state.delta` 解码出的设备清单与本机信息补丁。 */
internal data class HubDevicesPatch(
    val full: Boolean,
    val devicesUpdated: Boolean,
    val remoteHosts: List<RemoteHost>? = null,
    val hasLocalDevice: Boolean = false,
    val localCustomName: String? = null,
    val localDefaultCwd: String? = null,
    val defaultHarnesses: Map<String, String> = emptyMap(),
    val localNameUpdated: Boolean = false,
    val localName: String? = null,
    val backendUpdated: Boolean = false,
    val backend: String? = null,
    val listedUpdated: Boolean = false,
    val listed: String? = null,
)

/** 将 `hub/mobile` 的 `Device`、`State`/`StateDelta` 与 `DeviceCheck` JSON 解码为 Kotlin 模型。 */
internal object HubDevicesDecoder {
    fun decodeSnapshot(state: JsonObject): HubDevicesPatch {
        val decoded = decodeDevices(state["devices"] as? JsonArray)
        val topLocalName = state.str("local_name")?.trim()?.ifEmpty { null }
        return HubDevicesPatch(
            full = true,
            devicesUpdated = true,
            remoteHosts = decoded.remotes,
            hasLocalDevice = decoded.hasLocal,
            localCustomName = decoded.localCustomName,
            localDefaultCwd = decoded.localDefaultCwd,
            defaultHarnesses = decoded.defaultHarnesses,
            localNameUpdated = true,
            localName = topLocalName ?: decoded.localCustomName,
            backendUpdated = true,
            backend = state.str("backend")?.takeIf { it.isNotEmpty() },
            listedUpdated = true,
            listed = state.str("listed").orEmpty(),
        )
    }

    private fun JsonObject.hasValue(key: String): Boolean = key in this && this[key] !is JsonNull

    fun decodeDelta(delta: HubDelta): HubDevicesPatch? {
        if (delta.full && delta.state != null) return decodeSnapshot(delta.state)
        val raw = delta.raw
        val hasDevices = raw.hasValue("devices")
        val hasLocalName = raw.hasValue("local_name")
        val hasBackend = raw.hasValue("backend")
        val hasListed = raw.hasValue("listed")
        if (!hasDevices && !hasLocalName && !hasBackend && !hasListed) return null
        val decoded = if (hasDevices) decodeDevices(raw["devices"] as? JsonArray) else null
        return HubDevicesPatch(
            full = false,
            devicesUpdated = hasDevices,
            remoteHosts = decoded?.remotes,
            hasLocalDevice = decoded?.hasLocal == true,
            localCustomName = decoded?.localCustomName,
            localDefaultCwd = decoded?.localDefaultCwd,
            defaultHarnesses = decoded?.defaultHarnesses.orEmpty(),
            localNameUpdated = hasLocalName,
            localName = raw.str("local_name")?.trim()?.ifEmpty { null }.takeIf { hasLocalName },
            backendUpdated = hasBackend,
            backend = raw.str("backend")?.takeIf { it.isNotEmpty() }.takeIf { hasBackend },
            listedUpdated = hasListed,
            listed = raw.str("listed").orEmpty().takeIf { hasListed },
        )
    }

    fun decodeRemoteHost(obj: JsonObject): RemoteHost? {
        val id = obj.str("id")?.takeIf { it.isNotEmpty() && it != Backends.LOCAL } ?: return null
        val via =
            if (obj.str("via") == RemoteHost.Via.Debian.key) RemoteHost.Via.Debian
            else RemoteHost.Via.Direct
        val target = obj.str("target").orEmpty()
        val home = obj.str("home")?.takeIf { it.isNotEmpty() } ?: "/"
        val defaultCwd = obj.str("default_cwd")?.takeIf { it.isNotEmpty() } ?: home
        return RemoteHost(
            id = id,
            customName = obj.str("custom_name")?.trim()?.ifEmpty { null },
            target = target,
            home = home,
            defaultCwd = defaultCwd,
            via = via,
            hostKey = obj.str("host_key")?.ifEmpty { null }.takeIf { via == RemoteHost.Via.Direct },
            hostname = obj.str("hostname")?.trim()?.ifEmpty { null },
            connected = !obj.flag("off"),
            key = obj.str("key")?.trim()?.ifEmpty { null }.takeIf { via == RemoteHost.Via.Direct },
        )
    }

    fun decodeDeviceCheck(obj: JsonObject): DeviceCheckResult {
        val hostKey = obj.str("host_key")?.ifEmpty { null }
        if (obj.flag("host_key_changed") && hostKey != null) {
            return DeviceCheckResult.HostKeyChanged(
                hostKey = hostKey,
                fingerprint = obj.str("fingerprint").orEmpty(),
            )
        }
        return DeviceCheckResult.Ok(
            summary = obj.str("summary").orEmpty(),
            home = obj.str("home").orEmpty(),
            hostname = obj.str("hostname")?.ifEmpty { null },
            claude = obj.str("claude").orEmpty(),
            agy = obj.str("agy").orEmpty(),
            system = obj.str("system").orEmpty(),
            matchedKey = obj.str("matched_key")?.ifEmpty { null },
        )
    }

    private class DecodedDevices(
        val remotes: List<RemoteHost>,
        val hasLocal: Boolean,
        val localCustomName: String?,
        val localDefaultCwd: String?,
        val defaultHarnesses: Map<String, String>,
    )

    private fun decodeDevices(array: JsonArray?): DecodedDevices {
        val remotes = ArrayList<RemoteHost>(array?.size ?: 0)
        val harnesses = LinkedHashMap<String, String>()
        var hasLocal = false
        var localCustomName: String? = null
        var localDefaultCwd: String? = null
        for (element in array.orEmpty()) {
            val obj = element as? JsonObject ?: continue
            val id = obj.str("id")?.takeIf { it.isNotEmpty() } ?: continue
            obj.str("default_harness")
                ?.takeIf { it.isNotEmpty() }
                ?.let { harnesses[id] = Harnesses.normalize(it) }
            if (id == Backends.LOCAL) {
                hasLocal = true
                localCustomName = obj.str("custom_name")?.trim()?.ifEmpty { null }
                localDefaultCwd = obj.str("default_cwd")?.trim()?.ifEmpty { null }
            } else {
                decodeRemoteHost(obj)?.let(remotes::add)
            }
        }
        return DecodedDevices(remotes, hasLocal, localCustomName, localDefaultCwd, harnesses)
    }
}
