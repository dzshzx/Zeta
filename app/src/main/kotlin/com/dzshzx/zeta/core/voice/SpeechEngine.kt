package com.dzshzx.zeta.core.voice

import kotlinx.coroutines.flow.StateFlow

/**
 * 一种语音识别：系统的识别服务（[SpeechInput]）、云端的（[CloudSpeech]），界面用的是按设置在两者间挑的 [VoiceInput]。一次一场，都在主线程上调用：
 * [start] 开始，[state] 里是实时文字，[finish] 停止收音、等最后的结果，[cancel] 丢掉这一场。
 */
interface SpeechEngine {
    val state: StateFlow<SpeechState>

    /**
     * 开始一场，已有一场时先取消它。[onResult] 拿到最后的文字（可能是空串，表示没听到话），[onError] 在出错时调用；[cancel] 之后两者都不再调用。
     * [autoEnd] 时说完一句、停顿一会儿就自己收尾，否则等 [finish]（静音太久、录满时长也会自己收尾）。
     */
    fun start(
        autoEnd: Boolean = false,
        onResult: (String) -> Unit,
        onError: (SpeechInputError) -> Unit,
    )

    /** 动态切换当前进行中场次的静音自动收尾（如 150–350ms 短按松手切为轻点听写时同步开启）。 */
    fun setAutoEnd(enabled: Boolean) = Unit

    fun finish()

    fun cancel()
}
