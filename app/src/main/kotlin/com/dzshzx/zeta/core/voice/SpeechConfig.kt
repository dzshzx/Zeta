package com.dzshzx.zeta.core.voice

import com.dzshzx.zeta.core.KeystoreBox
import com.dzshzx.zeta.core.SecretBox
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.replaceWith
import java.io.File
import kotlin.concurrent.thread
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** 语音输入用哪种识别。写进文件和发给中枢（`hub/speech`）的名字是 [wire]，定了就不改。 */
@Serializable
enum class SpeechProvider(val wire: String) {
    /** 手机自带的识别服务，不用配置。 */
    @SerialName("system") System(""),

    /** 阿里云百炼的实时识别，边说边出字。 */
    @SerialName("dashscope") DashScope("dashscope"),

    /** OpenAI 兼容的转写接口，说完一次识别。 */
    @SerialName("openai") OpenAI("openai"),

    /** DeepSeek 语音识别接口，说完一次识别。 */
    @SerialName("deepseek") DeepSeek("deepseek"),
}

/** 一家云端识别服务怎么连，[url]、[model] 空着用默认的。每家各存一份，换一家时密钥不会发到别家去。 */
@Serializable
data class CloudSpeechService(
    val url: String = "",
    val key: String = "",
    val model: String = "",
    /** 百炼的热词列表编号。 */
    val vocabulary: String = "",
    /** 允许不加密的地址，只对回环和私网有效。 */
    val allowPlain: Boolean = false,
) {
    /** 不带密钥，免得谁顺手打进日志。 */
    override fun toString() = "CloudSpeechService(key=${if (key.isEmpty()) "no" else "yes"})"
}

@Serializable
data class SpeechConfig(
    val provider: SpeechProvider = SpeechProvider.System,
    val dashScope: CloudSpeechService = CloudSpeechService(),
    val openAI: CloudSpeechService = CloudSpeechService(),
    val deepSeek: CloudSpeechService = CloudSpeechService(),
    /** 术语表原文，见 [SpeechTerms]。 */
    val terms: String = "",
    /** 云端识别一天最多录多少分钟。 */
    val dailyMinutes: Int = DEFAULT_DAILY_MINUTES,
    /** 云端录音开启硬件降噪（NoiseSuppressor，硬件支持时生效）。 */
    val noiseSuppression: Boolean = true,
    /** 云端录音开启硬件回声消除（AcousticEchoCanceler，硬件支持时生效）。 */
    val echoCancellation: Boolean = true,
    /** 云端录音优先路由至蓝牙通信麦（BLE Headset 优先于 Bluetooth SCO）。 */
    val preferBluetoothMic: Boolean = true,
) {
    /** 现在用的云端服务，用系统识别时为 null。 */
    val cloud: CloudSpeechService?
        get() = service(provider)

    fun service(provider: SpeechProvider): CloudSpeechService? =
        when (provider) {
            SpeechProvider.System -> null
            SpeechProvider.DashScope -> dashScope
            SpeechProvider.OpenAI -> openAI
            SpeechProvider.DeepSeek -> deepSeek
        }

    fun withCloud(service: CloudSpeechService): SpeechConfig =
        when (provider) {
            SpeechProvider.System -> this
            SpeechProvider.DashScope -> copy(dashScope = service)
            SpeechProvider.OpenAI -> copy(openAI = service)
            SpeechProvider.DeepSeek -> copy(deepSeek = service)
        }

    companion object {
        const val DEFAULT_DAILY_MINUTES = 30
        val DAILY_MINUTES = listOf(10, 30, 60, 120)
    }
}

/**
 * 语音输入的配置：连同密钥整份加密存在 `files/voice_input/config.enc`，用的 Keystore 密钥不能导出，所以换机、云备份带不走； 不进 Zeta
 * 的设置备份，也不写日志。文件坏了或解不开时当没配置过，用系统识别。
 */
class SpeechConfigStore(
    private val file: File,
    private val box: SecretBox = KeystoreBox("zeta-voice-input-aes"),
) {
    private val mutableConfig = MutableStateFlow(SpeechConfig())
    val config: StateFlow<SpeechConfig> = mutableConfig.asStateFlow()
    private val json = Json { ignoreUnknownKeys = true }

    /** 在后台读出来，不挡启动；读完之前按系统识别算。 */
    fun loadInBackground() {
        if (file.isFile) thread(name = "zeta-speech-config", isDaemon = true) { load() }
    }

    fun load() {
        if (!file.isFile) return
        runCatching {
            json.decodeFromString<SpeechConfig>(
                box.open(file.readBytes()).toString(Charsets.UTF_8),
            )
        }
            .onSuccess { mutableConfig.value = it }
            .onFailure {
                // 只记异常的类名：解码出错的信息里会带着原文
                DiagLog.warn(DiagTopic.App, "语音输入：配置读不出来（${it.javaClass.simpleName}），用系统识别")
            }
    }

    suspend fun save(config: SpeechConfig) =
        withContext(Dispatchers.IO) {
            file.replaceWith(box.seal(json.encodeToString(config).toByteArray()))
            mutableConfig.value = config
        }
}

/**
 * 术语表：一行一条，「听错的=正确的」在识别后照着替换，只写一个词的不替换。等号右边和单独的词也作为提示词交给 OpenAI 兼容接口。 替换一遍完成，换出来的字不再参与替换；拉丁字母的词按整词、
 * 不分大小写地配。
 */
class SpeechTerms(text: String) {
    private val replacements: Map<String, String>
    private val pattern: Regex?

    /** 给识别服务的提示词，空串表示没有。 */
    val prompt: String

    init {
        val rows = text.lines().map { line -> line.split('=', '＝', limit = 2).map(String::trim) }
        replacements =
            rows
                .filter { it.size == 2 && it[0].isNotEmpty() && it[1].isNotEmpty() }
                .associate { (wrong, right) -> wrong.lowercase() to right }
        prompt = rows.map { it.last() }.filter { it.isNotEmpty() }.distinct().joinToString("、")
        pattern =
            replacements.keys
                .sortedByDescending { it.length }
                .joinToString("|") { word ->
                    val start = if (word.first().isLatin()) "(?<![A-Za-z0-9])" else ""
                    val end = if (word.last().isLatin()) "(?![A-Za-z0-9])" else ""
                    start + Regex.escape(word) + end
                }
                .takeIf { it.isNotEmpty() }
                ?.let { Regex(it, RegexOption.IGNORE_CASE) }
    }

    fun apply(text: String): String =
        pattern?.replace(text) { replacements[it.value.lowercase()] ?: it.value } ?: text

    private fun Char.isLatin() = this in 'a'..'z' || this in 'A'..'Z' || this in '0'..'9'
}
