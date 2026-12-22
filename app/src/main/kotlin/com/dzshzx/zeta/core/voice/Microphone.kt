package com.dzshzx.zeta.core.voice

import android.annotation.SuppressLint
import android.content.Context
import android.media.AudioDeviceInfo
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.MediaRecorder
import android.media.audiofx.AcousticEchoCanceler
import android.media.audiofx.NoiseSuppressor
import androidx.compose.runtime.Immutable
import java.util.concurrent.atomic.AtomicLong

/** 云端录音的硬件预处理与蓝牙通信麦路由选项。 */
@Immutable
data class MicrophoneOptions(
    val noiseSuppression: Boolean = true,
    val echoCancellation: Boolean = true,
    val preferBluetoothMic: Boolean = true,
) {
    companion object {
        fun from(config: SpeechConfig): MicrophoneOptions =
            MicrophoneOptions(
                noiseSuppression = config.noiseSuppression,
                echoCancellation = config.echoCancellation,
                preferBluetoothMic = config.preferBluetoothMic,
            )
    }
}

/** 蓝牙通信麦选择策略：严格优先 LE Audio BLE Headset，其次 Bluetooth SCO；无蓝牙麦时返回 null 保持系统默认。 */
internal object BluetoothMicPolicy {
    fun pickPreferredDeviceType(types: List<Int>): Int? =
        types.firstOrNull { it == AudioDeviceInfo.TYPE_BLE_HEADSET }
            ?: types.firstOrNull { it == AudioDeviceInfo.TYPE_BLUETOOTH_SCO }

    fun pickPreferredDevice(devices: List<AudioDeviceInfo>): AudioDeviceInfo? =
        devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_BLE_HEADSET }
            ?: devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_BLUETOOTH_SCO }
}

internal fun interface AudioEffectHandle : AutoCloseable {
    override fun close()
}

internal fun interface AudioEffectFactory {
    fun attach(audioSessionId: Int, options: MicrophoneOptions): List<AudioEffectHandle>
}

internal object SystemAudioEffectFactory : AudioEffectFactory {
    override fun attach(audioSessionId: Int, options: MicrophoneOptions): List<AudioEffectHandle> {
        val handles = mutableListOf<AudioEffectHandle>()
        if (options.noiseSuppression) {
            runCatching {
                if (NoiseSuppressor.isAvailable()) {
                    NoiseSuppressor.create(audioSessionId)?.let { ns ->
                        runCatching { ns.enabled = true }
                        handles += AudioEffectHandle { runCatching { ns.release() } }
                    }
                }
            }
        }
        if (options.echoCancellation) {
            runCatching {
                if (AcousticEchoCanceler.isAvailable()) {
                    AcousticEchoCanceler.create(audioSessionId)?.let { aec ->
                        runCatching { aec.enabled = true }
                        handles += AudioEffectHandle { runCatching { aec.release() } }
                    }
                }
            }
        }
        return handles
    }
}

internal fun interface CommDeviceRouter {
    /** 按 [options] 将通话/录音路由至蓝牙通信麦；返回退出录音时必须调用的清理句柄，未接管路由时返回 null。 */
    fun route(record: AudioRecord, options: MicrophoneOptions): AutoCloseable?
}

internal class SystemCommDeviceRouter(private val context: Context) : CommDeviceRouter {
    override fun route(record: AudioRecord, options: MicrophoneOptions): AutoCloseable? {
        if (!options.preferBluetoothMic) return null
        val audio = context.getSystemService(AudioManager::class.java) ?: return null
        val btDevice =
            runCatching {
                BluetoothMicPolicy.pickPreferredDevice(audio.availableCommunicationDevices)
            }
                .getOrNull() ?: return null
        val acquired = runCatching { audio.setCommunicationDevice(btDevice) }.getOrDefault(false)
        if (!acquired) return null
        val myToken = nextRouteToken.incrementAndGet()
        activeRouteToken.set(myToken)
        runCatching { record.setPreferredDevice(btDevice) }
        return AutoCloseable {
            if (activeRouteToken.compareAndSet(myToken, 0L)) {
                runCatching { audio.clearCommunicationDevice() }
            }
        }
    }

    companion object {
        private val nextRouteToken = AtomicLong(0L)
        private val activeRouteToken = AtomicLong(0L)
    }
}

/** 正在录音的麦克风，给云端识别用。在录音线程上用，[close] 后系统的录音提示、音效与蓝牙通信路由随之释放。 */
interface Microphone : AutoCloseable {
    /** 读下一段 [FRAME_BYTES] 大小的声音（16 kHz 单声道 16 位小端），读不到时返回 null。 */
    fun read(): ByteArray?

