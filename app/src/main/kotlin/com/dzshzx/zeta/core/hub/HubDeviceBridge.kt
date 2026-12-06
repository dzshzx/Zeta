package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optArray
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject

/** `device.check` 的结果：检查连接成功（已在中枢刷新元信息）、主机指纹变化，或失败。 */
sealed interface DeviceCheckResult {
    data class Ok(val summary: String) : DeviceCheckResult

    data class HostKeyChanged(val hostKey: String) : DeviceCheckResult

    data class Failed(val reason: String) : DeviceCheckResult
}

/**
 * 中枢加好的远程设备 [host]（`add`、`device.add` 答的 `device`）；[defaultHarness] 是中枢按探测结果给它定的新对话默认工具（设备的
 * `default_harness`）；[needsDebian] 是中枢判定的 Debian 环境依赖标记（`needs_debian`）。
 */
data class AddedHost(
    val host: RemoteHost,
    val defaultHarness: String = Harnesses.DEFAULT,
    val needsDebian: Boolean = host.via == RemoteHost.Via.Debian,
)

/** 远程目录选择器里的一个子文件夹（含指向目录的符号链接，[target] 非空时副标题显示 `→ target`）。 */
@Immutable data class RemoteDirEntry(val name: String, val target: String = "")

/** 快捷入口种类：固定三项（默认/家/根）由前端按本地词表出字，最近会话项使用中枢算好的 [RemoteDirShortcut.label]。 */
enum class RemoteDirShortcutKind(val key: String) {
    Default("default"),
    Home("home"),
    Root("root"),
    Recent("recent");

    companion object {
        fun fromKey(raw: String?): RemoteDirShortcutKind? = entries.firstOrNull { it.key == raw }
    }
}

/** 路径栏下方的一枚快捷入口芯片。 */
@Immutable
data class RemoteDirShortcut(
    val kind: RemoteDirShortcutKind,
    val path: String,
    val label: String = "",
)

/** 远程主机目录选择器的用途：决定选定核对查不成时放行还是弹窗问「仍然保存」。 */
enum class RemoteDirPickerMode(val key: String) {
    NewChat("new_chat"),
    DefaultCwd("default_cwd"),
}

/** 目录选择器视觉状态（与中枢 `hub/dirpicker` 一致）。 */
enum class RemoteDirPickerStatus(val key: String) {
    Ready("ready"),
    Editing("editing"),
    Problem("problem"),
    Unreachable("unreachable");

    companion object {
        fun fromKey(raw: String?): RemoteDirPickerStatus =
            entries.firstOrNull { it.key == raw } ?: Ready
    }
}

/** `dirpicker.confirm` 给出的选定结果。 */
enum class RemoteDirConfirmOutcome(val key: String) {
    Accept("accept"),
    Blocked("blocked"),
    AskSave("ask_save");

    companion object {
        fun fromKey(raw: String?): RemoteDirConfirmOutcome? = entries.firstOrNull { it.key == raw }
    }
}

/** `dirpicker.open`、`dirpicker.go`、`dirpicker.confirm` 的统一快照应答。 */
@Immutable
data class RemoteDirPickerSnapshot(
    val pickerId: String,
    val stateSeq: Long,
    val stale: Boolean = false,
    val closed: Boolean = false,
    val path: String = "",
    val parent: String = "",
    val input: String = "",
    val status: RemoteDirPickerStatus = RemoteDirPickerStatus.Ready,
    val loading: Boolean = false,
    val checking: Boolean = false,
    val entries: List<RemoteDirEntry> = emptyList(),
    val total: Int = entries.size,
    val truncated: Boolean = false,
    val problemKind: String = "",
    val problem: String = "",
    val unreachable: String = "",
    val shortcuts: List<RemoteDirShortcut> = emptyList(),
    val canConfirm: Boolean = false,
    val confirmOutcome: RemoteDirConfirmOutcome? = null,
    val confirmPath: String = "",
    val uncheckedReason: String = "",
    val off: Boolean = false,
)

/** `device.checkcwd` 的结果：[problem] 进不去；[unchecked] 或 [off] 核对不了；均为空时通过。 */
@Immutable
data class RemoteCwdCheck(
    val path: String,
    val problem: String = "",
    val unchecked: String = "",
    val off: Boolean = false,
)

