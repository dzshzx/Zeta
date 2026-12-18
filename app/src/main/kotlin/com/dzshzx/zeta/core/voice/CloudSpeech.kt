package com.dzshzx.zeta.core.voice

import android.os.Handler
import android.os.Looper
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.i18n.Strings
import kotlin.concurrent.thread
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** 中枢里的云端识别（`hub/speech`）。都会等应答，不在主线程上调；出错时抛异常，信息是给人看的一句。 */
interface SpeechHub {
    /** 只核对配置，不连网。 */
    fun check(request: SpeechRequest)

    fun open(request: SpeechRequest): Long

    fun push(id: Long, pcm: ByteArray): SpeechProgress

    fun finish(id: Long): String

    fun cancel(id: Long)
}

/** 开一场要交给中枢的东西。 */
data class SpeechRequest(
    val provider: SpeechProvider,
    val service: CloudSpeechService,
    val prompt: String = "",
    /** 这一场最多录多少秒，0 表示用中枢的上限。 */
    val maxSeconds: Int = 0,
    /** 说完后静音多久算结束，0 表示等用户结束。 */
    val endSilenceMs: Int = 0,
)

/** 到现在为止识别出的文字和刚录这段的音量；[stop] 时别再录了。 */
data class SpeechProgress(val text: String, val level: Float, val stop: Boolean)

/** 云端识别：自己录音，经中枢边录边送。录音和应答都在这一场自己的线程上，按先后一段一段来；结果回到主线程。 */
class CloudSpeech(
    private val hub: SpeechHub,
    private val request: SpeechRequest,
    private val usage: SpeechUsage,
    private val mutableState: MutableStateFlow<SpeechState> = MutableStateFlow(SpeechState()),
    private val microphone: () -> Microphone? = { Microphone.open() },
) : SpeechEngine {
    override val state: StateFlow<SpeechState> = mutableState.asStateFlow()
    private val main = Handler(Looper.getMainLooper())
    private var run: Run? = null

    override fun start(
        autoEnd: Boolean,
        onResult: (String) -> Unit,
        onError: (SpeechInputError) -> Unit,
    ) {
        cancel()
        usage.started()
        mutableState.value = SpeechState(SpeechPhase.Starting)
        val next =
            Run(
                request.copy(endSilenceMs = if (autoEnd) END_SILENCE_MS else 0),
                onResult,
                onError,
            )
        run = next
        next.begin()
        DiagLog.info(DiagTopic.App, "语音识别：开始（云端 ${request.provider.wire}）")
    }

    override fun finish() {
        val current = mutableState.value
        if (!current.active || current.phase == SpeechPhase.Finishing) return
        mutableState.value = current.copy(phase = SpeechPhase.Finishing, level = 0f)
        run?.stopping = true
    }

    override fun cancel() {
        run?.cancelled = true
        run = null
        mutableState.value = SpeechState()
    }

    private inner class Run(
        private val request: SpeechRequest,
        private val onResult: (String) -> Unit,
        private val onError: (SpeechInputError) -> Unit,
    ) {
        @Volatile var stopping = false
        @Volatile var cancelled = false

        fun begin() {
            thread(name = "zeta-speech", isDaemon = true) { record() }
        }

        private fun record() {
            var id: Long? = null
            var bytes = 0L
            try {
                if (cancelled) return
                val mic = microphone()
                if (mic == null) {
                    fail(SpeechInputError(SpeechInputError.CLOUD, Strings.voiceErrorAudio()))
                    return
                }
                mic.use {
                    val opened = hub.open(request).also { id = it }
                    onMain { update { it.copy(phase = SpeechPhase.Listening) } }
                    do {
                        // 先记下再读：松手后还多录一段，最后一个字不会被切掉
                        val last = stopping
                        val pcm = mic.read() ?: break
                        if (cancelled) return
                        bytes += pcm.size
                        val progress = hub.push(opened, pcm)
                        onMain { update { it.copy(text = progress.text, level = progress.level) } }
                    } while (!last && !progress.stop)
                }
                onMain { finish() }
                val text = hub.finish(checkNotNull(id))
                id = null
                onMain {
                    usage.succeeded()
                    DiagLog.info(DiagTopic.App, "语音识别：结束，${text.length} 字")
                    done { onResult(text) }
                }
            } catch (e: Exception) {
                fail(SpeechInputError(SpeechInputError.CLOUD, e.message ?: e.javaClass.simpleName))
            } finally {
                id?.let { runCatching { hub.cancel(it) } }
                val seconds = (bytes / (Microphone.SAMPLE_RATE * 2f)).roundToInt()
                if (seconds > 0) main.post { usage.used(seconds) }
            }
        }

        private fun fail(error: SpeechInputError) = onMain {
            usage.failed()
            DiagLog.warn(DiagTopic.App, "语音识别：${error.message}")
            done { onError(error) }
        }

        private fun done(then: () -> Unit) {
            this@CloudSpeech.cancel()
            then()
        }

        private fun onMain(block: () -> Unit) {
            main.post { if (run === this) block() }
        }

        private fun update(change: (SpeechState) -> SpeechState) {
            val current = mutableState.value
            if (current.phase != SpeechPhase.Finishing) mutableState.value = change(current)
        }
    }

    companion object {
        /** 自动收尾时说完后停多久算结束。 */
        const val END_SILENCE_MS = 1_500
    }
}
