package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.wire.AnswerRequestWire
import com.dzshzx.zeta.core.hub.wire.CallRequestWire
import com.dzshzx.zeta.core.hub.wire.DropKeyRequestWire
import com.dzshzx.zeta.core.hub.wire.EventWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.InitParamsWire
import com.dzshzx.zeta.core.hub.wire.InitRequestWire
import com.dzshzx.zeta.core.hub.wire.MemoryKeyCandidateWire
import com.dzshzx.zeta.core.hub.wire.ParseKeyReplyWire
import com.dzshzx.zeta.core.hub.wire.ParseKeyRequestWire
import com.dzshzx.zeta.core.hub.wire.ParseSshConfigReplyWire
import com.dzshzx.zeta.core.hub.wire.ParseSshConfigRequestWire
import com.dzshzx.zeta.core.hub.wire.ProbeCandidatesReplyWire
import com.dzshzx.zeta.core.hub.wire.ProbeCandidatesRequestWire
import com.dzshzx.zeta.core.hub.wire.SetLangRequestWire
import com.dzshzx.zeta.core.hub.wire.SimpleRequestWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.ssh.CandidateProbeReply
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemoryKeyCandidate
import com.dzshzx.zeta.core.ssh.SSH_CONNECTION_FAILED
import com.dzshzx.zeta.core.ssh.SshConfigParsed
import com.dzshzx.zeta.i18n.Strings
import java.io.IOException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/** `zeta-hub` `init` 与 `local.set_env` 共用的本机 Debian 环境配置（定义归于 `core/hub/wire`）。 */
typealias LocalEnvSpec = com.dzshzx.zeta.core.hub.wire.LocalEnvSpec

/** `zeta-hub` `init` 与 `local.set_shared_folders` 共用的共享文件夹条目（定义归于 `core/hub/wire`）。 */
typealias SharedFolderSpec = com.dzshzx.zeta.core.hub.wire.SharedFolderSpec

/** `zeta-hub` `init` 与 `phone.set_config` 共用的手机工具配置（定义归于 `core/hub/wire`）。 */
typealias PhoneConfigSpec = com.dzshzx.zeta.core.hub.wire.PhoneConfigSpec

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
    /** 起来时屏幕已息屏：中枢直接进入息屏静默态，暂停流式增量与非登录态额度订阅。 */
    val silent: Boolean = false,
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
) {
    /** 由 [ZetaHubProtocol.decodeDelta] 预解码的强类型协议载荷，供各桥接复用、避免重复解析。 */
    internal var wire: StateDeltaWire? = null
}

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
    val preview: String = "",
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

/**
 * `zeta-hub` stdio JSON-line 协议编解码器（经 `core/hub/wire` `@Serializable` DTO 实现，对齐
 * `hub/androidbridge`）。
 */
internal object ZetaHubProtocol {
    const val PROTOCOL_VERSION = 1

    val json: Json = HubWireJson.json

    fun parseObject(line: String): JsonObject = HubWireJson.parseObject(line)

    fun encodeInit(id: Long, config: HubInitConfig): JsonObject =
        HubWireJson.encodeObject(
            InitRequestWire.serializer(),
            InitRequestWire(
                method = "init",
                id = id,
                params =
                    InitParamsWire(
                        dir = config.dir,
                        device = config.device,
                        lang = config.lang,
                        assetsDir = config.assetsDir,
                        assetFiles = config.assetFiles,
                        localEnv = config.localEnv,
                        sharedFolders = config.sharedFolders,
                        timeZone = config.timeZone,
                        trackRunning = config.trackRunning,
                        away = config.away,
                        silent = config.silent,
                        phone = config.phoneConfig?.phone == true,
                        phoneTools = config.phoneConfig?.tools.orEmpty(),
                        phoneInstructions = config.phoneConfig?.instructions.orEmpty(),
                    ),
            ),
        )

    fun encodeCall(id: Long, callMethod: String, params: JsonObject): JsonObject =
        HubWireJson.encodeObject(
            CallRequestWire.serializer(),
            CallRequestWire(
                method = "call",
                id = id,
                call = callMethod,
                params = params.takeIf { it.isNotEmpty() },
            ),
        )

    fun encodeSimple(id: Long, method: String): JsonObject =
        HubWireJson.encodeObject(SimpleRequestWire.serializer(), SimpleRequestWire(method, id))

    fun encodeDropKey(id: Long, keyId: String): JsonObject =
        HubWireJson.encodeObject(
            DropKeyRequestWire.serializer(),
            DropKeyRequestWire("drop_key", id, keyId),
        )

    fun encodeSetLang(id: Long, lang: String): JsonObject =
        HubWireJson.encodeObject(
            SetLangRequestWire.serializer(),
            SetLangRequestWire("set_lang", id, lang),
        )

    fun encodeParseKey(id: Long, keyText: String, passphrase: String): JsonObject =
        HubWireJson.encodeObject(
            ParseKeyRequestWire.serializer(),
            ParseKeyRequestWire("parse_key", id, keyText, passphrase),
        )