/** 设备清单与本机自定义名/默认工作目录的 Go 中枢（`zeta-hub`）命令通道，与 [SessionHubBridge] 共用同一状态流。 */
interface DeviceHubBridge {
    /** 经 `probe.via` 凭据 [token] 添加远程设备；阻塞，在后台线程调用。 */
    fun addProbed(token: String): Result<AddedHost>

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
        codex: String = "",
        system: String = "",
    ): Result<AddedHost>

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

    /** 打开远程设备 [id] 的目录选择器会话（`dirpicker.open`，纯本地即时返回初始快照与加载中态）；在后台线程调用。 */
    fun openDirPicker(
        id: String,
        mode: RemoteDirPickerMode,
        current: String = "",
    ): Result<RemoteDirPickerSnapshot>

    /** 驱动目录选择器会话前往路径/进子目录/回上级/刷新（`dirpicker.go`）；阻塞，在后台线程调用。 */
    fun goDirPicker(
        pickerId: String,
        action: String = "",
        path: String = "",
        name: String = "",
        input: String? = null,
    ): Result<RemoteDirPickerSnapshot>

    /** 核对并确认当前选定目录（`dirpicker.confirm`，`StatusUnreachable` 下可传本地最新 [input]）；阻塞，在后台线程调用。 */
    fun confirmDirPicker(pickerId: String, input: String? = null): Result<RemoteDirPickerSnapshot>

    /** 关闭目录选择器会话并取消在途请求（`dirpicker.close`）。 */
    fun closeDirPicker(pickerId: String)

    /** 核对并保存远程设备 [id] 的默认工作目录（`device.checkcwd`，进得去直接保存）；阻塞，在后台线程调用。 */
    fun checkDeviceCwd(id: String, path: String): Result<RemoteCwdCheck>

    /** 经中枢读取本机 Debian `~/.ssh/config`（含 Include 与 config.local）里能选的主机别名；阻塞，在后台线程调用。 */
    fun configHosts(): Result<List<String>>

    /**
     * 经中枢确认本机 Debian 里装好了 zeta-helper（没装就装上，`local.ensure_helper`），返回装好的那一份相对家目录的路径； 阻塞，在后台线程调用。
     */
    fun ensureLocalHelper(): Result<String>

    /** 确保中枢已启动并拉取首份设备快照（供无 UI 入口使用）；阻塞，在后台线程调用。 */
    fun ensureSynced(): Boolean

    fun close()
}

/** 从 `zeta-hub` 的 `state.delta` 解码出的设备清单与本机信息补丁。 */
internal data class HubDevicesPatch(
    val full: Boolean,
    val remoteHosts: List<RemoteHost>? = null,
    val hasLocalDevice: Boolean = false,
    val localCustomName: String? = null,
    val localDefaultCwd: String? = null,
    val defaultHarnesses: Map<String, String> = emptyMap(),
    val needsDebianByBackend: Map<String, Boolean> = emptyMap(),
    val localNameUpdated: Boolean = false,
    val localName: String? = null,
    val backendUpdated: Boolean = false,
    val backend: String? = null,
    val listed: String? = null,
)

