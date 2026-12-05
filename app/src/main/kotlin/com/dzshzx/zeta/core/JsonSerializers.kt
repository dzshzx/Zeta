package com.dzshzx.zeta.core

import java.time.LocalDate
import java.time.LocalTime
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder

/** `java.time.LocalTime` 的窄序列化器：按当天秒数编码，供表单状态恢复使用。 */
object LocalTimeSerializer : KSerializer<LocalTime> {
    override val descriptor: SerialDescriptor =
        PrimitiveSerialDescriptor("com.dzshzx.zeta.core.LocalTime", PrimitiveKind.INT)

    override fun serialize(encoder: Encoder, value: LocalTime) {
        encoder.encodeInt(value.toSecondOfDay())
    }

    override fun deserialize(decoder: Decoder): LocalTime {
        val sec = decoder.decodeInt()
        if (sec !in 0 until 86_400) {
            throw SerializationException("LocalTime secondOfDay out of range: $sec")
        }
        return LocalTime.ofSecondOfDay(sec.toLong())
    }
}

/** `java.time.LocalDate` 的窄序列化器：按纪元天数编码，供表单状态恢复使用。 */
object LocalDateSerializer : KSerializer<LocalDate> {
    override val descriptor: SerialDescriptor =
        PrimitiveSerialDescriptor("com.dzshzx.zeta.core.LocalDate", PrimitiveKind.LONG)

    override fun serialize(encoder: Encoder, value: LocalDate) {
        encoder.encodeLong(value.toEpochDay())
    }

    override fun deserialize(decoder: Decoder): LocalDate {
        val day = decoder.decodeLong()
        return runCatching { LocalDate.ofEpochDay(day) }
            .getOrElse { throw SerializationException("LocalDate epochDay out of range: $day", it) }
    }
}
