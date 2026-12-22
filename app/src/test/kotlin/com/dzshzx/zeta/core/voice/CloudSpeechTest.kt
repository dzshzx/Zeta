package com.dzshzx.zeta.core.voice

import android.Manifest
import android.app.Application
import android.content.ComponentName
import android.content.Intent
import android.media.AudioDeviceInfo
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.MediaRecorder
import android.os.Bundle
import android.os.Looper
import android.speech.SpeechRecognizer
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.AudioDeviceInfoBuilder
import org.robolectric.shadows.ShadowAudioManager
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

    @Test
    fun dualVoiceInputsArbitrateSingleActiveAndPreemptPrevious() {
        val chatMic = FakeMic()
        val assistantMic = FakeMic()
        val chatInput =
            VoiceInput(
                app,
                { SpeechConfig(SpeechProvider.DashScope) },
                { hub },
                usage,
                microphone = { chatMic },
            )
        val assistantInput =
            VoiceInput(
                app,
                { SpeechConfig(SpeechProvider.DashScope) },
                { hub },
                usage,
                microphone = { assistantMic },
            )
        chatInput.begin()
        until("主界面开始录") { hub.pushes > 0 }
        assertTrue(VoiceInput.active)
        assertTrue(chatInput.state.value.active)

        assistantInput.begin()
        assertTrue("新会话必须立刻抢占并关闭旧麦克风", chatMic.closed)
        assertEquals("旧会话状态立刻回到 Idle", SpeechPhase.Idle, chatInput.state.value.phase)
        assertTrue("全局仍保持单活", VoiceInput.active)
        assertTrue(assistantInput.state.value.active)

        assistantInput.cancel()
        assertTrue(assistantMic.closed)
        assertFalse("取消当前会话后全局单活归零", VoiceInput.active)
        chatInput.cancel()
        assertFalse("旧会话重复 cancel 不影响全局状态", VoiceInput.active)
    }

    @Test
    fun allSpeechEnginesRequestExclusiveFocusAndTolerateCanDuck() {
        val audio = app.getSystemService(AudioManager::class.java)
        val shadowAudio: ShadowAudioManager = shadowOf(audio)

        // 1. 系统识别引擎（默认 SpeechInput）同样必须申请 AUDIOFOCUS_GAIN_TRANSIENT_EXCLUSIVE 并放行 CAN_DUCK(-3)
        val systemBackend =
            SpeechBackend.Service(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        val systemInput =
            VoiceInput(
                app,
                { SpeechConfig(SpeechProvider.System) },
                { null },
                usage,
                systemBackend = systemBackend,
            )
        systemInput.begin()
        shadowOf(Looper.getMainLooper()).idle()
        val systemReq = shadowAudio.lastAudioFocusRequest
        assertNotNull("系统语音识别必须申请音频焦点", systemReq)
        assertEquals(
            AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_EXCLUSIVE,
            systemReq.audioFocusRequest.focusGain,
        )
        assertTrue(VoiceInput.active)

        systemReq.listener.onAudioFocusChange(AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK)
        shadowOf(Looper.getMainLooper()).idle()
        assertTrue("CAN_DUCK(-3) 不得中断系统语音输入", VoiceInput.active)
        assertTrue(errors.isEmpty())

        systemReq.listener.onAudioFocusChange(AudioManager.AUDIOFOCUS_LOSS_TRANSIENT)
        shadowOf(Looper.getMainLooper()).idle()
        assertFalse("AUDIOFOCUS_LOSS_TRANSIENT 必须中止录音", VoiceInput.active)
        assertEquals(SpeechInputError.INTERRUPTED, errors.single().code)
        errors.clear()

        // 2. 云端识别引擎（CloudSpeech）同样申请 EXCLUSIVE、放行 CAN_DUCK(-3)、焦点丢失中止
        val cloudMic = FakeMic()
        val cloudInput =
            VoiceInput(
                app,
                { SpeechConfig(SpeechProvider.DashScope) },
                { hub },
                usage,
                microphone = { cloudMic },
            )
        cloudInput.begin()
        until("云端开始录") { hub.pushes > 0 }
        val cloudReq = shadowAudio.lastAudioFocusRequest
        assertEquals(
            AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_EXCLUSIVE,
            cloudReq.audioFocusRequest.focusGain,
        )
        cloudReq.listener.onAudioFocusChange(AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK)
        shadowOf(Looper.getMainLooper()).idle()
        assertTrue("CAN_DUCK(-3) 不得中断云端录音", VoiceInput.active)
        assertFalse(cloudMic.closed)

        cloudReq.listener.onAudioFocusChange(AudioManager.AUDIOFOCUS_LOSS)
        shadowOf(Looper.getMainLooper()).idle()
        assertFalse(VoiceInput.active)
        assertTrue("AUDIOFOCUS_LOSS 必须立刻关闭云端麦克风", cloudMic.closed)
        assertEquals(SpeechInputError.INTERRUPTED, errors.single().code)
        errors.clear()

        // 3. 音频焦点被拒时不得残留 active 态
        shadowAudio.setNextFocusRequestResponse(AudioManager.AUDIOFOCUS_REQUEST_FAILED)
        try {
            systemInput.begin()
            assertFalse(VoiceInput.active)
            assertEquals(SpeechInputError.INTERRUPTED, errors.single().code)
        } finally {
            shadowAudio.setNextFocusRequestResponse(AudioManager.AUDIOFOCUS_REQUEST_GRANTED)
        }
    }

    @Test
    fun readAloudSkipsPlaybackWhileVoiceInputIsActive() {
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

        ReadAloud.speak(app, "msg-1", "这是一段不应该灌进麦克风的朗读内容")
        shadowOf(Looper.getMainLooper()).idle()
        assertNull("语音输入活跃时 ReadAloud 不得启动朗读", ReadAloud.state.value.id)
        assertTrue("拒绝朗读后语音输入保持活跃", VoiceInput.active)

        ReadAloud.toggle(app, "msg-1", "这是一段不应该灌进麦克风的朗读内容")
        shadowOf(Looper.getMainLooper()).idle()
        assertNull(ReadAloud.state.value.id)

        input.cancel()
        assertFalse(VoiceInput.active)
    }

    @Test
    fun cancelImmediatelyReleasesBlockingMicrophoneAndSkipsHubFinish() {
        val enteredRead = CountDownLatch(1)
        val released = CountDownLatch(1)
        val blockingMic =
            object : Microphone {
                @Volatile var closeCount = 0

                override fun read(): ByteArray? {
                    enteredRead.countDown()
                    released.await(5, TimeUnit.SECONDS)
                    return null
                }

                override fun close() {
                    closeCount++
                    released.countDown()
                }
            }
        val speech = cloud(microphone = { blockingMic })
        speech.begin()
        assertTrue("录音线程应进入阻塞 read()", enteredRead.await(5, TimeUnit.SECONDS))

        speech.cancel()
        assertEquals("cancel() 返回前即须同步关闭麦克风句柄", 1, blockingMic.closeCount)
        assertEquals(SpeechPhase.Idle, speech.state.value.phase)
        assertEquals(
            "取消后只调 hub.cancel，不调 hub.finish",
            "cancel",
            hub.calls.poll(5, TimeUnit.SECONDS),
        )
        assertTrue("不得误调 hub.finish", hub.calls.isEmpty())
        assertEquals("不重复关闭麦克风", 1, blockingMic.closeCount)
    }

    @Test
    fun phoneMicrophoneCloseStopsAndReleasesAudioRecordIdempotently() {
        val record =
            AudioRecord(
                MediaRecorder.AudioSource.VOICE_RECOGNITION,
                Microphone.SAMPLE_RATE,
                AudioFormat.CHANNEL_IN_MONO,
                AudioFormat.ENCODING_PCM_16BIT,
                Microphone.FRAME_BYTES * 4,
            )
        record.startRecording()
        assertEquals(AudioRecord.RECORDSTATE_RECORDING, record.recordingState)
        val phoneMic = PhoneMicrophone(record)
        phoneMic.close()
        assertEquals(AudioRecord.RECORDSTATE_STOPPED, record.recordingState)
        assertEquals(AudioRecord.STATE_UNINITIALIZED, record.state)
        phoneMic.close()
    }

    @Test
    fun cloudSpeechSetAutoEndMidSessionStopsAfterSilenceWindow() {
        hub.answer = { push ->
            if (push <= 2) SpeechProgress("你好世界", 0.6f, stop = false)
            else SpeechProgress("你好世界", 0.05f, stop = false)
        }
        val speech = cloud()
        speech.begin(autoEnd = false)
        until("收到前两帧语音") { hub.pushes >= 2 }
        assertEquals("启动时未开自动收尾", 0, hub.opened!!.endSilenceMs)

        // 中途切换开启 autoEnd（模拟 150-350ms settle()）
        speech.setAutoEnd(true)
        until("静音满 1500ms 后自动收尾并交付结果") { results.isNotEmpty() }
        assertEquals(listOf("用配森写"), results)
        assertTrue("应在静音 15 帧（1500ms）后停止，收到 ${hub.pushes} 帧", hub.pushes in 17..22)
        assertTrue(mic.closed)
    }

    @Test
    fun speechInputSetAutoEndMidSessionDeliversOnNextResult() {
        val backend =
            SpeechBackend.Service(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        val input = SpeechInput(app, backend = backend)
        input.start(autoEnd = false, onResult = { results += it }, onError = { errors += it })
        shadowOf(Looper.getMainLooper()).idle()

        val recognizer = ShadowSpeechRecognizer.getLatestSpeechRecognizer()
        val shadowRec = shadowOf(recognizer)
        shadowRec.triggerOnReadyForSpeech(Bundle())
        input.setAutoEnd(true)
        val bundle =
            Bundle().apply {
                putStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION, arrayListOf("中途开启自动收尾"))
            }
        shadowRec.triggerOnResults(bundle)
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(listOf("中途开启自动收尾"), results)
        assertEquals(SpeechPhase.Idle, input.state.value.phase)
    }

    @Test
    fun phoneMicrophoneAttachesAndReleasesEffectsAndBluetoothCommRoute() {
        val effectReleases = AtomicInteger(0)
        val routeReleases = AtomicInteger(0)
        var capturedOptions: MicrophoneOptions? = null

        val mic =
            PhoneMicrophone.start(
                options =
                    MicrophoneOptions(
                        noiseSuppression = true,
                        echoCancellation = true,
                        preferBluetoothMic = true,
                    ),
                effectFactory = { _, opts ->
                    capturedOptions = opts
                    listOf(
                        AudioEffectHandle { effectReleases.incrementAndGet() },
                        AudioEffectHandle { effectReleases.incrementAndGet() },
                    )
                },
                commRouter = { _, _ -> AutoCloseable { routeReleases.incrementAndGet() } },
            )
        assertNotNull(mic)
        assertEquals(MicrophoneOptions(true, true, true), capturedOptions)
        assertEquals(0, effectReleases.get())
        assertEquals(0, routeReleases.get())

        mic!!.close()
        assertEquals("close() 必须释放全部音效句柄", 2, effectReleases.get())
        assertEquals("close() 必须释放蓝牙通信路由", 1, routeReleases.get())

        // 幂等重复关闭不得重复释放
        mic.close()
        assertEquals(2, effectReleases.get())
        assertEquals(1, routeReleases.get())
    }

    @Test
    fun phoneMicrophoneStartupFailureStillReleasesEffectsAndCommRoute() {
        val effectReleases = AtomicInteger(0)
        val routeReleases = AtomicInteger(0)
        val started =
            PhoneMicrophone.start(
                options = MicrophoneOptions(),
                effectFactory = { _, _ ->
                    listOf(AudioEffectHandle { effectReleases.incrementAndGet() })
                },
                commRouter = { _, _ ->
                    routeReleases.incrementAndGet()
                    throw IllegalStateException("simulated routing error")
                },
            )
        assertNull("启动期异常应返回 null", started)
        assertEquals("启动失败时已挂音效也必须立即释放", 1, effectReleases.get())
        assertEquals(1, routeReleases.get())
    }

    @Test
    fun systemCommDeviceRouterPrefersBleOverScoAndClearsOnClose() {
        val audio = app.getSystemService(AudioManager::class.java)
        val shadowAudio: ShadowAudioManager = shadowOf(audio)
        val sco =
            AudioDeviceInfoBuilder.newBuilder().setType(AudioDeviceInfo.TYPE_BLUETOOTH_SCO).build()
        val ble =
            AudioDeviceInfoBuilder.newBuilder().setType(AudioDeviceInfo.TYPE_BLE_HEADSET).build()
        shadowAudio.setAvailableCommunicationDevices(listOf(sco, ble))

        val router = SystemCommDeviceRouter(app)
        val record =
            AudioRecord(
                MediaRecorder.AudioSource.VOICE_RECOGNITION,
                Microphone.SAMPLE_RATE,
                AudioFormat.CHANNEL_IN_MONO,
                AudioFormat.ENCODING_PCM_16BIT,
                Microphone.FRAME_BYTES * 4,
            )
        try {
            // 关闭开关时不接管蓝牙通信路由
            assertNull(router.route(record, MicrophoneOptions(preferBluetoothMic = false)))
            assertNull(audio.communicationDevice)

            // 开启开关时严格优先 BLE Headset > SCO
            val handle = router.route(record, MicrophoneOptions(preferBluetoothMic = true))
            assertNotNull(handle)
            assertEquals(AudioDeviceInfo.TYPE_BLE_HEADSET, audio.communicationDevice?.type)

            // 关闭时无条件清理通信设备，不残留路由泄漏
            handle!!.close()
            assertNull("退出录音后必须调用 clearCommunicationDevice()", audio.communicationDevice)
        } finally {
            record.release()
        }
    }
}