/** 将 `hub/mobile` 的 `Device`、`State`/`StateDelta` 与 `DeviceCheck` JSON 解码为 Kotlin 模型。 */
internal object HubDevicesDecoder {
    fun decodeSnapshot(state: JsonObject): HubDevicesPatch {
        val decoded = decodeDevices(state.optArray("devices"))
        val topLocalName = state.str("local_name")?.trim()?.ifEmpty { null }
        return HubDevicesPatch(
            full = true,
            remoteHosts = decoded.remotes,
            hasLocalDevice = decoded.hasLocal,
            localCustomName = decoded.localCustomName,
            localDefaultCwd = decoded.localDefaultCwd,
            defaultHarnesses = decoded.defaultHarnesses,
            needsDebianByBackend = decoded.needsDebianByBackend,
            localNameUpdated = true,
            localName = topLocalName ?: decoded.localCustomName,
            backendUpdated = true,
            backend = state.str("backend")?.takeIf { it.isNotEmpty() },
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
        val decoded = if (hasDevices) decodeDevices(raw.optArray("devices")) else null
        return HubDevicesPatch(
            full = false,
            remoteHosts = decoded?.remotes,
            hasLocalDevice = decoded?.hasLocal == true,
            localCustomName = decoded?.localCustomName,
            localDefaultCwd = decoded?.localDefaultCwd,
            defaultHarnesses = decoded?.defaultHarnesses.orEmpty(),
            needsDebianByBackend = decoded?.needsDebianByBackend.orEmpty(),
            localNameUpdated = hasLocalName,
            localName = raw.str("local_name")?.trim()?.ifEmpty { null }.takeIf { hasLocalName },
            backendUpdated = hasBackend,
            backend = raw.str("backend")?.takeIf { it.isNotEmpty() }.takeIf { hasBackend },
            listed = raw.str("listed").orEmpty().takeIf { hasListed },
        )
    }

    /** `add`、`device.add` 答的 `device`：远程设备和中枢给它定的默认工具。 */
    fun decodeAddedHost(obj: JsonObject): AddedHost? =
        decodeRemoteHost(obj)?.let {
            AddedHost(
                host = it,
                defaultHarness = Harnesses.normalize(obj.str("default_harness")),
                needsDebian = obj.bool("needs_debian") ?: (it.via == RemoteHost.Via.Debian),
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
            return DeviceCheckResult.HostKeyChanged(hostKey = hostKey)
        }
        val summary =
            obj.str("summary").orEmpty().ifEmpty {
                RemoteHosts.probeSummary(
                    claude = obj.str("claude").orEmpty(),
                    agy = obj.str("agy").orEmpty(),
                    system = obj.str("system").orEmpty(),
                    codex = obj.str("codex").orEmpty(),
                )
            }
        return DeviceCheckResult.Ok(summary = summary)
    }

    fun decodeDirPickerSnapshot(obj: JsonObject): RemoteDirPickerSnapshot {
        val entries =
            obj.optArray("entries").orEmpty().mapNotNull { element ->
                val item = element as? JsonObject ?: return@mapNotNull null
                val name = item.str("name")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
                RemoteDirEntry(name = name, target = item.str("target").orEmpty())
            }
        return RemoteDirPickerSnapshot(
            pickerId = obj.str("picker_id").orEmpty(),
            stateSeq = obj.long("state_seq") ?: 0L,
            stale = obj.flag("stale"),
            closed = obj.flag("closed"),
            path = obj.str("path").orEmpty(),
            parent = obj.str("parent").orEmpty(),
            input = obj.str("input").orEmpty(),
            status = RemoteDirPickerStatus.fromKey(obj.str("status")),
            loading = obj.flag("loading"),
            checking = obj.flag("checking"),
            entries = entries,
            total = obj.int("total") ?: entries.size,
            truncated = obj.flag("truncated"),
            problemKind = obj.str("problem_kind").orEmpty(),
            problem = obj.str("problem").orEmpty(),
            unreachable = obj.str("unreachable").orEmpty(),
            shortcuts = decodeShortcuts(obj.optArray("shortcuts")),
            canConfirm = obj.flag("can_confirm"),
            confirmOutcome = RemoteDirConfirmOutcome.fromKey(obj.str("confirm_outcome")),
            confirmPath = obj.str("confirm_path").orEmpty(),
            uncheckedReason = obj.str("unchecked_reason").orEmpty(),
            off = obj.flag("off"),
        )
    }

    fun decodeCwdCheck(obj: JsonObject): RemoteCwdCheck =
        RemoteCwdCheck(
            path = obj.str("path").orEmpty(),
            problem = obj.str("problem").orEmpty(),
            unchecked = obj.str("unchecked").orEmpty(),
            off = obj.flag("off"),
        )

    private fun decodeShortcuts(array: JsonArray?): List<RemoteDirShortcut> =
        array.orEmpty().mapNotNull { element ->
            val item = element as? JsonObject ?: return@mapNotNull null
            val kind = RemoteDirShortcutKind.fromKey(item.str("kind")) ?: return@mapNotNull null
            val path = item.str("path")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
            RemoteDirShortcut(kind = kind, path = path, label = item.str("label").orEmpty())
        }

    private class DecodedDevices(
        val remotes: List<RemoteHost>,
        val hasLocal: Boolean,
        val localCustomName: String?,
        val localDefaultCwd: String?,
        val defaultHarnesses: Map<String, String>,
        val needsDebianByBackend: Map<String, Boolean>,
    )

    private fun decodeDevices(array: JsonArray?): DecodedDevices {
        val remotes = ArrayList<RemoteHost>(array?.size ?: 0)
        val harnesses = LinkedHashMap<String, String>()
        val needsDebian = LinkedHashMap<String, Boolean>()
        var hasLocal = false
        var localCustomName: String? = null
        var localDefaultCwd: String? = null
        for (element in array.orEmpty()) {
            val obj = element as? JsonObject ?: continue
            val id = obj.str("id")?.takeIf { it.isNotEmpty() } ?: continue
            obj.str("default_harness")
                ?.takeIf { it.isNotEmpty() }
                ?.let { harnesses[id] = Harnesses.normalize(it) }
            obj.bool("needs_debian")?.let { needsDebian[id] = it }
            if (id == Backends.LOCAL) {
                hasLocal = true
                localCustomName = obj.str("custom_name")?.trim()?.ifEmpty { null }
                localDefaultCwd = obj.str("default_cwd")?.trim()?.ifEmpty { null }
            } else {
                decodeRemoteHost(obj)?.let(remotes::add)
            }
        }
        return DecodedDevices(
            remotes,
            hasLocal,
            localCustomName,
            localDefaultCwd,
            harnesses,
            needsDebian,
        )
    }
}
