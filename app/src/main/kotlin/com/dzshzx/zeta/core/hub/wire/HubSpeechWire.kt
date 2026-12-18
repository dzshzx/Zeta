package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
internal data class SpeechOpenParamsWire(
    val provider: String,
    val url: String = "",
    val key: String = "",
    val model: String = "",
    val vocabulary: String = "",
    val prompt: String = "",
    @SerialName("allow_plain") val allowPlain: Boolean = false,
    @SerialName("max_seconds") val maxSeconds: Int = 0,
    @SerialName("end_silence_ms") val endSilenceMs: Int = 0,
)

@Serializable internal data class SpeechOpenWire(val id: Long)

@Serializable internal data class SpeechPushParamsWire(val id: Long, val pcm: String)

@Serializable
internal data class SpeechPushWire(
    val text: String = "",
    val level: Float = 0f,
    val stop: String = "",
)

@Serializable internal data class SpeechRefWire(val id: Long)

@Serializable internal data class SpeechFinishWire(val text: String = "", val seconds: Double = 0.0)
