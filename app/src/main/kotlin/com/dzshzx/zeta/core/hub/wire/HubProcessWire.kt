package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.EncodeDefault
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

/** 手机 MCP 工具定义的 `inputSchema` 字段。 */
@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class PhoneToolInputSchemaWire(
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val type: String = "object",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val properties: JsonObject = JsonObject(emptyMap()),
    val required: List<String>? = null,
)

/** 手机 MCP 工具定义的 `annotations` 字段。 */
@Serializable
data class PhoneToolAnnotationsWire(
    val readOnlyHint: Boolean = false,
)

/** 手机 MCP 工具定义（对应 `PhoneToolCatalog` 下发至 `zeta-hub` 的工具清单项）。 */
@Serializable
data class PhoneToolDefinitionWire(
    val name: String,
    val description: String = "",
    val inputSchema: PhoneToolInputSchemaWire = PhoneToolInputSchemaWire(),
    val annotations: PhoneToolAnnotationsWire? = null,
)

/** `zeta-hub` `init` 与 `phone.set_config` 共用的手机工具提供端配置（对应 `hub/mobile.phoneConfigParams`）。 */
@Serializable
data class PhoneConfigSpec(
    val phone: Boolean = false,
    val tools: List<PhoneToolDefinitionWire> = emptyList(),
    val instructions: String = "",
    val device: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("keep_alive") val keepAlive: Boolean = false,
)

/** `app.set_timezone` RPC 参数。 */
@Serializable internal data class SetTimeZoneParamsWire(val timezone: String)

/** `phone.set_config` RPC 参数（`enabled` 始终显式写出，关闭时通知中枢取消提供端注册）。 */
@Serializable
internal data class PhoneSetConfigParamsWire(
    val enabled: Boolean,
    val tools: List<PhoneToolDefinitionWire> = emptyList(),
    val instructions: String = "",
    val device: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("keep_alive") val keepAlive: Boolean = false,
)

/** 单条同步到远程主机的手机通知记录（对应 `helper/coreapi.PhoneNotificationItem`）。 */
@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class PhoneNotificationItemWire(
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val seq: Long = 0L,
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) @SerialName("dedup_key") val dedupKey: String = "",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) @SerialName("sbn_key") val sbnKey: String = "",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val pkg: String = "",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) @SerialName("post_time") val postTime: Long = 0L,
    val title: String = "",
    val body: String = "",
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val ongoing: Boolean = false,
    val category: String = "",
)

/** `phone.sync_notifications` RPC 参数（对应 `hub/mobile.phoneSyncNotificationsParams`）。 */
@Serializable
internal data class PhoneSyncNotificationsParamsWire(
    val backend: String,
    @SerialName("device_id") val deviceId: String,
    val device: String,
    @SerialName("archive_id") val archiveId: String = "",
    val items: List<PhoneNotificationItemWire>,
)

@Serializable
internal data class AwayParamsWire(
    val away: Boolean,
    val watching: Boolean,
    val silent: Boolean? = null,
    val grace: Boolean? = null,
)

/** `state.delta` RPC 参数（`since` 始终显式写出，包括 `0`）。 */
@Serializable internal data class StateDeltaParamsWire(val since: Long, val cursor: String? = null)

@Serializable
internal data class InitParamsWire(
    val protocol: Int,
    val dir: String,
    val device: String,
    @SerialName("device_id") val deviceId: String = "",
    val lang: String = "",
    @SerialName("assets_dir") val assetsDir: String = "",
    @SerialName("asset_files") val assetFiles: Map<String, String> = emptyMap(),
    @SerialName("timezone") val timeZone: String = "",
    @SerialName("track_running") val trackRunning: Boolean? = null,
    val away: Boolean = false,
    val silent: Boolean = false,
    val phone: Boolean = false,
    @SerialName("phone_tools") val phoneTools: List<PhoneToolDefinitionWire> = emptyList(),
    @SerialName("phone_instructions") val phoneInstructions: String = "",
    @SerialName("phone_keep_alive") val phoneKeepAlive: Boolean = false,
)

@Serializable
internal data class InitRequestWire(
    val method: String,
    val id: Long,
    val params: InitParamsWire,
)

@Serializable
internal data class CallRequestWire<T>(
    val method: String,
    val id: Long,
    val call: String,
    val params: T? = null,
)

@Serializable internal data class SimpleRequestWire(val method: String, val id: Long)

@Serializable
internal data class DropKeyRequestWire(val method: String, val id: Long, val key: String)

@Serializable
internal data class SetLangRequestWire(val method: String, val id: Long, val lang: String)

@Serializable
internal data class ParseKeyRequestWire(
    val method: String,
    val id: Long,
    @SerialName("key_text") val keyText: String,
    val passphrase: String = "",
)

@Serializable
internal data class AnswerRequestWire(
    val method: String,
    val id: Long,
    val data: String? = null,
    val addrs: List<String>? = null,
    val keys: List<String>? = null,
    val error: String? = null,
)

@Serializable
internal data class ParseKeyReplyWire(
    @SerialName("needs_passphrase") val needsPassphrase: Boolean = false,
    val problem: String? = null,
    val pem: String = "",
    @SerialName("public_key") val publicKey: String = "",
    val fingerprint: String = "",
    val algorithm: String = "",
)

/** 主机级手机工具推送事件的载荷（对应 `helper/internal/phonehub` `pushBase` 及 `phone.call` / `phone.cancel` 等）。 */
@Serializable
internal data class PhoneEventPayloadWire(
    val type: String = "",
    val conv: String = "",
    @SerialName("conv_key") val convKey: String = "",
    @SerialName("host_key") val hostKey: String = "",
    @SerialName("client_key") val clientKey: String = "",
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("request_id") val requestId: String = "",
    @SerialName("message_id") val messageId: String = "",
    val harness: String = "",
    val reason: String = "",
    val message: JsonObject? = null,
)

@Serializable
internal data class EventWire(
    val type: String = "",
    @SerialName("conv_id") val convId: String = "",
    val backend: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val key: String = "",
    @SerialName("from_key") val fromKey: String = "",
    @SerialName("to_key") val toKey: String = "",
    val title: String = "",
    val stopped: Boolean = false,
    val outcome: String = "",
    val text: String = "",
    val preview: String = "",
    val answer: String = "",
    val busy: Boolean = false,
    val prompts: List<UserPromptWire>? = null,
    val unattended: UnattendedWire? = null,
    val payload: PhoneEventPayloadWire? = null,
    val reason: String = "",
)
