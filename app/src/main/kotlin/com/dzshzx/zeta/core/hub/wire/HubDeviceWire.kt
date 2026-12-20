package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable internal data class FetchHostKeyParamsWire(val target: String)

/** `hostkey.fetch` 的应答。 */
@Serializable
internal data class HostKeyInfoWire(
    val target: String = "",
    @SerialName("host_key") val hostKey: String = "",
    val fingerprint: String = "",
    val algorithm: String = "",
)

@Serializable
internal data class ProbeParamsWire(
    val target: String,
    val expected: String,
    val key: String? = null,
)

/** `probe`、`device.check` 的应答。 */
@Serializable
internal data class ProbeReplyWire(
    val token: String = "",
    val summary: String = "",
    @SerialName("host_key") val hostKey: String = "",
    @SerialName("host_key_changed") val hostKeyChanged: Boolean = false,
)

@Serializable internal data class DeviceReplyWire(val device: DeviceWire? = null)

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
