package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/** `zeta-hub` `init` 与 `phone.set_config` 共用的手机工具提供端配置（对应 `hub/mobile.phoneConfigParams`）。 */
@Serializable
data class PhoneConfigSpec(
    val phone: Boolean = false,
    val tools: List<JsonElement> = emptyList(),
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
    val tools: List<JsonElement> = emptyList(),
    val instructions: String = "",
    val device: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("keep_alive") val keepAlive: Boolean = false,
)

/** `phone.sync_notifications` RPC 参数。 */
@Serializable
internal data class PhoneSyncNotificationsParamsWire(
    val backend: String,
    @SerialName("device_id") val deviceId: String,
    val device: String,
    @SerialName("archive_id") val archiveId: String = "",
    val items: List<JsonObject>,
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
    @SerialName("phone_tools") val phoneTools: List<JsonElement> = emptyList(),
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
internal data class CallRequestWire(
    val method: String,
    val id: Long,
    val call: String,
    val params: JsonObject? = null,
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
    val reason: String = "",
)
