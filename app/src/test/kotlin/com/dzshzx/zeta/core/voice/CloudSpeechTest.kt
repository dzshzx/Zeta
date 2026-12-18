package com.dzshzx.zeta.core.voice

import android.Manifest
import android.app.Application
import android.content.Intent
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowSpeechRecognizer

/** 云端识别的一场（[CloudSpeech]）和用量、熔断（[SpeechUsage]）、挑哪种识别（[VoiceInput]）。中枢和麦克风用假的。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class CloudSpeechTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hub = FakeHub()
    private val mic = FakeMic()
    private var now = 1_700_000_000_000L
    private val usage = SpeechUsage(app.getSharedPreferences("voice_usage", 0)) { now }
    private val results = mutableListOf<String>()
    private val errors = mutableListOf<SpeechInputError>()

    private class FakeHub : SpeechHub {
        val calls = LinkedBlockingQueue<String>()
        var opened: SpeechRequest? = null
        @Volatile var answer: (Int) -> SpeechProgress = { SpeechProgress("第$it 段", 0.5f, false) }
        @Volatile var failure: String? = null
        @Volatile var pushes = 0

        override fun check(request: SpeechRequest) = Unit

        override fun open(request: SpeechRequest): Long {
            opened = request
            failure?.let { error(it) }
            return 7
        }

        override fun push(id: Long, pcm: ByteArray): SpeechProgress = answer(++pushes)

        override fun finish(id: Long): String {
            calls += "finish"
            return "用配森写"
        }

        override fun cancel(id: Long) {
            calls += "cancel"
        }
    }

    private class FakeMic : Microphone {
        @Volatile var closed = false

        override fun read(): ByteArray {
            Thread.sleep(2)
            return ByteArray(Microphone.FRAME_BYTES)
        }

        override fun close() {
            closed = true
        }
    }

    @Before fun grant() = shadowOf(app).grantPermissions(Manifest.permission.RECORD_AUDIO)

    private fun until(what: String, done: () -> Boolean) {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5)
        while (!done()) {
            check(System.nanoTime() < deadline) { "等不到：$what" }
            shadowOf(Looper.getMainLooper()).idle()
            Thread.sleep(2)
        }
    }

    private fun cloud(microphone: () -> Microphone? = { mic }) =
        CloudSpeech(
            hub,
            SpeechRequest(SpeechProvider.DashScope, CloudSpeechService(key = "k")),
            usage,
            microphone = microphone,
        )

    private fun SpeechEngine.begin(autoEnd: Boolean = false) =
        start(autoEnd, { results += it }, { errors += it })

    @Test
    fun recordsUntilFinishedAndDelivers() {
        val speech = cloud()
        speech.begin()
        until("识别出字") { speech.state.value.text.isNotEmpty() }
        assertEquals(SpeechPhase.Listening, speech.state.value.phase)
        assertEquals("按住说话、听写不自动收尾", 0, hub.opened!!.endSilenceMs)
        speech.finish()
        until("结果") { results.isNotEmpty() }
        assertEquals(listOf("用配森写"), results)
        assertTrue("麦克风要关", mic.closed)
        assertEquals(SpeechPhase.Idle, speech.state.value.phase)
        assertTrue(errors.isEmpty())
    }

    @Test
    fun stopsByItselfWhenTheHubSaysSo() {
        hub.answer = { SpeechProgress("说完了", 0f, stop = it >= 3) }
        cloud().begin(autoEnd = true)
        until("结果") { results.isNotEmpty() }
        assertEquals(3, hub.pushes)
        assertEquals(CloudSpeech.END_SILENCE_MS, hub.opened!!.endSilenceMs)
    }

    @Test
    fun cancelClosesTheMicrophoneAndTheSession() {
        val speech = cloud()
        speech.begin()
        until("开始录") { hub.pushes > 0 }
        speech.cancel()
        assertEquals(SpeechPhase.Idle, speech.state.value.phase)
        assertEquals("cancel", hub.calls.poll(5, TimeUnit.SECONDS))
        assertTrue(mic.closed)
        shadowOf(Looper.getMainLooper()).idle()
        assertTrue(results.isEmpty() && errors.isEmpty())
    }

    @Test
    fun failuresAreToldAndThenRest() {
        hub.failure = "语音识别服务不接受这个 API Key"
        repeat(SpeechUsage.MAX_FAILURES) { n ->
            assertFalse(usage.resting)
            cloud().begin()
            until("报错") { errors.size == n + 1 }
        }
        assertEquals("语音识别服务不接受这个 API Key", errors.last().message)
        assertTrue(usage.resting)
        now += SpeechUsage.REST_MS
        assertFalse("歇够了再试", usage.resting)
        errors.clear()
        cloud(microphone = { null }).begin()
        until("报错") { errors.isNotEmpty() }
        assertEquals(Strings.voiceErrorAudio(), errors.single().message)
    }

    @Test
    fun usageCountsByDay() {
        assertEquals(600, usage.secondsLeft(10))
        usage.used(590)
        assertEquals(10, usage.secondsLeft(10))
        usage.used(30)
        assertEquals(0, usage.secondsLeft(10))
        now += 86_400_000L
        assertEquals("第二天重新算", 600, usage.secondsLeft(10))
        repeat(SpeechUsage.MAX_SESSIONS) { usage.started() }
        assertEquals("场数也有上限", 0, usage.secondsLeft(10))
    }

    @Test
    fun voiceInputRefusesWhenUsedUpAndThePhoneHasNone() {
        ShadowSpeechRecognizer.setIsOnDeviceRecognitionAvailable(false)
        usage.used(10 * 60)
        val config = SpeechConfig(SpeechProvider.DashScope, dailyMinutes = 10)
        val input = VoiceInput(app, { config }, { hub }, usage)
        input.begin()
        assertEquals(Strings.voiceCloudUsedUp(), errors.single().message)
        assertFalse(VoiceInput.active)
    }

    @Test
    fun screenOffStopsRecording() {
        val input =
            VoiceInput(
                app,
                { SpeechConfig(SpeechProvider.DashScope) },
                { hub },
                usage,
                microphone = { mic },
            )
        input.begin()
        until("开始录") { hub.pushes > 0 }
        assertTrue(VoiceInput.active)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        until("停下") { errors.isNotEmpty() }
        assertEquals(SpeechInputError.INTERRUPTED, errors.single().code)
        assertFalse(VoiceInput.active)
        until("麦克风关上") { mic.closed }
    }

    @Test
    fun termsApplyToTheResult() {
        val config = SpeechConfig(SpeechProvider.DashScope, terms = "配森=Python")
        val input = VoiceInput(app, { config }, { hub }, usage, microphone = { mic })
        input.begin()
        until("开始录") { hub.pushes > 0 }
        input.finish()
        until("结果") { results.isNotEmpty() }
        assertEquals(listOf("用Python写"), results)
        assertEquals("Python", hub.opened!!.prompt)
        assertEquals("今天剩多少录多少", SpeechConfig.DEFAULT_DAILY_MINUTES * 60, hub.opened!!.maxSeconds)
    }
}
