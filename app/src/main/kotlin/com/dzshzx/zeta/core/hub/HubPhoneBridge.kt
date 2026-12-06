package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.PhoneSession
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PhoneSetConfigParamsWire
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneTools
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/**
 * 桥接 `zeta-hub` 推送的手机工具事件（`conv.mcp` / `conv.reply` / `conv.phone_cancel`）与生命周期清理 （`conv_rekey` /
 * `conv_closed` / `phone_cleanup`），并将 `phone.set_config` 配置同步给中枢。
 */
internal class HubPhoneBridge(
    private val phoneToolsEnabled: () -> Boolean,
    private val phoneRegistry: PhoneRegistry?,
    private val main: MainHandler,
    private val resolveConversation: (HubEvent) -> Conversation?,
    private val sendMcpReply: (event: HubEvent, requestId: String, response: JsonElement) -> Unit,
    private val onConvClosed: (String) -> Unit = {},
) {
    /** 构造传给 `zeta-hub` `init` 或 `phone.set_config` 的手机工具配置。 */
    fun currentPhoneConfig(): PhoneConfigSpec = phoneConfigFor(phoneToolsEnabled())

    companion object {
        /** 按 [enabled] 构造手机工具配置：关闭时同时置 `phone = false` 并清空 `mcpConfig`。 */
        fun phoneConfigFor(enabled: Boolean): PhoneConfigSpec {
            val mcpJson =
                if (enabled)
                    runCatching { ZetaHubProtocol.parseObject(PhoneTools.MCP_CONFIG) }.getOrNull()
                else null
            return PhoneConfigSpec(phone = enabled, mcpConfig = mcpJson)
        }
    }

    /** 构造 `phone.set_config` RPC 参数。 */
    fun buildSetConfigParams(): JsonObject {
        val spec = currentPhoneConfig()
        return HubWireJson.encodeObject(
            PhoneSetConfigParamsWire.serializer(),
            PhoneSetConfigParamsWire(phone = spec.phone, mcpConfig = spec.mcpConfig),
        )
    }

    /** 处理来自 `zeta-hub` 的手机工具相关事件；已处理返回 true。 */
    fun handleEvent(event: HubEvent): Boolean =
        when (event.type) {
            "conv.mcp" -> {
                handleMcpCall(event)
                true
            }
            "conv.reply" -> {
                handleReply(event)
                true
            }
            "conv.phone_cancel" -> {
                handleCancel(event)
                true
            }
            "conv_rekey" -> {
                handleRekey(event)
                true
            }
            "conv_closed" -> {
                closeOnMain(event, prune = false)
                true
            }
            "phone_cleanup" -> {
                closeOnMain(event, prune = true)
                true
            }
            else -> false
        }

    private fun handleMcpCall(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event) ?: return
        val requestId = payload.str("request_id")?.takeIf { it.isNotEmpty() } ?: return
        val message = payload["message"] as? JsonObject ?: return
        val conv = resolveConversation(event)
        val phone = conv?.phoneSession ?: resolvePhoneFallback(event)
        val harness = conv?.harness ?: Harnesses.DEFAULT
        thread(name = "zeta-hub-phone", isDaemon = true) {
            val reply: JsonElement =
                if (phone == null) {
                    mcpErrorReply(message, "Phone tools unavailable")
                } else {
                    runCatching { phone.handle(message, harness) }
                        .getOrElse { err ->
                            DiagLog.warn(
                                DiagTopic.App,
                                "手机工具执行失败：${err.message ?: err.javaClass.simpleName}",
                            )
                            mcpErrorReply(message, "Phone tool execution failed")
                        }
                }
            sendMcpReply(event, requestId, reply)
        }
    }

    private fun mcpErrorReply(message: JsonObject, reason: String): JsonObject {
        val id = message["id"]?.takeUnless { it is JsonNull } ?: return JsonObject(emptyMap())
        return buildJsonObject {
            put("jsonrpc", "2.0")
            put("id", id)
            putJsonObject("error") {
                put("code", -32000)
                put("message", reason)
            }
        }
    }

    private fun handleReply(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event) ?: return
        val messageId = payload.str("message_id")?.takeIf { it.isNotEmpty() } ?: return
        main.post { resolvePhoneOnMain(event)?.onReply(messageId) }
    }

    private fun handleCancel(event: HubEvent) {
        main.post { resolvePhoneOnMain(event)?.cancelWaiting() }
    }

    private fun handleRekey(event: HubEvent) {
        val from = event.fromKey
        val to = event.toKey
        if (from.isEmpty() || to.isEmpty() || from == to) return
        main.post {
            val conv = resolveConversation(event)
            if (conv != null) {
                conv.applyHubSession(event.sessionId.ifEmpty { to }, event.key, event.title)
            }
            val phone = conv?.phoneSession ?: phoneRegistry?.phoneFor(from, event.backend)
            if (phone != null) {
                phoneRegistry?.rekey(phone, from, to)
            }
        }
    }

    private fun closeOnMain(event: HubEvent, prune: Boolean) {
        main.post {
            val conv = resolveConversation(event)
            (conv?.phoneSession ?: resolvePhoneFallback(event))?.detach()
            conv?.applyHubClosed()
            if (event.convId.isNotEmpty()) onConvClosed(event.convId)
            if (prune) phoneRegistry?.prune()
        }
    }

    private fun resolvePhoneOnMain(event: HubEvent): PhoneSession? =
        resolveConversation(event)?.phoneSession ?: resolvePhoneFallback(event)

    private fun resolvePhoneFallback(event: HubEvent): PhoneSession? {
        val key =
            event.sessionId
                .ifEmpty { event.key }
                .ifEmpty { event.convId }
                .takeIf { it.isNotEmpty() } ?: return null
        return phoneRegistry?.phoneFor(key, event.backend)
    }
}