    companion object {
        const val SAMPLE_RATE = 16_000

        /** 100 毫秒一段。 */
        const val FRAME_BYTES = SAMPLE_RATE / 10 * 2

        /** 打开麦克风并开始录，打不开（被别的应用占着、没有权限）时返回 null。 */
        fun open(): Microphone? = runCatching { PhoneMicrophone.start() }.getOrNull()

        /** 打开麦克风并按 [options] 挂载硬件降噪/回声消除与蓝牙通信麦（BLE > SCO）。 */
        fun open(
            context: Context,
            options: MicrophoneOptions = MicrophoneOptions(),
        ): Microphone? = runCatching {
            PhoneMicrophone.start(
                options = options,
                effectFactory = SystemAudioEffectFactory,
                commRouter = SystemCommDeviceRouter(context.applicationContext),
            )
        }
            .getOrNull()
    }
}

internal class PhoneMicrophone(
    private val record: AudioRecord,
    private val effects: List<AudioEffectHandle> = emptyList(),
    private val commRoute: AutoCloseable? = null,
) : Microphone {
    private val lock = Any()
    @Volatile private var stopped = false
    private var reading = false
    private var released = false

    override fun read(): ByteArray? {
        synchronized(lock) {
            if (stopped || released) return null
            reading = true
        }
        val frame = ByteArray(Microphone.FRAME_BYTES)
        val n =
            try {
                runCatching { record.read(frame, 0, frame.size) }.getOrDefault(-1)
            } finally {
                val releaseNow =
                    synchronized(lock) {
                        reading = false
                        val shouldRelease = stopped && !released
                        if (shouldRelease) released = true
                        shouldRelease
                    }
                if (releaseNow) releaseResources()
            }
        return if (n <= 0) null else if (n == frame.size) frame else frame.copyOf(n)
    }

    override fun close() {
        val releaseNow =
            synchronized(lock) {
                if (stopped || released) return
                stopped = true
                // 持锁调用 stop()：read() 仅在 lock 外阻塞于 record.read()，不会死锁；
                // 互斥确保 read() 的 finally 绝不会在 stop() 尚未返回前抢先 release()
                runCatching { record.stop() }
                if (reading) {
                    false
                } else {
                    released = true
                    true
                }
            }
        if (releaseNow) releaseResources()
    }

    private fun releaseResources() {
        effects.forEach { runCatching { it.close() } }
        runCatching { commRoute?.close() }
        runCatching { record.release() }
    }

    companion object {
        // 中枢一时忙不过来时声音在这里攒着，不丢
        private const val BUFFER_BYTES = Microphone.FRAME_BYTES * 20

        @SuppressLint("MissingPermission") // VoiceInput 开始之前查过
        fun start(
            options: MicrophoneOptions = MicrophoneOptions(),
            effectFactory: AudioEffectFactory = SystemAudioEffectFactory,
            commRouter: CommDeviceRouter? = null,
            recordFactory: (bufferBytes: Int) -> AudioRecord = { bufferBytes ->
                AudioRecord(
                    MediaRecorder.AudioSource.VOICE_RECOGNITION,
                    Microphone.SAMPLE_RATE,
                    AudioFormat.CHANNEL_IN_MONO,
                    AudioFormat.ENCODING_PCM_16BIT,
                    bufferBytes,
                )
            },
        ): Microphone? {
            val format = AudioFormat.ENCODING_PCM_16BIT
            val channel = AudioFormat.CHANNEL_IN_MONO
            val least = AudioRecord.getMinBufferSize(Microphone.SAMPLE_RATE, channel, format)
            val record = recordFactory(maxOf(least, BUFFER_BYTES))
            if (record.state != AudioRecord.STATE_INITIALIZED) {
                runCatching { record.release() }
                return null
            }
            var effects: List<AudioEffectHandle> = emptyList()
            var commRoute: AutoCloseable? = null
            try {
                effects = effectFactory.attach(record.audioSessionId, options)
                commRoute = commRouter?.route(record, options)
                record.startRecording()
                if (record.recordingState == AudioRecord.RECORDSTATE_RECORDING) {
                    return PhoneMicrophone(record, effects, commRoute)
                }
            } catch (_: Throwable) {
                // 任何启动期异常均走下方统一清理，防止音效句柄或蓝牙通信路由泄漏
            }
            effects.forEach { runCatching { it.close() } }
            runCatching { commRoute?.close() }
            runCatching { record.release() }
            return null
        }
    }
}
