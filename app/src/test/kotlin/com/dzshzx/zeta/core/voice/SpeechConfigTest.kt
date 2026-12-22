package com.dzshzx.zeta.core.voice

import android.media.AudioDeviceInfo
import com.dzshzx.zeta.core.SecretBox
import java.io.File
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

/** 语音输入的配置加密存取、术语表。 */
class SpeechConfigTest {
    @get:Rule val folder = TemporaryFolder()

    private object FlipBox : SecretBox {
        override fun seal(plain: ByteArray) =
            plain.map { (it.toInt() xor 0x5a).toByte() }.toByteArray()

        override fun open(sealed: ByteArray) = seal(sealed)
    }

    private val config =
        SpeechConfig(
            provider = SpeechProvider.OpenAI,
            dashScope = CloudSpeechService(key = "sk-dash"),
            openAI = CloudSpeechService(url = "https://example.com/v1", key = "sk-open"),
            deepSeek = CloudSpeechService(key = "sk-deep"),
            terms = "配森=Python",
        )

    @Test
    fun savesSealedAndLoadsBack() = runBlocking {
        val file = File(folder.root, "voice_input/config.enc")
        SpeechConfigStore(file, FlipBox).save(config)
        assertFalse("密钥不能明文落盘", file.readText().contains("sk-"))
        assertEquals(listOf("config.enc"), file.parentFile!!.list()!!.toList())
        val again = SpeechConfigStore(file, FlipBox).apply { load() }
        assertEquals(config, again.config.value)
        assertEquals(config.openAI, again.config.value.cloud)
    }

    @Test
    fun brokenFileFallsBackToThePhone() {
        val file = File(folder.root, "config.enc").apply { writeText("not sealed") }
        val store = SpeechConfigStore(file, FlipBox).apply { load() }
        assertEquals(SpeechProvider.System, store.config.value.provider)
    }

    @Test
    fun keysStayOutOfToString() {
        assertFalse(config.toString(), config.toString().contains("sk-"))
    }

    @Test
    fun switchingServicesKeepsEachKey() {
        val moved = config.copy(provider = SpeechProvider.DashScope)
        assertEquals("sk-dash", moved.cloud!!.key)
        val changed = moved.withCloud(moved.cloud!!.copy(model = "m"))
        assertEquals("m", changed.dashScope.model)
        assertEquals(config.openAI, changed.openAI)
        val ds = config.copy(provider = SpeechProvider.DeepSeek)
        assertEquals("sk-deep", ds.cloud!!.key)
        assertEquals(
            "https://proxy.example.com",
            ds.withCloud(ds.cloud!!.copy(url = "https://proxy.example.com")).deepSeek.url,
        )
        assertEquals(
            config.openAI,
            ds.withCloud(ds.cloud!!.copy(url = "https://proxy.example.com")).openAI,
        )
    }

    @Test
    fun termsReplaceOnceAndByWholeWord() {
        val terms =
            SpeechTerms("配森=Python\njason＝JSON\nzeta = Zeta\n配森三=Python 3\nCompose\n=坏的\n\n")
        assertEquals("用 Python 3 和 Python 解析 JSON", terms.apply("用 配森三 和 配森 解析 Jason"))
        assertEquals("jasonite 不动，Zeta 换了", terms.apply("jasonite 不动，ZETA 换了"))
        assertEquals("Python、JSON、Zeta、Python 3、Compose、坏的", terms.prompt)
        assertEquals("原样", SpeechTerms("").apply("原样"))
        assertEquals("换出来的不再换", "b", SpeechTerms("a=b\nb=c").apply("a"))
    }

    @Test
    fun legacyJsonWithoutAudioFlagsDefaultsToEnabled() {
        val file = File(folder.root, "legacy.enc")
        val legacyJson = """{"provider":"dashscope","dailyMinutes":60}"""
        file.writeBytes(FlipBox.seal(legacyJson.toByteArray()))
        val loaded = SpeechConfigStore(file, FlipBox).apply { load() }.config.value
        assertEquals(SpeechProvider.DashScope, loaded.provider)
        assertEquals(60, loaded.dailyMinutes)
        assertTrue(loaded.noiseSuppression)
        assertTrue(loaded.echoCancellation)
        assertTrue(loaded.preferBluetoothMic)
    }

    @Test
    fun audioFlagsRoundTripThroughStore() = runBlocking {
        val file = File(folder.root, "audio_flags.enc")
        val custom =
            config.copy(
                noiseSuppression = false,
                echoCancellation = true,
                preferBluetoothMic = false,
            )
        SpeechConfigStore(file, FlipBox).save(custom)
        val loaded = SpeechConfigStore(file, FlipBox).apply { load() }.config.value
        assertEquals(custom, loaded)
        val opts = MicrophoneOptions.from(loaded)
        assertFalse(opts.noiseSuppression)
        assertTrue(opts.echoCancellation)
        assertFalse(opts.preferBluetoothMic)
    }

    @Test
    fun bluetoothMicPolicyPrefersBleHeadsetOverSco() {
        assertEquals(
            AudioDeviceInfo.TYPE_BLE_HEADSET,
            BluetoothMicPolicy.pickPreferredDeviceType(
                listOf(
                    AudioDeviceInfo.TYPE_BUILTIN_MIC,
                    AudioDeviceInfo.TYPE_BLUETOOTH_SCO,
                    AudioDeviceInfo.TYPE_BLE_HEADSET,
                ),
            ),
        )
        assertEquals(
            AudioDeviceInfo.TYPE_BLUETOOTH_SCO,
            BluetoothMicPolicy.pickPreferredDeviceType(
                listOf(AudioDeviceInfo.TYPE_BUILTIN_MIC, AudioDeviceInfo.TYPE_BLUETOOTH_SCO),
            ),
        )
        assertNull(
            BluetoothMicPolicy.pickPreferredDeviceType(
                listOf(AudioDeviceInfo.TYPE_BUILTIN_MIC, AudioDeviceInfo.TYPE_WIRED_HEADSET),
            ),
        )
    }
}
