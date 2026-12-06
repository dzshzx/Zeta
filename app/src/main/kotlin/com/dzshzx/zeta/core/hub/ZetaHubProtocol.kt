package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.ssh.CandidateProbeReply
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemoryKeyCandidate
import com.dzshzx.zeta.core.ssh.SSH_CONNECTION_FAILED
import com.dzshzx.zeta.core.ssh.SshConfigParsed
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.io.IOException
import java.util.Base64
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/** `zeta-hub` `init` 中的本机 Debian 环境配置（对应 `hub/mobile.LocalEnvParams`）。 */
data class LocalEnvSpec(
    val rootfs: String,
    val user: String,
    val uid: Int,
    val gid: Int,
    val home: String,
    val defaultCwd: String = "",
    val busybox: String = "",
    val linuxName: String = "",
    val androidUser: Int = 0,
    val displayName: String = "",
)

/** `zeta-hub` `init` 中的共享文件夹条目（对应 `client/hostlink.SharedFolder`）。 */
data class SharedFolderSpec(val name: String, val source: String)

/** `zeta-hub` `init` 中的手机工具配置（对应 `hub/mobile.phoneConfigParams`）。 */
data class PhoneConfigSpec(val phone: Boolean = false, val mcpConfig: JsonElement? = null)

/** 传给 `zeta-hub` `init` 的初始化参数快照，拉起子进程时按当时的最新状态生成。 */
data class HubInitConfig(
    val dir: String,
    val device: String,
    val lang: String = "zh-Hans",
    val assetsDir: String = "",
    val assetFiles: Map<String, String> = emptyMap(),
    val localEnv: LocalEnvSpec? = null,
    val sharedFolders: List<SharedFolderSpec> = emptyList(),
    val timeZone: String = "",
    val trackRunning: Boolean? = null,
    /** 起来时界面不在眼前（应用在后台被拉起）：中枢先不订阅会话列表，见 [SessionHubBridge.setAway]。 */
    val away: Boolean = false,
    val phoneConfig: PhoneConfigSpec? = null,
)

/** `state.delta` 应答解析结果。 */
data class HubDelta(
    val seq: Long,
    val baseSeq: Long,
    val full: Boolean,
    val cursor: String? = null,
    val state: JsonObject? = null,
    val foregroundConvId: String? = null,
    val conversations: JsonArray? = null,
    val removedConvIds: List<String> = emptyList(),
    val raw: JsonObject,
)

/** `zeta-hub` 主动推送的结构化事件（对应 `hub/mobile.Event`）。 */
data class HubEvent(
    val seq: Long = 0L,
    val type: String,
    val convId: String,
    val backend: String,
    val sessionId: String = "",
    val key: String = "",
    val fromKey: String = "",
    val toKey: String = "",
    val title: String = "",
    val stopped: Boolean = false,
    val outcome: String = "",
    val text: String = "",
    val answer: String = "",
    val busy: Boolean = false,
    val reason: String = "",
    val raw: JsonObject,
)

/** `zeta-hub` 调用失败、握手失败或子进程不可用时抛出的异常。 */
class HubException(message: String, cause: Throwable? = null) : IOException(message, cause)

/**
 * `zeta-hub` 的应答或推送里有字段格式不对（有这个字段，但类型和约定的不一样）：两边对不上了。 和新旧版本间可选字段缺失（没有这个字段，按缺省处理）不同，
 * 不能当成「没有」悄悄过去，由调用方记诊断日志、丢掉这一份或请中枢整份重发。
 */
class HubFormatException(field: String, expected: String) :
    IllegalStateException("zeta-hub field \"$field\" is not $expected")

/** `zeta-hub` stdio JSON-line 协议编解码器（对齐 `hub/androidbridge`）。 */
internal object ZetaHubProtocol {
    const val PROTOCOL_VERSION = 1

    val json = Json { ignoreUnknownKeys = true }

    fun parseObject(line: String): JsonObject = json.parseToJsonElement(line).jsonObject

