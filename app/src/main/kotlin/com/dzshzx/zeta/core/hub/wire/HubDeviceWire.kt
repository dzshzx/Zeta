package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// ---- 主机探测与设备管理（已于 #7 / #11 定型）----

@Serializable
internal data class ProbeViaParamsWire(
    val target: String,
    val via: String,
    val expected: String? = null,
    val key: String? = null,
)

@Serializable
internal data class ProbeViaReplyWire(
    val home: String = "",
    val claude: String = "",
    val system: String = "",
    @SerialName("host_key") val hostKey: String? = null,
    @SerialName("host_key_changed") val hostKeyChanged: Boolean = false,
    val hostname: String? = null,
    val agy: String = "",
    @SerialName("matched_key") val matchedKey: String? = null,
    val token: String? = null,
    val codex: String = "",
)

@Serializable
internal data class DeviceAddParamsWire(
    val target: String,
    val via: String,
    val home: String,
    val hostname: String? = null,
    @SerialName("host_key") val hostKey: String? = null,
    val key: String? = null,
    val claude: String = "",
    val agy: String = "",
    val codex: String = "",
    val system: String = "",
)

@Serializable
internal data class DeviceSetViaParamsWire(
    val id: String,
    val via: String,
    val target: String,
    @SerialName("host_key") val hostKey: String? = null,
    val key: String? = null,
)

@Serializable internal data class DeviceReplyWire(val device: DeviceWire? = null)

@Serializable
internal data class DeviceCheckReplyWire(
    @SerialName("host_key") val hostKey: String? = null,
    @SerialName("host_key_changed") val hostKeyChanged: Boolean = false,
    val summary: String = "",
    val claude: String = "",
    val agy: String = "",
    val system: String = "",
    val codex: String = "",
)

@Serializable internal data class LocalConfigHostsReplyWire(val hosts: List<String>? = null)

@Serializable internal data class LocalEnsureHelperReplyWire(val path: String? = null)

// ---- 远程目录选择器 `dirpicker.*`（对应 `hub/mobile/dirs.go`）----

@Serializable
internal data class DirPickerOpenParamsWire(
    val id: String,
    val mode: String,
    val current: String = "",
)

@Serializable
internal data class DirPickerGoParamsWire(
    @SerialName("picker_id") val pickerId: String,
    val action: String = "",
    val path: String = "",
    val name: String = "",
    val input: String? = null,
)

@Serializable
internal data class DirPickerSetParamsWire(
    @SerialName("picker_id") val pickerId: String,
    val input: String? = null,
    @SerialName("show_hidden") val showHidden: Boolean? = null,
)

@Serializable
internal data class DirPickerConfirmParamsWire(
    @SerialName("picker_id") val pickerId: String,
    val input: String? = null,
)

@Serializable
internal data class DirPickerCloseParamsWire(@SerialName("picker_id") val pickerId: String)

@Serializable internal data class DirEntryWire(val name: String = "", val target: String = "")

@Serializable
internal data class DirShortcutWire(
    val kind: String = "",
    val path: String = "",
    val label: String = "",
)

@Serializable
internal data class DirPickerSnapshotWire(
    @SerialName("picker_id") val pickerId: String = "",
    @SerialName("state_seq") val stateSeq: Long = 0L,
    val stale: Boolean = false,
    val closed: Boolean = false,
    val path: String = "",
    val parent: String = "",
    val input: String = "",
    val status: String = "",
    val loading: Boolean = false,
    val checking: Boolean = false,
    val entries: List<DirEntryWire>? = null,
    val total: Int? = null,
    val truncated: Boolean = false,
    @SerialName("problem_kind") val problemKind: String = "",
    val problem: String = "",
    val unreachable: String = "",
    val shortcuts: List<DirShortcutWire>? = null,
    @SerialName("can_confirm") val canConfirm: Boolean = false,
    val dirty: Boolean = false,
    @SerialName("dim_list") val dimList: Boolean = false,
    @SerialName("show_hidden") val showHidden: Boolean = false,
    @SerialName("confirm_outcome") val confirmOutcome: String? = null,
    @SerialName("confirm_path") val confirmPath: String = "",
    @SerialName("unchecked_reason") val uncheckedReason: String = "",
    val off: Boolean = false,
)
