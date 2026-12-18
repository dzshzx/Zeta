package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SpeechFinishWire
import com.dzshzx.zeta.core.hub.wire.SpeechOpenParamsWire
import com.dzshzx.zeta.core.hub.wire.SpeechOpenWire
import com.dzshzx.zeta.core.hub.wire.SpeechPushParamsWire
import com.dzshzx.zeta.core.hub.wire.SpeechPushWire
import com.dzshzx.zeta.core.hub.wire.SpeechRefWire
import com.dzshzx.zeta.core.voice.SpeechHub
import com.dzshzx.zeta.core.voice.SpeechProgress
import com.dzshzx.zeta.core.voice.SpeechRequest
import kotlinx.serialization.KSerializer
import kotlinx.serialization.json.JsonElement

/** 合并进统一 [HubBridge] 的云端语音识别子模块（中枢的 `speech.*`）。 */
class HubSpeechOps internal constructor(private val runtime: HubBridgeRuntime) : SpeechHub {
    override fun check(request: SpeechRequest) {
        call("speech.check", SpeechOpenParamsWire.serializer(), request.wire())
    }

    override fun open(request: SpeechRequest): Long =
        reply(
                SpeechOpenWire.serializer(),
                call("speech.open", SpeechOpenParamsWire.serializer(), request.wire()),
            )
            .id

    override fun push(id: Long, pcm: ByteArray): SpeechProgress {
        val params = SpeechPushParamsWire(id, HubWireJson.encodeBase64(pcm))
        val wire =
            reply(
                SpeechPushWire.serializer(),
                call("speech.push", SpeechPushParamsWire.serializer(), params, PUSH_TIMEOUT_MS),
            )
        return SpeechProgress(wire.text, wire.level, stop = wire.stop.isNotEmpty())
    }

    override fun finish(id: Long): String =
        reply(
                SpeechFinishWire.serializer(),
                call(
                    "speech.finish",
                    SpeechRefWire.serializer(),
                    SpeechRefWire(id),
                    FINISH_TIMEOUT_MS,
                ),
            )
            .text

    override fun cancel(id: Long) {
        call("speech.cancel", SpeechRefWire.serializer(), SpeechRefWire(id))
    }

    private fun SpeechRequest.wire() =
        SpeechOpenParamsWire(
            provider = provider.wire,
            url = service.url,
            key = service.key,
            model = service.model,
            vocabulary = service.vocabulary,
            prompt = prompt,
            allowPlain = service.allowPlain,
            maxSeconds = maxSeconds,
            endSilenceMs = endSilenceMs,
        )

    private fun <T> call(
        method: String,
        serializer: KSerializer<T>,
        params: T,
        timeoutMs: Long = ZetaHubClient.DEFAULT_CALL_TIMEOUT_MS,
    ): JsonElement =
        runtime
            .obtainClientOrThrow()
            .call(method, HubWireJson.encodeObject(serializer, params), timeoutMs)

    private fun <T> reply(serializer: KSerializer<T>, raw: JsonElement): T =
        HubWireJson.decode(serializer, raw, "speech")

    private companion object {
        // 中枢收下就答；它没反应时麦克风不能一直开着
        const val PUSH_TIMEOUT_MS = 3_000L

        // 中枢自己最多等 20 秒
        const val FINISH_TIMEOUT_MS = 25_000L
    }
}
