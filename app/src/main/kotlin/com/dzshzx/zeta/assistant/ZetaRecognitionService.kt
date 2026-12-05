package com.dzshzx.zeta.assistant

import android.content.ComponentName
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.speech.RecognitionListener
import android.speech.RecognitionService
import android.speech.SpeechRecognizer
import com.dzshzx.zeta.core.voice.SpeechBackend

/**
 * 系统识别服务：数字助理必须带一个识别服务才能被选上，选上后它也成了系统默认的语音识别。它自己不识别，每次开始时挑一个手机上别的识别服务 （[SpeechBackend.choose]：跳过
 * Zeta 自己，小米的优先），把调用方的请求原样交过去，再把回调原样转回来。
 *
 * 系统默认识别服务的设置项就是它自己，所以挑下游时不看那个设置。同一时刻只有一个会话，新的开始会顶掉还没结束的旧会话； 会话状态和 [SpeechRecognizer] 的创建、调用都在主线程上。
 */
class ZetaRecognitionService : RecognitionService() {
    private val main = Handler(Looper.getMainLooper())

    /** 当前会话；没有时为 null。只在主线程读写。 */
    private var session: Session? = null

    override fun getMaxConcurrentSessionsCount(): Int = 1

    override fun onStartListening(recognizerIntent: Intent, listener: Callback) {
        main.post { start(recognizerIntent, listener) }
    }

    override fun onStopListening(listener: Callback) {
        main.post {
            val current = session?.takeIf { it.caller === listener } ?: return@post
            runCatching { current.recognizer.stopListening() }
        }
    }

    override fun onCancel(listener: Callback) {
        main.post {
            val current = session?.takeIf { it.caller === listener } ?: return@post
            runCatching { current.recognizer.cancel() }
            end(current)
        }
    }

    override fun onDestroy() {
        session?.let(::end)
        super.onDestroy()
    }

    private fun start(intent: Intent, caller: Callback) {
        // 旧会话直接丢掉：它的调用方不再收到任何回调，也不收错误
        session?.let(::end)
        val target = downstream()
        if (target == null) {
            caller.safely { error(SpeechRecognizer.ERROR_RECOGNIZER_BUSY) }
            return
        }
        val recognizer = runCatching {
            SpeechRecognizer.createSpeechRecognizer(this, target)
        }
            .getOrNull()
        if (recognizer == null) {
            caller.safely { error(SpeechRecognizer.ERROR_CLIENT) }
            return
        }
        val next = Session(caller, recognizer)
        session = next
        val started = runCatching {
            recognizer.setRecognitionListener(Relay(next))
            recognizer.startListening(intent)
        }
        if (started.isFailure) {
            caller.safely { error(SpeechRecognizer.ERROR_CLIENT) }
            end(next)
        }
    }

    /** 这次转给谁：本机声明了识别服务接口的全部服务里挑一个；查不到时为 null。 */
    private fun downstream(): ComponentName? {
        val installed = runCatching {
            packageManager
                .queryIntentServices(Intent(SERVICE_INTERFACE), 0)
                .mapNotNull { it.serviceInfo }
                .map { ComponentName(it.packageName, it.name).flattenToString() }
        }
            .getOrDefault(emptyList())
        return SpeechBackend.choose(installed, configured = null)
            ?.let(ComponentName::unflattenFromString)
    }

    /** 结束 [ended]：它还是当前会话时才清掉、销毁下游；已经被新会话顶掉的不再碰。 */
    private fun end(ended: Session) {
        if (session !== ended) return
        session = null
        runCatching { ended.recognizer.setRecognitionListener(null) }
        runCatching { ended.recognizer.destroy() }
    }

    private class Session(val caller: Callback, val recognizer: SpeechRecognizer)

    /** 把下游的回调转给 [owner] 的调用方；[owner] 已不是当前会话时一概不转。 */
    private inner class Relay(private val owner: Session) : RecognitionListener {
        private fun forward(block: Callback.() -> Unit) {
            if (session === owner) owner.caller.safely(block)
        }

        /** 转完这一条，会话就结束了。 */
        private fun finish(block: Callback.() -> Unit) {
            if (session !== owner) return
            owner.caller.safely(block)
            end(owner)
        }

        override fun onReadyForSpeech(params: Bundle?) = forward { readyForSpeech(params) }

        override fun onBeginningOfSpeech() = forward { beginningOfSpeech() }

        override fun onRmsChanged(rmsdB: Float) = forward { rmsChanged(rmsdB) }

        override fun onBufferReceived(buffer: ByteArray?) = forward { bufferReceived(buffer) }

        override fun onEndOfSpeech() = forward { endOfSpeech() }

        override fun onPartialResults(partialResults: Bundle?) = forward {
            partialResults(partialResults)
        }

        override fun onSegmentResults(segmentResults: Bundle) = forward {
            segmentResults(segmentResults)
        }

        override fun onLanguageDetection(results: Bundle) = forward { languageDetection(results) }

        // 下游自定义的事件调用方不认识，不转
        override fun onEvent(eventType: Int, params: Bundle?) = Unit

        override fun onError(code: Int) = finish { error(code) }

        override fun onResults(bundle: Bundle?) = finish { results(bundle) }

        override fun onEndOfSegmentedSession() = finish { endOfSegmentedSession() }
    }
}

/** 调用方可能已经不在了（进程死了时是 RemoteException），对它的每次调用都不让异常冒出来。 */
private inline fun RecognitionService.Callback.safely(
    block: RecognitionService.Callback.() -> Unit,
) {
    runCatching { block() }
}
