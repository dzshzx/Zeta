package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.conv.toUserPrompt
import com.dzshzx.zeta.core.hub.wire.AnswerRequestWire
import com.dzshzx.zeta.core.hub.wire.CallRequestWire
import com.dzshzx.zeta.core.hub.wire.DropKeyRequestWire
import com.dzshzx.zeta.core.hub.wire.EventWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.InitParamsWire
import com.dzshzx.zeta.core.hub.wire.InitRequestWire
import com.dzshzx.zeta.core.hub.wire.ParseKeyReplyWire
import com.dzshzx.zeta.core.hub.wire.ParseKeyRequestWire
import com.dzshzx.zeta.core.hub.wire.SetLangRequestWire
import com.dzshzx.zeta.core.hub.wire.SimpleRequestWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.UserPromptWire
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.i18n.Strings
import java.io.IOException
import kotlinx.serialization.KSerializer
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/** `zeta-hub` `init` 与 `phone.set_config` 共用的手机工具配置（定义归于 `core/hub/wire`）。 */
typealias PhoneConfigSpec = com.dzshzx.zeta.core.hub.wire.PhoneConfigSpec

/** 传给 `zeta-hub` `init` 的初始化参数快照，拉起子进程时按当时的最新状态生成。 */
data class HubInitConfig(
    val dir: String,
    val device: String,
    val deviceId: String = "",
    val lang: String = "zh-Hans",
    val assetsDir: String = "",
    val assetFiles: Map<String, String> = emptyMap(),
    val timeZone: String = "",
    val trackRunning: Boolean? = null,
    /** 起来时界面不在眼前（应用在后台被拉起）：中枢先不订阅会话列表，见 [SessionHubBridge.setAway]。 */
    val away: Boolean = false,
    /** 起来时屏幕已息屏：中枢直接进入息屏静默态，暂停流式增量与额度订阅。 */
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
    val prompts: List<UserPrompt>? = null,
)

/** `zeta-hub` 调用失败、握手失败或子进程不可用时抛出的异常。 */
class HubException(message: String, cause: Throwable? = null, val code: String = "") :
    IOException(message, cause) {
    val isProtocolMismatch: Boolean
        get() = ZetaHubProtocol.isProtocolMismatch(code)
}

/**
 * `zeta-hub` 的应答或推送里有字段格式不对（有这个字段，但类型和约定的不一样）：两边对不上了。与同版本可选字段省略（按缺省处理）不同，
 * 不能当成「没有」悄悄过去，由调用方记诊断日志、丢掉这一份或请中枢整份重发。
 */
class HubFormatException(field: String, expected: String) :
    IllegalStateException("zeta-hub field \"$field\" is not $expected")

internal object ZetaHubProtocol {
    const val PROTOCOL_VERSION = 3
    const val CODE_PROTOCOL_MISMATCH = "protocol_mismatch"

    val json: Json = HubWireJson.json

    /** 严格按结构化错误码判定协议版本不匹配；不对普通 RPC 自由错误文本做子串嗅探。 */
    fun isProtocolMismatch(code: String?): Boolean = code == CODE_PROTOCOL_MISMATCH

    fun parseObject(line: String): JsonObject = HubWireJson.parseObject(line)

    fun encodeInit(id: Long, config: HubInitConfig): JsonObject =
        HubWireJson.encodeObject(
            InitRequestWire.serializer(),
            InitRequestWire(
                method = "init",
                id = id,
                params =
                    InitParamsWire(
                        protocol = PROTOCOL_VERSION,
                        dir = config.dir,
                        device = config.device,
                        deviceId =
                            config.deviceId.ifEmpty { config.phoneConfig?.deviceId.orEmpty() },
                        lang = config.lang,
                        assetsDir = config.assetsDir,
                        assetFiles = config.assetFiles,
                        timeZone = config.timeZone,
                        trackRunning = config.trackRunning,
                        away = config.away,
                        silent = config.silent,
                        phone = config.phoneConfig?.phone == true,
                        phoneTools = config.phoneConfig?.tools.orEmpty(),
                        phoneInstructions = config.phoneConfig?.instructions.orEmpty(),
                        phoneKeepAlive = config.phoneConfig?.keepAlive == true,
                    ),
            ),
        )

    fun encodeCall(id: Long, callMethod: String, params: JsonObject): JsonObject =
        HubWireJson.encodeObject(
            CallRequestWire.serializer(JsonObject.serializer()),
            CallRequestWire(
                method = "call",
                id = id,
                call = callMethod,
                params = params.takeIf { it.isNotEmpty() },
            ),
        )

    fun <T> encodeCall(
        id: Long,
        callMethod: String,
        serializer: KSerializer<T>,
        params: T?,
    ): JsonObject =
        HubWireJson.encodeObject(
            CallRequestWire.serializer(serializer),
            CallRequestWire(method = "call", id = id, call = callMethod, params = params),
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
            prompts = wire.prompts?.mapNotNull(UserPromptWire::toUserPrompt),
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
