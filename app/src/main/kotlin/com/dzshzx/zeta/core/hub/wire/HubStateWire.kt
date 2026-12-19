package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
internal data class StateDeltaWire(
    val seq: Long = 0L,
    @SerialName("base_seq") val baseSeq: Long = 0L,
    val full: Boolean = false,
    val cursor: String? = null,
    val state: StateWire? = null,
    val devices: OptionalField<List<DeviceWire>?> = OptionalField.Absent,
    @SerialName("devices_degraded") val devicesDegraded: Boolean = false,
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

@Serializable
internal data class StateWire(
    val seq: Long = 0L,
    val devices: List<DeviceWire>? = null,
    @SerialName("devices_degraded") val devicesDegraded: Boolean = false,
    val listed: String = "",
    val backend: String = "",
    val sessions: List<SessionWire>? = null,
    val problem: String = "",
    @SerialName("foreground_conv_id") val foregroundConvId: String = "",
    val conversations: List<ChatWire>? = null,
    val side: SideWire? = null,
)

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
    val key: String = "",
    @SerialName("default_harness") val defaultHarness: String = "",
    @SerialName("auto_title") val autoTitle: Boolean = true,
    @SerialName("auto_compact_percent") val autoCompactPercent: Int = 0,
    @SerialName("idle_minutes") val idleMinutes: Int = 10,
    @SerialName("settings_ready") val settingsReady: Boolean = false,
    val unavailable: String = "",
)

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
    @SerialName("can_end") val canEnd: Boolean = false,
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

@Serializable
internal data class SideWire(
    val searching: Boolean = false,
    val search: String = "",
    val background: List<BackgroundChatWire>? = null,
    val failed: String = "",
    @SerialName("drafts_forgotten") val draftsForgotten: List<String>? = null,
)

@Serializable
internal data class BackgroundChatWire(
    val backend: String = "",
    val id: String = "",
    val title: String = "",
    val activity: String = "",
    val tasks: Int = 0,
    val harness: String = "",
)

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
internal data class SessionLookupParamsWire(
    val backend: String,
    val ids: List<String>,
)

@Serializable
internal data class SessionLookupReplyWire(
    val sessions: List<SessionWire> = emptyList(),
)

@Serializable
internal data class SessionLookupAnyParamsWire(
    val id: String,
    @SerialName("preferred_backend") val preferredBackend: String = "",
)

@Serializable
internal data class SessionLookupAnyReplyWire(
    val found: Boolean = false,
    val session: SessionWire? = null,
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