    fun encodeInit(id: Long, config: HubInitConfig): JsonObject = buildJsonObject {
        put("method", "init")
        put("id", id)
        putJsonObject("params") { putInitParams(config) }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putInitParams(config: HubInitConfig) {
        put("dir", config.dir)
        put("device", config.device)
        if (config.lang.isNotEmpty()) put("lang", config.lang)
        if (config.assetsDir.isNotEmpty()) put("assets_dir", config.assetsDir)
        putAssetFiles(config.assetFiles)
        config.localEnv?.let { putLocalEnv(it) }
        putSharedFolders(config.sharedFolders)
        if (config.timeZone.isNotEmpty()) put("timezone", config.timeZone)
        config.trackRunning?.let { put("track_running", it) }
        if (config.away) put("away", true)
        config.phoneConfig?.let { putPhoneConfig(it) }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putAssetFiles(
        assetFiles: Map<String, String>,
    ) {
        if (assetFiles.isEmpty()) return
        putJsonObject("asset_files") { assetFiles.forEach { (k, v) -> put(k, v) } }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putSharedFolders(
        folders: List<SharedFolderSpec>,
    ) {
        if (folders.isEmpty()) return
        putJsonArray("shared_folders") {
            folders.forEach { folder ->
                addJsonObject {
                    put("name", folder.name)
                    put("source", folder.source)
                }
            }
        }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putPhoneConfig(pc: PhoneConfigSpec) {
        if (pc.phone) put("phone", true)
        pc.mcpConfig?.let { put("mcp_config", it) }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putLocalEnv(env: LocalEnvSpec) {
        putJsonObject("local_env") {
            put("rootfs", env.rootfs)
            put("user", env.user)
            put("uid", env.uid)
            put("gid", env.gid)
            put("home", env.home)
            if (env.defaultCwd.isNotEmpty()) put("default_cwd", env.defaultCwd)
            if (env.busybox.isNotEmpty()) put("busybox", env.busybox)
            if (env.linuxName.isNotEmpty()) put("linux_name", env.linuxName)
            if (env.androidUser != 0) put("android_user", env.androidUser)
            if (env.displayName.isNotEmpty()) put("display_name", env.displayName)
        }
    }

    fun encodeCall(id: Long, callMethod: String, params: JsonObject): JsonObject = buildJsonObject {
        put("method", "call")
        put("id", id)
        put("call", callMethod)
        if (params.isNotEmpty()) put("params", params)
    }

    fun encodeSimple(id: Long, method: String): JsonObject = buildJsonObject {
        put("method", method)
        put("id", id)
    }

    fun encodeDropKey(id: Long, keyId: String): JsonObject = buildJsonObject {
        put("method", "drop_key")
        put("id", id)
        put("key", keyId)
    }

    fun encodeSetLang(id: Long, lang: String): JsonObject = buildJsonObject {
        put("method", "set_lang")
        put("id", id)
        put("lang", lang)
    }

    fun encodeParseKey(id: Long, keyText: String, passphrase: String): JsonObject =
        buildJsonObject {
            put("method", "parse_key")
            put("id", id)
            put("key_text", keyText)
            if (passphrase.isNotEmpty()) put("passphrase", passphrase)
        }

    fun encodeParseSshConfig(
        id: Long,
        target: String,
        sshGOutput: String,
        home: String,
        localUser: String,
        knownHostsOutput: String,
    ): JsonObject = buildJsonObject {
        put("method", "parse_ssh_config")
        put("id", id)
        put("target", target)
        if (sshGOutput.isNotEmpty()) put("ssh_g_output", sshGOutput)
        if (home.isNotEmpty()) put("home", home)
        if (localUser.isNotEmpty()) put("local_user", localUser)
        if (knownHostsOutput.isNotEmpty()) put("known_hosts_output", knownHostsOutput)
    }

    fun encodeProbeCandidates(
        id: Long,
        target: String,
        command: String,
        linuxName: String,
        timeZone: String,
        trustedHostKeys: List<String>,
        acceptHostKey: String?,
        candidates: List<MemoryKeyCandidate>,
        includeStore: Boolean,
        timeoutMs: Long,
    ): JsonObject = buildJsonObject {
        put("method", "probe_candidates")
        put("id", id)
        put("target", target)
        put("command", command)
        put("name", linuxName)
        put("tz", timeZone)
        put("timeout_ms", timeoutMs)
        put("include_store", includeStore)
        if (!acceptHostKey.isNullOrEmpty()) put("accept_host_key", acceptHostKey)
        putJsonArray("trusted_host_keys") { trustedHostKeys.forEach { add(JsonPrimitive(it)) } }
        putJsonArray("candidates") {
            candidates.forEach { c ->
                addJsonObject {
                    put("id", c.id)
                    put("name", c.name)
                    put("pem", c.pem)
                    if (c.passphrase.isNotEmpty()) put("passphrase", c.passphrase)
                }
            }
        }
    }

    fun encodeAnswer(
        id: Long,
        data: ByteArray? = null,
        addrs: List<String>? = null,
        keys: List<String>? = null,
        error: String? = null,
    ): JsonObject = buildJsonObject {
        put("method", "answer")
        put("id", id)
        data?.let { put("data", Base64.getEncoder().encodeToString(it)) }
        addrs?.let { list -> putJsonArray("addrs") { list.forEach { add(JsonPrimitive(it)) } } }
        keys?.let { list -> putJsonArray("keys") { list.forEach { add(JsonPrimitive(it)) } } }
        error?.let { put("error", it) }
    }

    fun decodeParseKey(answer: JsonObject): KeyParseResult {
        if (answer.flag("needs_passphrase")) return KeyParseResult.NeedsPassphrase
        val problem = answer.str("problem")
        if (problem != null) return KeyParseResult.Failed(problem)
        val pem = answer.str("pem").orEmpty()
        val pub = answer.str("public_key").orEmpty()
        val fp = answer.str("fingerprint").orEmpty()
        val alg = answer.str("algorithm").orEmpty()
        if (pem.isEmpty() || pub.isEmpty() || fp.isEmpty()) {
            return KeyParseResult.Failed(Strings.sshNoResponse())
        }
        return KeyParseResult.Ok(pem, pub, fp, alg)
    }

    fun decodeParseSshConfig(answer: JsonObject): SshConfigParsed =
        SshConfigParsed(
            target = answer.str("target").orEmpty(),
            host = answer.str("host").orEmpty(),
            user = answer.str("user").orEmpty(),
            port = answer.int("port") ?: 22,
            hostKeyAlias = answer.str("host_key_alias").orEmpty(),
            lookupKey = answer.str("lookup_key").orEmpty(),
            proxyJump = answer.str("proxy_jump").orEmpty(),
            proxyCommand = answer.str("proxy_command").orEmpty(),
            identityFiles = answer.stringList("identity_files"),
            knownHostsFiles = answer.stringList("known_hosts_files"),
            trustedHostKeys = answer.stringList("trusted_host_keys"),
            problem = answer.str("problem"),
        )

    fun decodeProbeCandidates(answer: JsonObject): CandidateProbeReply {
        val problem = answer.str("problem")
        val output =
            when {
                problem != null -> null
                answer.flag("timed_out") ->
                    CommandResult(-1, answer.str("stdout").orEmpty(), CommandResult.TIMEOUT)
                else ->
                    CommandResult(
                        answer.int("code") ?: SSH_CONNECTION_FAILED,
                        answer.str("stdout").orEmpty(),
                        answer.str("stderr").orEmpty(),
                    )
            }
        return CandidateProbeReply(
            hostKey = answer.str("host_key"),
            trustStatus = answer.str("trust_status").orEmpty(),
            matchedId = answer.str("matched_id")?.ifEmpty { null },
            matchedName = answer.str("matched_name")?.ifEmpty { null },
            matchedExternal = answer.flag("matched_external"),
            matchedPem = answer.str("matched_pem")?.ifEmpty { null },
            matchedPublicKey = answer.str("matched_public_key")?.ifEmpty { null },
            matchedFingerprint = answer.str("matched_fingerprint")?.ifEmpty { null },
            matchedAlgorithm = answer.str("matched_algorithm")?.ifEmpty { null },
            needsPassphraseId = answer.str("needs_passphrase_id")?.ifEmpty { null },
            needsPassphraseName = answer.str("needs_passphrase_name")?.ifEmpty { null },
            output = output,
            problem = problem,
        )
    }

    fun decodeDelta(obj: JsonObject): HubDelta {
        val full = obj.flag("full")
        val state = obj.optObject("state")
        val source = if (full && state != null) state else obj
        return HubDelta(
            seq = obj.long("seq") ?: state?.long("seq") ?: 0L,
            baseSeq = obj.long("base_seq") ?: 0L,
            full = full,
            cursor = obj.str("cursor")?.takeIf { it.isNotEmpty() },
            state = state,
            foregroundConvId = source.str("foreground_conv_id"),
            conversations = source.optArray("conversations"),
            removedConvIds = obj.stringList("removed_conv_ids"),
            raw = obj,
        )
    }

    fun decodeEvent(obj: JsonObject, seq: Long = 0L): HubEvent =
        HubEvent(
            seq = seq,
            type = obj.str("type").orEmpty(),
            convId = obj.str("conv_id").orEmpty(),
            backend = obj.str("backend").orEmpty(),
            sessionId = obj.str("session_id").orEmpty(),
            key = obj.str("key").orEmpty(),
            fromKey = obj.str("from_key").orEmpty(),
            toKey = obj.str("to_key").orEmpty(),
            title = obj.str("title").orEmpty(),
            stopped = obj.flag("stopped"),
            outcome = obj.str("outcome").orEmpty(),
            text = obj.str("text").orEmpty(),
            answer = obj.str("answer").orEmpty(),
            busy = obj.flag("busy"),
            reason = obj.str("reason").orEmpty(),
            raw = obj,
        )

    fun decodeBase64(text: String?): ByteArray =
        if (text.isNullOrEmpty()) ByteArray(0) else Base64.getDecoder().decode(text)

    fun JsonObject.flag(name: String): Boolean = bool(name) == true

    fun JsonObject.stringList(name: String): List<String> =
        arr(name)?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }.orEmpty()

    /** 可选的数组字段 [name]：没有或是 null 时是 null；有但不是数组时格式坏了，抛 [HubFormatException]。 */
    fun JsonObject.optArray(name: String): JsonArray? =
        when (val value = this[name]) {
            null,
            JsonNull -> null
            is JsonArray -> value
            else -> throw HubFormatException(name, "an array")
        }

    /** 可选的对象字段 [name]：没有或是 null 时是 null；有但不是对象时格式坏了，抛 [HubFormatException]。 */
    fun JsonObject.optObject(name: String): JsonObject? =
        when (val value = this[name]) {
            null,
            JsonNull -> null
            is JsonObject -> value
            else -> throw HubFormatException(name, "an object")
        }

    /** 数组字段 [name] 里的每一项都得是对象（[optArray] 缺省时是空的）；有一项不是时格式坏了，抛 [HubFormatException]。 */
    fun JsonObject.objectList(name: String): List<JsonObject> =
        optArray(name).orEmpty().map {
            it as? JsonObject ?: throw HubFormatException(name, "a list of objects")
        }
}
