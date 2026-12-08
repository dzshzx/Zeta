package com.dzshzx.zeta.assistant

import android.content.AttributionSource
import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import android.os.Bundle
import android.os.Looper
import android.os.Process
import android.speech.RecognitionService
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import com.dzshzx.zeta.RobolectricTests
import java.lang.reflect.Proxy
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadow.api.Shadow
import org.robolectric.shadows.ShadowSpeechRecognizer

/**
 * 系统识别服务的代理：挑下游、把请求原样交过去、把回调原样转回来、新的一场顶掉旧的。下游是 Robolectric 的假识别器，由测试替它回调；
 * 调用方的回调对象用反射造（系统里由框架建），收到什么记在 [Caller.events] 里。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ZetaRecognitionServiceTest {
    private val controller = Robolectric.buildService(ZetaRecognitionService::class.java).create()
    private val service: ZetaRecognitionService = controller.get()

    @After
    fun tearDown() {
        ShadowSpeechRecognizer.reset()
    }

    /** 调用方：系统框架交给识别服务的回调，背后是调用方进程里的监听。 */
    private inner class Caller {
        val events = mutableListOf<String>()
        val callback: RecognitionService.Callback = callbackFor { name, args ->
            events += if (args.isNullOrEmpty()) name else "$name:${args[0]}"
        }
    }

    private fun callbackFor(
        record: (String, Array<out Any?>?) -> Unit,
    ): RecognitionService.Callback {
        // 调用方的监听接口不在公开 SDK 里，按名字取
        val listenerType = Class.forName("android.speech.IRecognitionListener")
        val listener =
            Proxy.newProxyInstance(listenerType.classLoader, arrayOf(listenerType)) {
                _,
                method,
                args ->
                if (method.name == "asBinder") null else record(method.name, args)
            }
        val constructor =
            RecognitionService.Callback::class
                .java
                .getDeclaredConstructor(
                    RecognitionService::class.java,
                    listenerType,
                    AttributionSource::class.java,
                )
                .apply { isAccessible = true }
        val source =
            AttributionSource.Builder(Process.myUid()).setPackageName(service.packageName).build()
        return constructor.newInstance(service, listener, source)
    }

    /** 装上一个声明了识别服务接口的别的应用。 */
    private fun install(component: ComponentName) {
        val pm = shadowOf(service.packageManager)
        pm.addServiceIfNotPresent(component)
        pm.addIntentFilterForService(component, IntentFilter(RecognitionService.SERVICE_INTERFACE))
    }

    /** 像基类的 Handler 那样在主线程上调用回调，再把主线程排着的消息跑完。 */
    private fun call(name: String, vararg args: Any) {
        invoke(name, *args)
        shadowOf(Looper.getMainLooper()).idle()
    }

    /** 只调用回调，不跑主线程排着的消息。 */
    private fun invoke(name: String, vararg args: Any) {
        val types = args.map {
            if (it is Intent) Intent::class.java else RecognitionService.Callback::class.java
        }
        ZetaRecognitionService::class
            .java
            .getDeclaredMethod(name, *types.toTypedArray())
            .apply { isAccessible = true }
            .invoke(service, *args)
    }

    private val downstream: ShadowSpeechRecognizer
        get() = Shadow.extract(ShadowSpeechRecognizer.getLatestSpeechRecognizer())

    private fun words(text: String) =
        Bundle().apply {
            putStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION, arrayListOf(text))
        }

    private val request =
        Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE, "zh-CN")

    @Test
    fun noOtherRecognizerMeansBusy() {
        val caller = Caller()
        call("onStartListening", request, caller.callback)
        assertEquals(listOf("onError:${SpeechRecognizer.ERROR_RECOGNIZER_BUSY}"), caller.events)
    }

    @Test
    fun relaysTheRequestAndTheCallbacks() {
        install(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        val caller = Caller()
        call("onStartListening", request, caller.callback)
        assertEquals(
            "zh-CN",
            downstream.lastRecognizerIntent.getStringExtra(RecognizerIntent.EXTRA_LANGUAGE),
        )

        downstream.triggerOnReadyForSpeech(Bundle())
        downstream.triggerOnRmsChanged(3f)
        downstream.triggerOnPartialResults(words("今天"))
        downstream.triggerOnEndOfSpeech()
        downstream.triggerOnResults(words("今天天气不错"))
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(
            listOf(
                "onReadyForSpeech",
                "onRmsChanged",
                "onPartialResults",
                "onEndOfSpeech",
                "onResults",
            ),
            caller.events.map { it.substringBefore(':') },
        )
        assertEquals("onRmsChanged:3.0", caller.events[1])
        assertTrue("有了结果这一场就结束，下游销毁", downstream.isDestroyed)
    }

    @Test
    fun relaysErrorsAsIsAndEndsTheSession() {
        install(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        val caller = Caller()
        call("onStartListening", request, caller.callback)
        downstream.triggerOnError(SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS)
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(
            listOf("onError:${SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS}"),
            caller.events,
        )
        assertTrue(downstream.isDestroyed)
    }

    @Test
    fun aNewStartReplacesTheOldSessionSilently() {
        install(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        val first = Caller()
        call("onStartListening", request, first.callback)
        val old = downstream
        val second = Caller()
        call("onStartListening", request, second.callback)
        assertTrue("旧的下游销毁", old.isDestroyed)

        downstream.triggerOnResults(words("第二场"))
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals("旧的调用方什么都收不到，也不收错误", emptyList<String>(), first.events)
        assertEquals(listOf("onResults"), second.events.map { it.substringBefore(':') })
    }

    @Test
    fun stopAndCancelOnlyTouchTheCurrentSession() {
        install(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        val stranger = Caller()
        val caller = Caller()
        call("onStartListening", request, caller.callback)
        call("onCancel", stranger.callback)
        assertTrue("别人的取消不算", !downstream.isDestroyed)
        call("onCancel", caller.callback)
        assertTrue(downstream.isDestroyed)
        assertEquals(emptyList<String>(), caller.events)
    }

    @Test
    fun destroyRightAfterStartLeavesNoLiveDownstream() {
        install(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        val caller = Caller()
        // 系统把开始送到主线程后、主线程还没轮到别的消息时，服务就被销毁了
        invoke("onStartListening", request, caller.callback)
        controller.destroy()
        shadowOf(Looper.getMainLooper()).idle()
        val latest = ShadowSpeechRecognizer.getLatestSpeechRecognizer()
        assertTrue(
            "销毁以后不能留下还活着的下游",
            latest == null || Shadow.extract<ShadowSpeechRecognizer>(latest).isDestroyed,
        )
    }

    @Test
    fun aStartArrivingAfterDestroyCreatesNothing() {
        install(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        controller.destroy()
        val caller = Caller()
        call("onStartListening", request, caller.callback)
        assertEquals(null, ShadowSpeechRecognizer.getLatestSpeechRecognizer())
        assertEquals(listOf("onError:${SpeechRecognizer.ERROR_CLIENT}"), caller.events)
    }

    @Test
    fun oneSessionAtATimeAndDestroyReleasesIt() {
        install(ComponentName("com.example.asr", "com.example.asr.AsrService"))
        call("onStartListening", request, Caller().callback)
        assertEquals(1, service.maxConcurrentSessionsCount)
        controller.destroy()
        assertTrue("服务销毁时一并销毁下游", downstream.isDestroyed)
    }
}
