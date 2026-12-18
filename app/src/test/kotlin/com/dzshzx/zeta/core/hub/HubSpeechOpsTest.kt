package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.voice.CloudSpeechService
import com.dzshzx.zeta.core.voice.SpeechProgress
import com.dzshzx.zeta.core.voice.SpeechProvider
import com.dzshzx.zeta.core.voice.SpeechRequest
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

/** `speech.*` 的参数名和应答，应答用中枢那边生成的样本（`hub/mobile/testdata`）。 */
class HubSpeechOpsTest {
    private fun sample(name: String) =
        Json.parseToJsonElement(File("../hub/mobile/testdata/$name").readText())

    @Test
    fun speaksTheHubsProtocol() {
        val transport =
            InMemoryHubTransport()
                .onCall("speech.open") { buildJsonObject { put("id", 5) } }
                .onCall("speech.push") { sample("speech_push.json") }
                .onCall("speech.finish") { sample("speech_finish.json") }
        val bridge = HubBridge { transport }
        try {
            val service = CloudSpeechService(key = "k", vocabulary = "v", allowPlain = true)
            val request = SpeechRequest(SpeechProvider.DashScope, service, "Zeta", 60, 1500)
            val id = bridge.speech.open(request)
            assertEquals(5, id)
            assertEquals(
                Json.parseToJsonElement(
                    """{"provider":"dashscope","key":"k","vocabulary":"v","prompt":"Zeta",
                    "allow_plain":true,"max_seconds":60,"end_silence_ms":1500}""",
                ),
                transport.lastCall("speech.open")!!.params,
            )
            assertEquals(
                SpeechProgress("打开 Zeta 的设置", 0.5f, stop = true),
                bridge.speech.push(id, byteArrayOf(1, 2, 3)),
            )
            assertEquals(
                "AQID",
                transport.lastCall("speech.push")!!.params["pcm"]!!.jsonPrimitive.content,
            )
            assertEquals("打开 Zeta 的设置。", bridge.speech.finish(id))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }
}
