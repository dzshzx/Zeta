package com.dzshzx.zeta.core.voice

import android.Manifest
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.os.Handler
import android.os.Looper
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.i18n.Strings
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * 界面用的语音输入：每场开始时按设置挑识别（云端的额度用完、接连失败时改用系统的），停下正在朗读的回答，录音期间锁屏就停， 识别出的文字按术语表替换。
 *
 * 只给 Zeta 自己的界面用。别的应用经系统识别服务（ZetaRecognitionService）来的请求不走这里，不会用到用户付费的云端识别。
 */
class VoiceInput(
    private val context: Context,
    private val config: () -> SpeechConfig,
    private val hub: () -> SpeechHub?,
    private val usage: SpeechUsage,
    private val microphone: (() -> Microphone?)? = null,
    private val systemBackend: SpeechBackend? = null,
) : SpeechEngine {
    private val mutableState = MutableStateFlow(SpeechState())
    override val state: StateFlow<SpeechState> = mutableState.asStateFlow()
    private var engine: SpeechEngine? = null
    private var onError: ((SpeechInputError) -> Unit)? = null
    private val guard = RecordingGuard(context.applicationContext, ::interrupted)

    override fun start(
        autoEnd: Boolean,
        onResult: (String) -> Unit,
        onError: (SpeechInputError) -> Unit,
    ) {
        cancel()
        if (
            context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) !=
                PackageManager.PERMISSION_GRANTED
        ) {
            onError(
                SpeechInputError(SpeechInputError.NO_PERMISSION, Strings.voiceNoMicPermission()),
            )
            return
        }
        val current = config()
        val terms = SpeechTerms(current.terms)
        val picked = pick(current, terms)
        if (picked == null) {
            onError(SpeechInputError(SpeechInputError.CLOUD, Strings.voiceCloudUsedUp()))
            return
        }
        // 全局单活仲裁：先抢占并释放任何其他正在录音的 VoiceInput，再停朗读并抢占独占音频焦点
        arbiter.acquire(this, ::cancel)
        ReadAloud.stop(context)
        if (!guard.hold()) {
            arbiter.release(this)
            onError(SpeechInputError(SpeechInputError.INTERRUPTED, Strings.voiceMicBusy()))
            return
        }
        engine = picked
        this.onError = onError
        picked.start(
            autoEnd,
            onResult = { text ->
                if (engine !== picked) return@start
                release()
                onResult(terms.apply(text))
            },
            onError = { error ->
                if (engine !== picked) return@start
                release()
                onError(error)
            },
        )
    }

    private fun pick(config: SpeechConfig, terms: SpeechTerms): SpeechEngine? {
        val service = config.cloud
        val hub = if (service == null) null else hub()
        if (service == null || hub == null) return system()
        val left = usage.secondsLeft(config.dailyMinutes)
        val phone = systemBackend != null || SpeechInput.available(context)
        if (left == 0 || usage.resting && phone) {
            DiagLog.info(DiagTopic.App, "语音识别：云端${if (left == 0) "当天额度用完" else "接连失败"}，改用系统识别")
            return if (phone) system() else null
        }
        val request = SpeechRequest(config.provider, service, terms.prompt, maxSeconds = left)
        val openMic: () -> Microphone? =
            microphone ?: { Microphone.open(context, MicrophoneOptions.from(config)) }
        return CloudSpeech(hub, request, usage, mutableState, openMic)
    }

    private fun system() =
        SpeechInput(context, backend = systemBackend, mutableState = mutableState)

    override fun setAutoEnd(enabled: Boolean) {
        engine?.setAutoEnd(enabled)
    }

    override fun finish() {
        engine?.finish()
    }

    override fun cancel() {
        val current = engine
        release()
        current?.cancel()
    }

    private fun interrupted() {
        val callback = onError
        cancel()
        callback?.invoke(
            SpeechInputError(SpeechInputError.INTERRUPTED, Strings.voiceInterrupted()),
        )
    }

    private fun release() {
        arbiter.release(this)
        engine = null
        onError = null
        guard.release()
    }

    companion object {
        private val arbiter = VoiceSessionArbiter()

        /** 正在听写：这时不自动朗读回答，否则会打断录音，也会把朗读的声音录进去。主线程上用。 */
        val active: Boolean
            get() = arbiter.active
    }
}

/** 录音期间：拿着临时独占音频焦点（别的声音暂停），焦点真正丢失（来电、别的应用放声音）或锁屏时调 [onLost]；允许 CAN_DUCK(-3) 降音续录。 */
private class RecordingGuard(private val context: Context, private val onLost: () -> Unit) {
    private val main = Handler(Looper.getMainLooper())
    private var focus: AudioFocusRequest? = null
    private var held = false

    private val screenOff =
        object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) = lost("锁屏")
        }

    /** 拿不到音频焦点（正在通话）时返回 false。 */
    fun hold(): Boolean {
        release()
        if (!requestFocus()) return false
        context.registerReceiver(
            screenOff,
            IntentFilter(Intent.ACTION_SCREEN_OFF),
            Context.RECEIVER_NOT_EXPORTED,
        )
        held = true
        return true
    }

    private fun requestFocus(): Boolean {
        val audio = context.getSystemService(AudioManager::class.java)
        val request =
            AudioFocusRequest.Builder(VoiceAudioFocusPolicy.GAIN_TYPE)
                .setAudioAttributes(
                    AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_ASSISTANT)
                        .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                        .build(),
                )
                .setOnAudioFocusChangeListener(
                    { change ->
                        if (VoiceAudioFocusPolicy.isFatalLoss(change)) {
                            lost("音频焦点被拿走（$change）")
                        }
                    },
                    main,
                )
                .build()
        if (audio.requestAudioFocus(request) != AudioManager.AUDIOFOCUS_REQUEST_GRANTED)
            return false
        focus = request
        return true
    }

    private fun lost(why: String) {
        if (!held) return
        DiagLog.info(DiagTopic.App, "语音识别：$why，停止录音")
        onLost()
    }

    fun release() {
        focus?.let {
            context.getSystemService(AudioManager::class.java).abandonAudioFocusRequest(it)
        }
        focus = null
        if (held) context.unregisterReceiver(screenOff)
        held = false
    }
}
