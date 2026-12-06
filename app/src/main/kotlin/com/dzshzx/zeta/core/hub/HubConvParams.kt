package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.replyJson
import com.dzshzx.zeta.core.hub.wire.AnswerPromptParamsWire
import com.dzshzx.zeta.core.hub.wire.BgOpenAndSendParamsWire
import com.dzshzx.zeta.core.hub.wire.ChoiceParamsWire
import com.dzshzx.zeta.core.hub.wire.ConvImageWire
import com.dzshzx.zeta.core.hub.wire.ConvNewParamsWire
import com.dzshzx.zeta.core.hub.wire.ConvOpenParamsWire
import com.dzshzx.zeta.core.hub.wire.ConvRefParamsWire
import com.dzshzx.zeta.core.hub.wire.ConvSendParamsWire
import com.dzshzx.zeta.core.hub.wire.ElicitPromptParamsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.McpReplyParamsWire
import com.dzshzx.zeta.core.hub.wire.RewriteImageWire
import com.dzshzx.zeta.core.hub.wire.RewriteParamsWire
import com.dzshzx.zeta.core.hub.wire.SetSharedFoldersParamsWire
import com.dzshzx.zeta.core.hub.wire.UnattendedWire
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/** 后台无界面运行的元数据（对应 `hub.Unattended`）。 */
data class HubUnattendedSpec(
    val runId: String = "",
    val name: String = "",
    val source: String = "",
    val onlyOnChange: Boolean = false,
)

/** 后台无界面打开并发送的参数（对应 `hub.BackgroundOpenSpec`）。 */
data class HubBackgroundSendSpec(
    val backend: String,
    val cwd: String = "",
    val sessionId: String = "",
    val file: String = "",
    val title: String = "",
    val harness: String = "",
    val model: String = "",
    val effort: String = "",
    val hint: String = "",
    val text: String = "",
    val images: List<ConvImage> = emptyList(),
    val mode: String = "",
    val allowAll: Boolean = false,
    val rules: JsonObject? = null,
    val unattended: HubUnattendedSpec? = null,
    val key: String = "",
)

/** 构造发往 `zeta-hub` 对话与本机门控 RPC 的 JSON 参数（统一经 `core/hub/wire` `@Serializable` DTO 编码）。 */
internal object HubConvParams {
    fun refParams(convId: String): JsonObject =
        HubWireJson.encodeObject(ConvRefParamsWire.serializer(), ConvRefParamsWire(convId))

    fun mcpReplyParams(convId: String, requestId: String, response: JsonElement): JsonObject =
        HubWireJson.encodeObject(
            McpReplyParamsWire.serializer(),
            McpReplyParamsWire(convId, requestId, response),
        )

    fun openParams(
        backend: String,
        sessionId: String,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    ): JsonObject =
        HubWireJson.encodeObject(
            ConvOpenParamsWire.serializer(),
            ConvOpenParamsWire(
                backend = backend,
                id = sessionId,
                file = file?.ifEmpty { null },
                cwd = cwd,
                title = title,
                harness = harness,
            ),
        )

    /** [key] 是核心里还没有会话号的那个对话（`conv.state` 的 key）：不空时中枢接回它，核心里已经没有时照新对话打开。 */
    fun newParams(backend: String, cwd: String, harness: String, key: String = ""): JsonObject =
        HubWireJson.encodeObject(
            ConvNewParamsWire.serializer(),
            ConvNewParamsWire(backend = backend, cwd = cwd, harness = harness, key = key),
        )

    fun sendParams(
        text: String,
        images: List<ConvImage> = emptyList(),
        files: List<String> = emptyList(),
        mode: String? = null,
        rules: JsonObject? = null,
        unattended: HubUnattendedSpec? = null,
        allowAll: Boolean = false,
    ): JsonObject =
        HubWireJson.encodeObject(
            ConvSendParamsWire.serializer(),
            ConvSendParamsWire(
                text = text,
                images = images.map(::toWireImage),
                files = files,
                mode = mode?.ifEmpty { null },
                allowAll = allowAll,
                rules = rules,
                unattended = unattended?.let(::toWireUnattended),
            ),
        )

    fun bgOpenAndSendParams(spec: HubBackgroundSendSpec): JsonObject =
        HubWireJson.encodeObject(
            BgOpenAndSendParamsWire.serializer(),
            BgOpenAndSendParamsWire(
                backend = spec.backend,
                cwd = spec.cwd,
                sessionId = spec.sessionId,
                key = spec.key,
                file = spec.file,
                title = spec.title,
                harness = spec.harness,
                model = spec.model,
                effort = spec.effort,
                hint = spec.hint,
                text = spec.text,
                images = spec.images.map(::toWireImage),
                mode = spec.mode,
                allowAll = spec.allowAll,
                rules = spec.rules,
                unattended = spec.unattended?.let(::toWireUnattended),
            ),
        )

    fun answerParams(requestId: String, reply: PermissionReply): JsonObject =
        HubWireJson.encodeObject(
            AnswerPromptParamsWire.serializer(),
            AnswerPromptParamsWire(requestId, replyJson(reply)),
        )

    fun elicitParams(
        requestId: String,
        action: String,
        values: Map<String, List<String>>?,
    ): JsonObject =
        HubWireJson.encodeObject(
            ElicitPromptParamsWire.serializer(),
            ElicitPromptParamsWire(requestId, action, values),
        )

    fun rewriteParams(
        target: String,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
    ): JsonObject =
        HubWireJson.encodeObject(
            RewriteParamsWire.serializer(),
            RewriteParamsWire(
                target = target,
                text = text,
                images = images.map { RewriteImageWire(it.data, it.original) },
                files = files,
            ),
        )

    fun choiceParams(value: String?): JsonObject =
        HubWireJson.encodeObject(ChoiceParamsWire.serializer(), ChoiceParamsWire(value))

    fun localEnvParams(env: LocalEnvSpec): JsonObject =
        HubWireJson.encodeObject(LocalEnvSpec.serializer(), env)

    fun sharedFoldersParams(folders: List<SharedFolderSpec>): JsonObject =
        HubWireJson.encodeObject(
            SetSharedFoldersParamsWire.serializer(),
            SetSharedFoldersParamsWire(folders),
        )

    private fun toWireImage(im: ConvImage): ConvImageWire =
        ConvImageWire(mediaType = im.mediaType, data = im.data, original = im.original)

    private fun toWireUnattended(u: HubUnattendedSpec): UnattendedWire =
        UnattendedWire(
            runId = u.runId,
            name = u.name,
            source = u.source,
            onlyOnChange = u.onlyOnChange,
        )
}
