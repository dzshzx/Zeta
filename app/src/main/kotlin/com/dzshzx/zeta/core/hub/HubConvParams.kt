package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.replyJson
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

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
    val mode: String = "",
    val rules: JsonObject? = null,
    val unattended: HubUnattendedSpec? = null,
)

/**
 * 指一个后台活跃对话（对应 `hub.ConvRef`）：[convId] 是中枢交出的编号（不知道时为空）；编号在 `zeta-hub` 子进程重启后作废，这时中枢按 [backend] 与
 * [sessionId] 找（没开着就在后台打开它），没有会话号时按核心给的 [key] 找（没开着时只接回核心里那一个，不另开）。
 */
internal data class HubConvRef(
    val convId: String,
    val backend: String,
    val sessionId: String?,
    val key: String = "",
)

/** 构造发往 `zeta-hub` 对话与本机门控 RPC 的 JSON 参数。 */
internal object HubConvParams {
    fun refParams(ref: HubConvRef): JsonObject = buildJsonObject { putRef(ref) }

    fun mcpReplyParams(ref: HubConvRef, requestId: String, response: JsonElement): JsonObject =
        buildJsonObject {
            putRef(ref)
            put("request_id", requestId)
            put("response", response)
        }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putRef(ref: HubConvRef) {
        put("conv_id", ref.convId)
        if (ref.backend.isNotEmpty()) put("backend", ref.backend)
        if (!ref.sessionId.isNullOrEmpty()) put("session_id", ref.sessionId)
        if (ref.key.isNotEmpty()) put("key", ref.key)
    }

    fun openParams(
        backend: String,
        sessionId: String,
        file: String?,
        cwd: String,
        title: String,
        harness: String,
    ): JsonObject = buildJsonObject {
        put("backend", backend)
        put("id", sessionId)
        if (!file.isNullOrEmpty()) put("file", file)
        if (cwd.isNotEmpty()) put("cwd", cwd)
        if (title.isNotEmpty()) put("title", title)
        if (harness.isNotEmpty()) put("harness", harness)
    }

    /** [key] 是核心里还没有会话号的那个对话（`conv.state` 的 key）：不空时中枢接回它，核心里已经没有时照新对话打开。 */
    fun newParams(backend: String, cwd: String, harness: String, key: String = ""): JsonObject =
        buildJsonObject {
            put("backend", backend)
            if (cwd.isNotEmpty()) put("cwd", cwd)
            if (harness.isNotEmpty()) put("harness", harness)
            if (key.isNotEmpty()) put("key", key)
        }

    fun sendParams(
        text: String,
        images: List<ConvImage>,
        files: List<String>,
        mode: String?,
        rules: JsonObject?,
    ): JsonObject = buildJsonObject {
        put("text", text)
        if (images.isNotEmpty()) {
            putJsonArray("images") {
                images.forEach { im ->
                    addJsonObject {
                        put("media_type", im.mediaType)
                        put("data", im.data)
                        if (im.original.isNotEmpty()) put("original", im.original)
                    }
                }
            }
        }
        if (files.isNotEmpty()) put("files", JsonArray(files.map(::JsonPrimitive)))
        if (!mode.isNullOrEmpty()) put("mode", mode)
        if (rules != null) put("rules", rules)
    }

    fun bgOpenAndSendParams(spec: HubBackgroundSendSpec): JsonObject = buildJsonObject {
        put("backend", spec.backend)
        putIfNotEmpty("cwd", spec.cwd)
        putIfNotEmpty("session_id", spec.sessionId)
        putIfNotEmpty("file", spec.file)
        putIfNotEmpty("title", spec.title)
        putIfNotEmpty("harness", spec.harness)
        putIfNotEmpty("model", spec.model)
        putIfNotEmpty("effort", spec.effort)
        putIfNotEmpty("hint", spec.hint)
        putIfNotEmpty("text", spec.text)
        putIfNotEmpty("mode", spec.mode)
        spec.rules?.let { put("rules", it) }
        spec.unattended?.let { putUnattended(it) }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putIfNotEmpty(
        key: String,
        value: String,
    ) {
        if (value.isNotEmpty()) put(key, value)
    }

    fun bgSendParams(
        ref: HubConvRef,
        text: String,
        mode: String?,
        rules: JsonObject?,
        unattended: HubUnattendedSpec?,
    ): JsonObject = buildJsonObject {
        putRef(ref)
        put("text", text)
        if (!mode.isNullOrEmpty()) put("mode", mode)
        rules?.let { put("rules", it) }
        unattended?.let { putUnattended(it) }
    }

    fun answerParams(requestId: String, reply: PermissionReply): JsonObject = buildJsonObject {
        put("request_id", requestId)
        put("reply", replyJson(reply))
    }

    fun bgReplyParams(ref: HubConvRef, requestId: String, reply: PermissionReply): JsonObject =
        buildJsonObject {
            putRef(ref)
            put("request_id", requestId)
            put("reply", replyJson(reply))
        }

    fun elicitParams(
        requestId: String,
        action: String,
        values: Map<String, List<String>>?,
    ): JsonObject = buildJsonObject {
        put("request_id", requestId)
        put("action", action)
        values?.let { v ->
            put(
                "values",
                JsonObject(v.mapValues { JsonArray(it.value.map(::JsonPrimitive)) }),
            )
        }
    }

    fun rewriteParams(
        target: String,
        text: String,
        images: List<ConvImage>,
        files: List<String>,
    ): JsonObject = buildJsonObject {
        put("target", target)
        put("text", text)
        if (images.isNotEmpty()) {
            putJsonArray("images") {
                images.forEach { im ->
                    addJsonObject {
                        put("data", im.data)
                        if (im.original.isNotEmpty()) put("original", im.original)
                    }
                }
            }
        }
        if (files.isNotEmpty()) put("files", JsonArray(files.map(::JsonPrimitive)))
    }

    fun choiceParams(value: String?): JsonObject = buildJsonObject {
        put("value", value?.let(::JsonPrimitive) ?: JsonNull)
    }

    fun presetParams(model: String?, effort: String?, hint: String?): JsonObject = buildJsonObject {
        if (!model.isNullOrEmpty()) put("model", model)
        if (!effort.isNullOrEmpty()) put("effort", effort)
        if (!hint.isNullOrEmpty()) put("hint", hint)
    }

    fun localEnvParams(env: LocalEnvSpec): JsonObject = buildJsonObject {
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

    fun sharedFoldersParams(folders: List<SharedFolderSpec>): JsonObject = buildJsonObject {
        putJsonArray("folders") {
            folders.forEach { f ->
                addJsonObject {
                    put("name", f.name)
                    put("source", f.source)
                }
            }
        }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putUnattended(u: HubUnattendedSpec) {
        putJsonObject("unattended") {
            if (u.runId.isNotEmpty()) put("run_id", u.runId)
            if (u.name.isNotEmpty()) put("name", u.name)
            if (u.source.isNotEmpty()) put("source", u.source)
            if (u.onlyOnChange) put("only_on_change", true)
        }
    }
}
