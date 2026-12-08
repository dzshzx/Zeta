package com.dzshzx.zeta.core.voice

import android.Manifest
import android.app.Application
import android.content.ComponentName
import android.content.Intent
import android.os.Bundle
import android.os.Looper
import android.speech.SpeechRecognizer
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import java.time.Duration
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadow.api.Shadow
import org.robolectric.shadows.ShadowSpeechRecognizer

/**
 * 按住说话的一场（[SpeechInput]）：系统的识别服务说完一句、或没人说话超时就自己结束，用户还按着时要接着听； 松手后等服务交回最后一句再收尾，服务不回时到点用已有的文字收尾。
 * 识别服务用 Robolectric 的假识别器，由测试替它回调。真的收音和识别出字（小米的识别服务）由维护者在手机上试。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SpeechSessionTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val backend =
        SpeechBackend.Service(ComponentName("com.example.asr", "com.example.asr.AsrService"))
    private val delivered = mutableListOf<String>()
    private val errors = mutableListOf<SpeechInputError>()
    private lateinit var input: SpeechInput

    @Before
    fun start() {
        shadowOf(app).grantPermissions(Manifest.permission.RECORD_AUDIO)
        input = SpeechInput(app, backend)
        input.start(onResult = { delivered += it }, onError = { errors += it })
        idle()
    }

    private fun idle() = shadowOf(Looper.getMainLooper()).idle()

    private fun idleFor(ms: Long) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private val service: ShadowSpeechRecognizer
        get() = Shadow.extract(ShadowSpeechRecognizer.getLatestSpeechRecognizer())

    /** 识别器最近一次收到的开始收音请求：每次开始听都是新的一个。 */
    private val lastListen: Intent?
        get() = service.lastRecognizerIntent

    private fun words(text: String) =
        Bundle().apply {
            putStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION, arrayListOf(text))
        }

    private fun ready() {
        service.triggerOnReadyForSpeech(Bundle())
        idle()
        assertEquals(SpeechPhase.Listening, input.state.value.phase)
    }

    @Test
    fun keepsListeningAfterTheServiceEndsASentence() {
        val first = lastListen
        assertNotNull("开始后要叫识别服务收音", first)
        ready()
        service.triggerOnPartialResults(words("今天天气"))
        service.triggerOnResults(words("今天天气不错。"))
        idle()
        assertEquals("今天天气不错。", input.state.value.text)
        assertEquals("还按着：不收尾", SpeechPhase.Listening, input.state.value.phase)
        assertSame("隔一下再接着听，不在回调里马上开始", first, lastListen)
        idleFor(SpeechInput.RESTART_DELAY_MS)
        val second = lastListen
        assertNotSame("一句结束后接着听", first, second)

        // 没人说话，服务超时结束这一句：照样接着听，不算出错
        service.triggerOnError(SpeechRecognizer.ERROR_SPEECH_TIMEOUT)
        idleFor(SpeechInput.RESTART_DELAY_MS)
        assertNotSame("超时结束后接着听", second, lastListen)
        assertTrue(errors.isEmpty())
        assertTrue(delivered.isEmpty())

        // 松手：等服务交回最后一句，交出去的是各句连起来的
        service.triggerOnPartialResults(words("出去走走"))
        input.finish()
        assertEquals(SpeechPhase.Finishing, input.state.value.phase)
        service.triggerOnResults(words("出去走走。"))
        idle()
        assertEquals(listOf("今天天气不错。出去走走。"), delivered)
        assertEquals(SpeechPhase.Idle, input.state.value.phase)
        assertTrue(errors.isEmpty())
    }

    /** 没人说话就松手：服务回「客户端出错」（stopListening 和它自己结束撞上），按收尾交空串，不报错。 */
    @Test
    fun releaseWithNothingHeardEndsWithEmptyText() {
        ready()
        input.finish()
        service.triggerOnError(SpeechRecognizer.ERROR_CLIENT)
        idle()
        assertEquals(listOf(""), delivered)
        assertTrue(errors.isEmpty())
        assertEquals(SpeechPhase.Idle, input.state.value.phase)
    }

    /** 一句刚结束、还没接着听时松手：没有在录的，马上用已有的文字收尾，不再开始听。 */
    @Test
    fun releaseBetweenSentencesDeliversAtOnce() {
        ready()
        service.triggerOnResults(words("打开设置"))
        idle()
        val pending = lastListen
        input.finish()
        assertEquals(listOf("打开设置"), delivered)
        idleFor(SpeechInput.RESTART_DELAY_MS)
        assertSame("收尾后不再接着听", pending, lastListen)
    }

    /** 松手后服务一直不回：到点用已有的文字收尾。 */
    @Test
    fun silentServiceIsCutOffAfterRelease() {
        ready()
        service.triggerOnPartialResults(words("你好"))
        input.finish()
        idleFor(SpeechInput.FINISH_TIMEOUT_MS - 100)
        assertTrue(delivered.isEmpty())
        idleFor(200)
        assertEquals(listOf("你好"), delivered)
    }
}
