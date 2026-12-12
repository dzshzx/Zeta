package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** `state.delta` 应答的强类型线协议模型（对应 `hub/mobile.StateDelta`）。 */
@Serializable
internal data class StateDeltaWire(
    val seq: Long = 0L,
    @SerialName("base_seq") val baseSeq: Long = 0L,
    val full: Boolean = false,
    val cursor: String? = null,
    val state: StateWire? = null,
    val devices: OptionalField<List<DeviceWire>?> = OptionalField.Absent,
    @SerialName("local_name") val localName: OptionalField<String?> = OptionalField.Absent,
    val listed: OptionalField<String?> = OptionalField.Absent,
    val backend: OptionalField<String?> = OptionalField.Absent,
    val sessions: OptionalField<List<SessionWire>?> = OptionalField.Absent,
    val problem: OptionalField<String?> = OptionalField.Absent,
    @SerialName("foreground_conv_id")
    val foregroundConvId: OptionalField<String?> = OptionalField.Absent,
    val conversations: OptionalField<List<ChatWire>?> = OptionalField.Absent,
    @SerialName("removed_conv_ids") val removedConvIds: List<String>? = null,
    val side: OptionalField<SideWire?> = OptionalField.Absent,
    @SerialName("accounts_changed") val accountsChanged: Boolean = false,
)

/** 全量状态快照（对应 `hub/mobile.State`）。 */
@Serializable
internal data class StateWire(
    val seq: Long = 0L,
    val devices: List<DeviceWire>? = null,
    @SerialName("local_name") val localName: String = "",
    val listed: String = "",
    val backend: String = "",
    val sessions: List<SessionWire>? = null,
    val problem: String = "",
    @SerialName("foreground_conv_id") val foregroundConvId: String = "",
    val conversations: List<ChatWire>? = null,
    val side: SideWire? = null,
)

/** 设备清单单行（对应 `hub/mobile.Device`）。 */
@Serializable
internal data class DeviceWire(
    val id: String = "",
    val harnesses: List<HarnessInfoWire>? = null,
    val name: String = "",
    @SerialName("custom_name") val customName: String = "",
    val hostname: String = "",
    val target: String = "",
    val home: String = "",
    @SerialName("default_cwd") val defaultCwd: String = "",
    val off: Boolean = false,
    @SerialName("host_key") val hostKey: String = "",
    val fingerprint: String = "",
    val via: String = "",
    val key: String = "",
    @SerialName("default_harness") val defaultHarness: String = "",
    val unavailable: String = "",
    @SerialName("needs_debian") val needsDebian: Boolean? = null,
)

/** 会话列表单行（对应 `hub/mobile.Session`）。 */
@Serializable
internal data class SessionWire(
    val backend: String = "",
    val id: String = "",
    val harness: String = "",
    val title: String = "",
    val place: String = "",
    val updated: Long = 0L,
    val pinned: Boolean = false,
    val external: Boolean = false,
    val ended: Boolean = false,
    val archived: Boolean = false,
    val activity: String = "",
    val tasks: Int = 0,
    val snippet: String = "",
    val draft: String = "",
    val file: String = "",
    val cwd: String = "",
    val preview: String = "",
    @SerialName("preview_code") val previewCode: String = "",
    @SerialName("session_link") val sessionLink: String = "",
)

/** 侧栏辅助状态（对应 `hub/mobile.Side`）。 */
@Serializable
internal data class SideWire(
    val searching: Boolean = false,
    val search: String = "",
    val background: List<BackgroundChatWire>? = null,
    val failed: String = "",
    @SerialName("drafts_forgotten") val draftsForgotten: List<String>? = null,
)

/** 侧栏后台对话单行（对应 `hub/mobile.BackgroundChat`）。 */
@Serializable
internal data class BackgroundChatWire(
    val backend: String = "",
    val id: String = "",
    val title: String = "",
    val activity: String = "",
    val tasks: Int = 0,
    val harness: String = "",
)

// ---- 会话列表 RPC 参数与应答 ----

@Serializable internal data class SessionRefWire(val backend: String, val id: String)

@Serializable
internal data class SessionMoveParamsWire(
    val backend: String,
    val id: String,
    val target: SessionRefWire? = null,
    @SerialName("target_pinned") val targetPinned: Boolean? = null,
    val below: Boolean = false,
)

@Serializable
internal data class SessionRenameParamsWire(
    val backend: String,
    val id: String,
    val title: String,
)

@Serializable
internal data class SessionArchiveParamsWire(
    val sessions: List<SessionRefWire>,
    val archived: Boolean,
    val confirmed: Boolean = false,
)

@Serializable
internal data class SessionBatchParamsWire(
    val sessions: List<SessionRefWire>,
    val confirmed: Boolean = false,
)

/** 可能需要二次确认的写操作应答（对应 `hub/mobile.ActionReply`）。 */
@Serializable
internal data class ActionConfirmWire(
    val title: String = "",
    val summary: String = "",
    val button: String = "",
)

@Serializable
internal data class ActionReplyWire(
    val ok: Boolean = false,
    val confirm: ActionConfirmWire? = null,
)

@Serializable internal data class PinsListReplyWire(val pins: List<String>? = null)

@Serializable internal data class PinsImportParamsWire(val pins: List<String>)
