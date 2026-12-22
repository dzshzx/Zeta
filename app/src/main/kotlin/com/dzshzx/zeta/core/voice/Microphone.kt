package com.dzshzx.zeta.core.voice

import android.annotation.SuppressLint
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder

/** 正在录音的麦克风，给云端识别用。在录音线程上用，[close] 后系统的录音提示随之消失。 */
interface Microphone : AutoCloseable {
    /** 读下一段 [FRAME_BYTES] 大小的声音（16 kHz 单声道 16 位小端），读不到时返回 null。 */
    fun read(): ByteArray?

    companion object {
        const val SAMPLE_RATE = 16_000

        /** 100 毫秒一段。 */
        const val FRAME_BYTES = SAMPLE_RATE / 10 * 2

        /** 打开麦克风并开始录，打不开（被别的应用占着、没有权限）时返回 null。 */
        fun open(): Microphone? = runCatching { PhoneMicrophone.start() }.getOrNull()
    }
}

internal class PhoneMicrophone(private val record: AudioRecord) : Microphone {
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
                if (releaseNow) runCatching { record.release() }
            }
        return if (n <= 0) null else if (n == frame.size) frame else frame.copyOf(n)
    }

    override fun close() {
        val releaseNow =
            synchronized(lock) {
                if (released) return
                stopped = true
                if (reading) {
                    false
                } else {
                    released = true
                    true
                }
            }
        // 在锁外调 stop() 立即唤醒阻塞中的 record.read()，待 read 返回或当前无读时安全 release()
        runCatching { record.stop() }
        if (releaseNow) runCatching { record.release() }
    }

    companion object {
        // 中枢一时忙不过来时声音在这里攒着，不丢
        private const val BUFFER_BYTES = Microphone.FRAME_BYTES * 20

        @SuppressLint("MissingPermission") // VoiceInput 开始之前查过
        fun start(): Microphone? {
            val format = AudioFormat.ENCODING_PCM_16BIT
            val channel = AudioFormat.CHANNEL_IN_MONO
            val least = AudioRecord.getMinBufferSize(Microphone.SAMPLE_RATE, channel, format)
            val record =
                AudioRecord(
                    MediaRecorder.AudioSource.VOICE_RECOGNITION,
                    Microphone.SAMPLE_RATE,
                    channel,
                    format,
                    maxOf(least, BUFFER_BYTES),
                )
            if (record.state == AudioRecord.STATE_INITIALIZED) {
                record.startRecording()
                if (record.recordingState == AudioRecord.RECORDSTATE_RECORDING)
                    return PhoneMicrophone(record)
            }
            record.release()
            return null
        }
    }
}
