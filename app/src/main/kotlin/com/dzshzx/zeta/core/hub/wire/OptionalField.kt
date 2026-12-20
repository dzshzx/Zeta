package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder

/**
 * 增量补丁字段的三态包装，与 Go 侧 `hub/mobile.OptionalField[T]` 一一对应：
 * - [Absent]：JSON 键未出现（表示未变化，保留上一份值；序列化时配合 `encodeDefaults = false` 省略该键）；
 * - [Present]：JSON 键显式出现（包含显式 `[]` 或 `null`，通知接收方替换或清空）。
 */
@Serializable(with = OptionalFieldSerializer::class)
sealed interface OptionalField<out T> {
    /** JSON 中未出现该键。 */
    data object Absent : OptionalField<Nothing>

    /** JSON 中显式出现该键，值为 [value]（可为 `null` 或空集合）。 */
    data class Present<out T>(val value: T) : OptionalField<T>

    val isPresent: Boolean
        get() = this is Present

    val isAbsent: Boolean
        get() = this is Absent

    /** 键显式出现时返回其值；键缺失时返回 null。 */
    fun valueOrNull(): T? =
        when (this) {
            Absent -> null
            is Present -> value
        }

    /** 仅当键显式出现时转换内部值；键缺失时保持 [Absent]。 */
    fun <R> map(transform: (T) -> R): OptionalField<R> =
        when (this) {
            Absent -> Absent
            is Present -> Present(transform(value))
        }

    companion object {
        fun <T> of(value: T): OptionalField<T> = Present(value)
    }
}

/** 键显式出现时返回内部值，键缺失时返回 [fallback]。 */
fun <T> OptionalField<T>.orElse(fallback: T): T =
    when (this) {
        OptionalField.Absent -> fallback
        is OptionalField.Present -> value
    }

/**
 * [OptionalField] 的 kotlinx.serialization 序列化器：键存在时解码为 [OptionalField.Present]，键缺失时走属性默认值
 * [OptionalField.Absent]。
 */
class OptionalFieldSerializer<T>(private val valueSerializer: KSerializer<T>) :
    KSerializer<OptionalField<T>> {
    override val descriptor: SerialDescriptor = valueSerializer.descriptor

    override fun deserialize(decoder: Decoder): OptionalField<T> =
        OptionalField.Present(decoder.decodeSerializableValue(valueSerializer))

    override fun serialize(encoder: Encoder, value: OptionalField<T>) {
        when (value) {
            OptionalField.Absent ->
                throw SerializationException(
                    "OptionalField.Absent must not be serialized; omit via encodeDefaults = false and default value",
                )
            is OptionalField.Present ->
                encoder.encodeSerializableValue(valueSerializer, value.value)
        }
    }
}
