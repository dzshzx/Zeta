package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.PhoneCallKind
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.PhoneSession
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PhoneSetConfigParamsWire
import com.dzshzx.zeta.core.hub.wire.PhoneSyncNotificationsParamsWire
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneToolCatalog
import java.security.MessageDigest
import java.util.concurrent.ConcurrentHashMap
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
    private val mainOpenWaitMs: Long = MAIN_OPEN_WAIT_MS,
    private val deviceName: () -> String = { "" },
    private val deviceId: () -> String = { "" },
    private val instructions: () -> String = { PhoneToolCatalog.INSTRUCTIONS },
    private val onProviderReady: (String) -> Unit = {},
    private val phoneKeepAlive: () -> Boolean = { false },
    private val onPhoneCallReceived: () -> Unit = {},
) {
    private data class ResolvedPhoneCall(
        val phone: PhoneSession?,
        val harness: String,
        val bridged: Boolean,
    )

    /** 各外部客户端（[bridgedKey]）正在处理的调用数。最后一个结束就去掉，标识用过就不再来的客户端不留下条目。 */
    private val bridgedInFlight = ConcurrentHashMap<String, Int>()

    /** 构造传给 `zeta-hub` `init` 或 `phone.set_config` 的手机提供端快照。 */
    fun currentPhoneConfig(): PhoneConfigSpec =
        phoneConfigFor(
            enabled = phoneToolsEnabled(),
            device = deviceName(),
            deviceId = deviceId(),
            instructions = instructions(),
            keepAlive = phoneKeepAlive(),
        )

    companion object {
        private const val MAIN_OPEN_WAIT_MS = 5_000L
        private const val OPEN_PENDING = 0
        private const val OPEN_OWNED = 1
        private const val OPEN_ABANDONED = 2

        /** 计算稳定匿名设备标识：`sha256(ANDROID_ID + ":" + packageName)[:12]`。 */
        fun computeDeviceId(androidId: String, packageName: String): String =
            MessageDigest.getInstance("SHA-256")
                .digest("$androidId:$packageName".toByteArray(Charsets.UTF_8))
                .toHexString()
                .take(12)

        /** 构造 `phone.sync_notifications` RPC 参数（含持久化 [archiveId]）。 */
        fun buildSyncNotificationsParams(
            backend: String,
            deviceId: String,
            device: String,
            archiveId: String,
            items: List<JsonObject>,
        ): JsonObject =
            HubWireJson.encodeObject(
                PhoneSyncNotificationsParamsWire.serializer(),
                PhoneSyncNotificationsParamsWire(
                    backend = backend,
                    deviceId = deviceId,
                    device = device,
                    archiveId = archiveId,
                    items = items,
                ),
            )

        /** 按 [enabled] 构造手机工具提供端快照：关闭时清空工具清单以触发 `phone.unregister`，同时保留设备标识。 */
        fun phoneConfigFor(
            enabled: Boolean,
            device: String = "",
            deviceId: String = "",
            instructions: String = PhoneToolCatalog.INSTRUCTIONS,
            keepAlive: Boolean = false,
        ): PhoneConfigSpec =
            if (enabled) {
                PhoneConfigSpec(
                    phone = true,
                    tools = PhoneToolCatalog.definitions,
                    instructions = instructions,
                    device = device,
                    deviceId = deviceId,
                    keepAlive = keepAlive,
                )
            } else {
                PhoneConfigSpec(
                    phone = false,
                    device = device,
                    deviceId = deviceId,
                    keepAlive = false,
                )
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
                device = spec.device,
                deviceId = spec.deviceId,
                keepAlive = spec.phone && spec.keepAlive,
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
            "phone.provider_ready" -> {
                if (event.backend.isNotEmpty()) onProviderReady(event.backend)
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
        onPhoneCallReceived()
        val messageId = payload.str("message_id")?.takeIf { it.isNotEmpty() }
        val directConv = resolveConversation(event)
        val explicitHarness = payload.str("harness").orEmpty()
        val backend = bridgeBackendOf(event)
        val externalKey = externalKeyOf(event, payload)
        val callKind =
            if (message.str("method") == "tools/call") {
                PhoneCallKind.classify(message.obj("params")?.str("name"))
            } else {
                PhoneCallKind.NON_GUI
            }

        thread(name = "zeta-hub-phone", isDaemon = true) {
            val resolved =
                if (directConv != null) {
                    ResolvedPhoneCall(
                        phone = directConv.phoneSession,
                        harness = explicitHarness.ifEmpty { directConv.harness },
                        bridged = false,
                    )
                } else {
                    resolveOnMainOrOpenBridged(
                        event,
                        explicitHarness,
                        backend,
                        externalKey,
                        callKind,
                    )
                }
            val reply = executeCall(resolved, message, messageId, backend, externalKey, callKind)
            sendMcpReply(event, requestId, reply)
        }
    }

    private fun executeCall(
        resolved: ResolvedPhoneCall,
        message: JsonObject,
        messageId: String?,
        backend: String,
        externalKey: String,
        callKind: PhoneCallKind,
    ): JsonElement {
        val phone = resolved.phone ?: return mcpErrorReply(message, "Phone tools unavailable")
        return try {
            if (messageId != null) {
                phone.onReply(messageId)
            }
            runCatching { phone.handle(message, resolved.harness) }
                .getOrElse { err ->
                    DiagLog.warn(
                        DiagTopic.App,
                        "手机工具执行失败：${err.message ?: err.javaClass.simpleName}",
                    )
                    mcpErrorReply(message, "Phone tool execution failed")
                }
        } finally {
            if (resolved.bridged) {
                finishBridgedCall(backend, externalKey, callKind)
            }
        }
    }

    private class PendingMainOpen(
        val event: HubEvent,
        val explicitHarness: String,
        val backend: String,
        val externalKey: String,
        val callKind: PhoneCallKind,
    ) {
        val fallbackHarness: String = explicitHarness.ifEmpty { Harnesses.DEFAULT }
        val ref = AtomicReference<ResolvedPhoneCall?>()
        val state = AtomicInteger(OPEN_PENDING)
    }

    private fun resolveOnMainOrOpenBridged(
        event: HubEvent,
        explicitHarness: String,
        backend: String,
        externalKey: String,
        callKind: PhoneCallKind,
    ): ResolvedPhoneCall {
        bridgedInFlight.merge(bridgedKey(backend, externalKey), 1, Int::plus)
        val pending = PendingMainOpen(event, explicitHarness, backend, externalKey, callKind)
        val latch = CountDownLatch(1)
        main.post {
            try {
                resolveOnMainStep(pending)
            } finally {
                latch.countDown()
            }
        }
        latch.await(mainOpenWaitMs, TimeUnit.MILLISECONDS)
        if (pending.state.compareAndSet(OPEN_PENDING, OPEN_ABANDONED)) {
            bridgedCallDone(backend, externalKey)
            return ResolvedPhoneCall(null, pending.fallbackHarness, bridged = false)
        }
        return pending.ref.get()
            ?: ResolvedPhoneCall(null, pending.fallbackHarness, bridged = false)
    }

    private fun resolveOnMainStep(pending: PendingMainOpen) {
        if (pending.state.get() != OPEN_PENDING) return
        val mainConv =
            if (pending.event.convId.isNotEmpty()) resolveConversation(pending.event) else null
        if (mainConv != null) {
            pending.ref.set(
                ResolvedPhoneCall(
                    phone = mainConv.phoneSession,
                    harness = pending.explicitHarness.ifEmpty { mainConv.harness },
                    bridged = false,
                ),
            )
            if (pending.state.compareAndSet(OPEN_PENDING, OPEN_OWNED)) {
                bridgedCallDone(pending.backend, pending.externalKey)
            }
            return
        }
        val inFlightKey = bridgedKey(pending.backend, pending.externalKey)
        val session =
            phoneRegistry?.openBridged(pending.externalKey, pending.backend) {
                bridgedInFlight.containsKey(inFlightKey)
            } ?: return
        pending.ref.set(ResolvedPhoneCall(session, pending.fallbackHarness, bridged = true))
        if (pending.state.compareAndSet(OPEN_PENDING, OPEN_OWNED)) {
            phoneRegistry.onBridgeCall(
                pending.externalKey,
                started = true,
                backend = pending.backend,
                isReleaseGui = pending.callKind == PhoneCallKind.RELEASE_GUI,
                callKind = pending.callKind,
            )
        }
    }

    private fun finishBridgedCall(backend: String, externalKey: String, callKind: PhoneCallKind) {
        bridgedCallDone(backend, externalKey)
        main.post {
            phoneRegistry?.onBridgeCall(
                externalKey,
                started = false,
                backend = backend,
                isReleaseGui = callKind == PhoneCallKind.RELEASE_GUI,
                callKind = callKind,
            )
        }
    }

    private fun bridgedCallDone(backend: String, externalKey: String) {
        bridgedInFlight.computeIfPresent(bridgedKey(backend, externalKey)) { _, calls ->
            (calls - 1).takeIf { it > 0 }
        }
    }

    private fun bridgedKey(backend: String, externalKey: String) = "$backend/$externalKey"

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
        val backend = bridgeBackendOf(event)
        val externalKey = externalKeyOf(event, payload)
        main.post {
            val session =
                resolveConversation(event)?.phoneSession
                    ?: phoneRegistry?.bridgeSession(externalKey, backend)
            session?.onReply(messageId)
        }
    }

    private fun handleCancel(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event)
        val backend = bridgeBackendOf(event)
        val externalKey = externalKeyOf(event, payload)
        main.post {
            val session =
                resolveConversation(event)?.phoneSession
                    ?: phoneRegistry?.bridgeSession(externalKey, backend)
            session?.cancelWaiting()
        }
    }

    private fun handleClientClosed(event: HubEvent) {
        val payload = HubChatDecoder.decodeEventPayload(event)
        val backend = bridgeBackendOf(event)
        val externalKey = externalKeyOf(event, payload)
        main.post { phoneRegistry?.onBridgeClosed(externalKey, backend) }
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
            // 旧号下没有登记时不能新建一份：换到新号下会顶掉并销毁那里正用着的
            val phone = conv?.phoneSession ?: phoneRegistry?.registered(from)
            if (phone != null) {
                phoneRegistry?.rekey(phone, from, to)
            }
        }
    }

    private fun closeOnMain(event: HubEvent, prune: Boolean) {
        main.post {
            resolveConversation(event)?.applyHubClosed()
            if (event.convId.isNotEmpty()) onConvClosed(event.convId)
            if (prune) phoneRegistry?.prune()
        }
    }

    private fun bridgeBackendOf(event: HubEvent): String = event.backend.trim()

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