    fun encodeParseSshConfig(
        id: Long,
        target: String,
        sshGOutput: String,
        home: String,
        localUser: String,
        knownHostsOutput: String,
    ): JsonObject =
        HubWireJson.encodeObject(
            ParseSshConfigRequestWire.serializer(),
            ParseSshConfigRequestWire(
                method = "parse_ssh_config",
                id = id,
                target = target,
                sshGOutput = sshGOutput,
                home = home,
                localUser = localUser,
                knownHostsOutput = knownHostsOutput,
            ),
        )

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
    ): JsonObject =
        HubWireJson.encodeObject(
            ProbeCandidatesRequestWire.serializer(),
            ProbeCandidatesRequestWire(
                method = "probe_candidates",
                id = id,
                target = target,
                command = command,
                name = linuxName,
                tz = timeZone,
                timeoutMs = timeoutMs,
                includeStore = includeStore,
                acceptHostKey = acceptHostKey?.ifEmpty { null },
                trustedHostKeys = trustedHostKeys,
                candidates =
                    candidates.map {
                        MemoryKeyCandidateWire(it.id, it.name, it.pem, it.passphrase)
                    },
            ),
        )

    fun encodeAnswer(
        id: Long,
        data: ByteArray? = null,
        addrs: List<String>? = null,
        keys: List<String>? = null,
        error: String? = null,
    ): JsonObject =
        HubWireJson.encodeObject(
            AnswerRequestWire.serializer(),
            AnswerRequestWire(
                method = "answer",
                id = id,
                data = data?.let(HubWireJson::encodeBase64),
                addrs = addrs,
                keys = keys,
                error = error,
            ),
        )

    fun decodeParseKey(answer: JsonObject): KeyParseResult {
        val wire = HubWireJson.decode(ParseKeyReplyWire.serializer(), answer, "parse_key")
        if (wire.needsPassphrase) return KeyParseResult.NeedsPassphrase
        if (wire.problem != null) return KeyParseResult.Failed(wire.problem)
        if (wire.pem.isEmpty() || wire.publicKey.isEmpty() || wire.fingerprint.isEmpty()) {
            return KeyParseResult.Failed(Strings.sshNoResponse())
        }
        return KeyParseResult.Ok(wire.pem, wire.publicKey, wire.fingerprint, wire.algorithm)
    }

    fun decodeParseSshConfig(answer: JsonObject): SshConfigParsed {
        val wire =
            HubWireJson.decode(ParseSshConfigReplyWire.serializer(), answer, "parse_ssh_config")
        return SshConfigParsed(
            target = wire.target,
            host = wire.host,
            user = wire.user,
            port = wire.port ?: 22,
            hostKeyAlias = wire.hostKeyAlias,
            lookupKey = wire.lookupKey,
            proxyJump = wire.proxyJump,
            proxyCommand = wire.proxyCommand,
            identityFiles = wire.identityFiles.orEmpty(),
            knownHostsFiles = wire.knownHostsFiles.orEmpty(),
            trustedHostKeys = wire.trustedHostKeys.orEmpty(),
            problem = wire.problem,
        )
    }

    fun decodeProbeCandidates(answer: JsonObject): CandidateProbeReply {
        val wire =
            HubWireJson.decode(ProbeCandidatesReplyWire.serializer(), answer, "probe_candidates")
        val output =
            when {
                wire.problem != null -> null
                wire.timedOut -> CommandResult(-1, wire.stdout, CommandResult.TIMEOUT)
                else -> CommandResult(wire.code ?: SSH_CONNECTION_FAILED, wire.stdout, wire.stderr)
            }
        return CandidateProbeReply(
            hostKey = wire.hostKey,
            trustStatus = wire.trustStatus,
            matchedId = wire.matchedId?.ifEmpty { null },
            matchedName = wire.matchedName?.ifEmpty { null },
            matchedExternal = wire.matchedExternal,
            matchedPem = wire.matchedPem?.ifEmpty { null },
            matchedPublicKey = wire.matchedPublicKey?.ifEmpty { null },
            matchedFingerprint = wire.matchedFingerprint?.ifEmpty { null },
            matchedAlgorithm = wire.matchedAlgorithm?.ifEmpty { null },
            needsPassphraseId = wire.needsPassphraseId?.ifEmpty { null },
            needsPassphraseName = wire.needsPassphraseName?.ifEmpty { null },
            output = output,
            problem = wire.problem,
        )
    }

    fun decodeDelta(obj: JsonObject): HubDelta {
        val wire = HubWireJson.decode(StateDeltaWire.serializer(), obj, "state.delta")
        val state = obj.optObject("state")
        val source = if (wire.full && state != null) state else obj
        val seq = if (wire.seq != 0L) wire.seq else (wire.state?.seq ?: 0L)
        val fgId =
            if (wire.full && wire.state != null) wire.state.foregroundConvId
            else wire.foregroundConvId.valueOrNull()
        return HubDelta(
                seq = seq,
                baseSeq = wire.baseSeq,
                full = wire.full,
                cursor = wire.cursor?.takeIf { it.isNotEmpty() },
                state = state,
                foregroundConvId = fgId,
                conversations = source.optArray("conversations"),
                removedConvIds = wire.removedConvIds.orEmpty().filter { it.isNotEmpty() },
                raw = obj,
            )
            .also { it.wire = wire }
    }

    fun decodeEvent(obj: JsonObject, seq: Long = 0L): HubEvent {
        val wire = HubWireJson.decode(EventWire.serializer(), obj, "event")
        return HubEvent(
            seq = seq,
            type = wire.type,
            convId = wire.convId,
            backend = wire.backend,
            sessionId = wire.sessionId,
            key = wire.key,
            fromKey = wire.fromKey,
            toKey = wire.toKey,
            title = wire.title,
            stopped = wire.stopped,
            outcome = wire.outcome,
            text = wire.text,
            preview = wire.preview,
            answer = wire.answer,
            busy = wire.busy,
            reason = wire.reason,
            raw = obj,
        )
    }

    fun decodeBase64(text: String?): ByteArray = HubWireJson.decodeBase64(text)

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
