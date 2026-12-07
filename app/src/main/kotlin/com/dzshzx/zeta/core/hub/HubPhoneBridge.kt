package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Backends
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
import com.dzshzx.zeta.phone.PhoneToolCatalog
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/**
 * 桥接 `zeta-hub` 推送的主机级手机工具事件（`phone.call` / `phone.reply_started` / `phone.cancel` /
 * `phone.client_closed`）与对话生命周期清理（`conv_rekey` / `conv_closed` / `phone_cleanup`），并将
 * `phone.set_config` 提供端快照同步给中枢。
 */
internal class HubPhoneBridge(
    private val phoneToolsEnabled: () -> Boolean,
    private val phoneRegistry: PhoneRegistry?,
    private val main: MainHandler,
    private val resolveConversation: (HubEvent) -> Conversation?,
    private val sendMcpReply: (event: HubEvent, requestId: String, response: JsonElement) -> Unit,
    private val onConvClosed: (String) -> Unit = {},
) {
    /** 记录按 `(backend, externalKey)` 在途的外部调用次数，供 `PhoneHost.openBridged` 的 `busy` 回调判定。 */
    private val bridgedInFlight = HashMap<String, AtomicInteger>()

    /** 构造传给 `zeta-hub` `init` 或 `phone.set_config` 的手机提供端快照。 */
    fun currentPhoneConfig(): PhoneConfigSpec = phoneConfigFor(phoneToolsEnabled())

    companion object {
        private const val MAIN_OPEN_WAIT_SECONDS = 5L

        /** 按 [enabled] 构造手机工具提供端快照：关闭时清空工具清单以触发 `phone.unregister`。 */
        fun phoneConfigFor(enabled: Boolean): PhoneConfigSpec =
            if (enabled) {
                PhoneConfigSpec(
                    phone = true,
                    tools = PhoneToolCatalog.definitions,
                    instructions = PhoneToolCatalog.INSTRUCTIONS,
                )
            } else {
                PhoneConfigSpec(phone = false)
            }
    }

    /** 构造 `phone.set_config` RPC 参数。 */
    fun buildSetConfigParams(): JsonObject {
        val spec = currentPhoneConfig()
        return HubWireJson.encodeObject(
            PhoneSetConfigParamsWire.serializer(),
            PhoneSetConfigParamsWire(
                enabled = spec.phone,
                tools = spec.tools,
                instructions = spec.instructions,
            ),
        )
    }

    /** 处理来自 `zeta-hub` 的手机工具与生命周期事件；已处理返回 true。 */
    fun handleEvent(event: HubEvent): Boolean =
        when (event.type) {
            "phone.call" -> {
                handlePhoneCall(event)
                true
            }
            "phone.reply_started" -> {
                handleReplyStarted(event)
                true
            }
            "phone.cancel" -> {
                handleCancel(event)
                true
            }
            "phone.client_closed" -> {
                handleClientClosed(event)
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

    private fun handlePhoneCall(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event) ?: return
        val requestId = payload.str("request_id")?.takeIf { it.isNotEmpty() } ?: return
        val message = payload["message"] as? JsonObject ?: return
        val conv = resolveConversation(event)
        val harness =
            payload.str("harness").orEmpty().ifEmpty { conv?.harness ?: Harnesses.DEFAULT }
        val backend = event.backend.ifEmpty { Backends.LOCAL }
        val externalKey = externalKeyOf(event, payload)

        thread(name = "zeta-hub-phone", isDaemon = true) {
            val bridged = conv == null
            val phone: PhoneSession? =
                if (conv != null) conv.phoneSession else openBridgedSession(backend, externalKey)
            val reply = executeCall(phone, message, harness, bridged, backend, externalKey)
            sendMcpReply(event, requestId, reply)
        }
    }

    private fun executeCall(
        phone: PhoneSession?,
        message: JsonObject,
        harness: String,
        bridged: Boolean,
        backend: String,
        externalKey: String,
    ): JsonElement {
        if (phone == null) {
            return mcpErrorReply(message, "Phone tools unavailable")
        }
        return try {
            runCatching { phone.handle(message, harness) }
                .getOrElse { err ->
                    DiagLog.warn(
                        DiagTopic.App,
                        "手机工具执行失败：${err.message ?: err.javaClass.simpleName}",
                    )
                    mcpErrorReply(message, "Phone tool execution failed")
                }
        } finally {
            if (bridged) {
                finishBridgedCall(backend, externalKey)
            }
        }
    }

    private fun openBridgedSession(backend: String, externalKey: String): PhoneSession? {
        val registry = phoneRegistry ?: return null
        val counter = bridgedCounter(backend, externalKey)
        counter.incrementAndGet()
        val ref = AtomicReference<PhoneSession?>()
        val latch = CountDownLatch(1)
        main.post {
            try {
                val session = registry.openBridged(externalKey, backend) { counter.get() > 0 }
                if (session != null) {
                    registry.onBridgeCall(externalKey, started = true, backend = backend)
                }
                ref.set(session)
            } finally {
                latch.countDown()
            }
        }
        latch.await(MAIN_OPEN_WAIT_SECONDS, TimeUnit.SECONDS)
        val opened = ref.get()
        if (opened == null) {
            counter.decrementAndGet()
        }
        return opened
    }

    private fun finishBridgedCall(backend: String, externalKey: String) {
        bridgedCounter(backend, externalKey).decrementAndGet()
        main.post {
            phoneRegistry?.onBridgeCall(externalKey, started = false, backend = backend)
        }
    }

    private fun bridgedCounter(backend: String, externalKey: String): AtomicInteger =
        synchronized(bridgedInFlight) {
            bridgedInFlight.getOrPut("$backend/$externalKey") { AtomicInteger(0) }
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

    private fun handleReplyStarted(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event) ?: return
        val messageId = payload.str("message_id")?.takeIf { it.isNotEmpty() } ?: return
        val externalKey = externalKeyOf(event, payload)
        main.post {
            val session =
                resolveConversation(event)?.phoneSession
                    ?: phoneRegistry?.bridgeSession(externalKey, event.backend)
            session?.onReply(messageId)
        }
    }

    private fun handleCancel(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event)
        val externalKey = externalKeyOf(event, payload)
        main.post {
            val session =
                resolveConversation(event)?.phoneSession
                    ?: phoneRegistry?.bridgeSession(externalKey, event.backend)
            session?.cancelWaiting()
        }
    }

    private fun handleClientClosed(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event)
        val externalKey = externalKeyOf(event, payload)
        main.post { phoneRegistry?.onBridgeClosed(externalKey, event.backend) }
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
            conv?.phoneSession?.detach()
            conv?.applyHubClosed()
            if (event.convId.isNotEmpty()) onConvClosed(event.convId)
            if (prune) phoneRegistry?.prune()
        }
    }

    private fun externalKeyOf(event: HubEvent, payload: JsonObject?): String =
        payload
            ?.str("conv_key")
            .orEmpty()
            .ifEmpty { payload?.str("host_key").orEmpty() }
            .ifEmpty { payload?.str("client_key").orEmpty() }
            .ifEmpty { event.sessionId }
            .ifEmpty { event.key }
            .ifEmpty { "external" }
}
