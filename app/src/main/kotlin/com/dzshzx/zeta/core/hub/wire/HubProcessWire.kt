package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/** `zeta-hub` `init` 与 `local.set_env` 共用的本机 Debian 环境配置（对应 `hub/mobile.LocalEnvParams`）。 */
@Serializable
data class LocalEnvSpec(
    val rootfs: String,
    val user: String,
    val uid: Int,
    val gid: Int,
    val home: String,
    @SerialName("default_cwd") val defaultCwd: String = "",
    val busybox: String = "",
    @SerialName("linux_name") val linuxName: String = "",
    @SerialName("android_user") val androidUser: Int = 0,
    @SerialName("display_name") val displayName: String = "",
)

/** `zeta-hub` `init` 与 `local.set_shared_folders` 共用的共享文件夹条目（对应 `client/hostlink.SharedFolder`）。 */
@Serializable data class SharedFolderSpec(val name: String, val source: String)

/** `zeta-hub` `init` 与 `phone.set_config` 共用的手机工具提供端配置（对应 `hub/mobile.phoneConfigParams`）。 */
@Serializable
data class PhoneConfigSpec(
    val phone: Boolean = false,
    val tools: List<JsonElement> = emptyList(),
    val instructions: String = "",
)

/** `local.set_shared_folders` RPC 参数。 */
@Serializable internal data class SetSharedFoldersParamsWire(val folders: List<SharedFolderSpec>)

/** `local.set_timezone` RPC 参数。 */
@Serializable internal data class SetTimeZoneParamsWire(val timezone: String)

/** `phone.set_config` RPC 参数（`enabled` 始终显式写出，关闭时通知中枢取消提供端注册）。 */
@Serializable
internal data class PhoneSetConfigParamsWire(
    val enabled: Boolean,
    val tools: List<JsonElement> = emptyList(),
    val instructions: String = "",
)

/** `away` RPC 参数。 */
@Serializable
internal data class AwayParamsWire(
    val away: Boolean,
    val watching: Boolean,
    val silent: Boolean? = null,
    val grace: Boolean? = null,
)

/** `state.delta` RPC 参数（`since` 始终显式写出，包括 `0`）。 */
@Serializable internal data class StateDeltaParamsWire(val since: Long, val cursor: String? = null)

// ---- stdio 进程协议请求与应答（对应 `hub/androidbridge`）----

@Serializable
internal data class InitParamsWire(
    val dir: String,
    val device: String,
    val lang: String = "",
    @SerialName("assets_dir") val assetsDir: String = "",
    @SerialName("asset_files") val assetFiles: Map<String, String> = emptyMap(),
    @SerialName("local_env") val localEnv: LocalEnvSpec? = null,
    @SerialName("shared_folders") val sharedFolders: List<SharedFolderSpec> = emptyList(),
    @SerialName("timezone") val timeZone: String = "",
    @SerialName("track_running") val trackRunning: Boolean? = null,
    val away: Boolean = false,
    val silent: Boolean = false,
    val phone: Boolean = false,
    @SerialName("phone_tools") val phoneTools: List<JsonElement> = emptyList(),
    @SerialName("phone_instructions") val phoneInstructions: String = "",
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
internal data class ParseSshConfigRequestWire(
    val method: String,
    val id: Long,
    val target: String,
    @SerialName("ssh_g_output") val sshGOutput: String = "",
    val home: String = "",
    @SerialName("local_user") val localUser: String = "",
    @SerialName("known_hosts_output") val knownHostsOutput: String = "",
)

@Serializable
internal data class MemoryKeyCandidateWire(
    val id: String,
    val name: String,
    val pem: String,
    val passphrase: String = "",
)

@Serializable
internal data class ProbeCandidatesRequestWire(
    val method: String,
    val id: Long,
    val target: String,
    val command: String,
    val name: String,
    val tz: String,
    @SerialName("timeout_ms") val timeoutMs: Long,
    @SerialName("include_store") val includeStore: Boolean,
    @SerialName("accept_host_key") val acceptHostKey: String? = null,
    @SerialName("trusted_host_keys") val trustedHostKeys: List<String>,
    val candidates: List<MemoryKeyCandidateWire>,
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
internal data class ParseSshConfigReplyWire(
    val target: String = "",
    val host: String = "",
    val user: String = "",
    val port: Int? = null,
    @SerialName("host_key_alias") val hostKeyAlias: String = "",
    @SerialName("lookup_key") val lookupKey: String = "",
    @SerialName("proxy_jump") val proxyJump: String = "",
    @SerialName("proxy_command") val proxyCommand: String = "",
    @SerialName("identity_files") val identityFiles: List<String>? = null,
    @SerialName("known_hosts_files") val knownHostsFiles: List<String>? = null,
    @SerialName("trusted_host_keys") val trustedHostKeys: List<String>? = null,
    val problem: String? = null,
)

@Serializable
internal data class ProbeCandidatesReplyWire(
    @SerialName("host_key") val hostKey: String? = null,
    @SerialName("trust_status") val trustStatus: String = "",
    @SerialName("matched_id") val matchedId: String? = null,
    @SerialName("matched_name") val matchedName: String? = null,
    @SerialName("matched_external") val matchedExternal: Boolean = false,
    @SerialName("matched_pem") val matchedPem: String? = null,
    @SerialName("matched_public_key") val matchedPublicKey: String? = null,
    @SerialName("matched_fingerprint") val matchedFingerprint: String? = null,
    @SerialName("matched_algorithm") val matchedAlgorithm: String? = null,
    @SerialName("needs_passphrase_id") val needsPassphraseId: String? = null,
    @SerialName("needs_passphrase_name") val needsPassphraseName: String? = null,
    @SerialName("timed_out") val timedOut: Boolean = false,
    val code: Int? = null,
    val stdout: String = "",
    val stderr: String = "",
    val problem: String? = null,
)

/** `zeta-hub` 主动推送的事件载荷（对应 `hub/mobile.Event`）。 */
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
