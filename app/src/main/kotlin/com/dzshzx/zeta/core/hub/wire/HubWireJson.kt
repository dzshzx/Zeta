package com.dzshzx.zeta.core.hub.wire

import com.dzshzx.zeta.core.hub.HubFormatException
import java.util.Base64
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject

/**
 * `core/hub/wire/` 共用的 `kotlinx.serialization` 编解码入口：
 * - `ignoreUnknownKeys = true` 保证单调协议升级期间忽略无关辅助字段（跨端契约仍由 [strictContractJson] 严格校验）；
 * - `coerceInputValues = true` 使显式传入的 `null` 对带默认值的非空字段回落默认值，不误抛解码异常；
 * - `encodeDefaults = false` 使带默认值的字段（含 [OptionalField.Absent]）在编码时自动省略，而显式传入的
 *   [OptionalField.Present]（含 `null` / `[]`）照常写出；
 * - 解码遇到字段类型不匹配时统一抛出 [HubFormatException]，供上层记诊断日志并触发整份重同步。
 */
internal object HubWireJson {
    val json: Json = Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
        encodeDefaults = false
    }

    /**
     * 跨端契约测试专用严格 JSON 配置：
     * - `ignoreUnknownKeys = false` 捕获未同步的协议新增或改名字段；
     * - `coerceInputValues = false` 禁止 `null` 或非法值静默回落默认值；
     * - `encodeDefaults = false` 与生产保持一致，验证 [OptionalField.Absent] 局部补丁不写出未改字段。
     */
    val strictContractJson: Json = Json {
        ignoreUnknownKeys = false
        coerceInputValues = false
        encodeDefaults = false
    }

    fun parseObject(line: String): JsonObject = json.parseToJsonElement(line).jsonObject

    fun <T> decode(serializer: KSerializer<T>, element: JsonElement, field: String): T =
        try {
            json.decodeFromJsonElement(serializer, element)
        } catch (err: SerializationException) {
            throw HubFormatException(
                field,
                "valid $field (${err.message ?: err.javaClass.simpleName})",
            )
        } catch (err: IllegalArgumentException) {
            throw HubFormatException(
                field,
                "valid $field (${err.message ?: err.javaClass.simpleName})",
            )
        }

    fun <T> decodeString(serializer: KSerializer<T>, text: String, field: String): T =
        try {
            json.decodeFromString(serializer, text)
        } catch (err: SerializationException) {
            throw HubFormatException(
                field,
                "valid $field (${err.message ?: err.javaClass.simpleName})",
            )
        } catch (err: IllegalArgumentException) {
            throw HubFormatException(
                field,
                "valid $field (${err.message ?: err.javaClass.simpleName})",
            )
        }

    fun <T> encodeObject(serializer: KSerializer<T>, value: T): JsonObject =
        json.encodeToJsonElement(serializer, value).jsonObject

    fun encodeBase64(bytes: ByteArray): String = Base64.getEncoder().encodeToString(bytes)

    fun decodeBase64(text: String?): ByteArray =
        if (text.isNullOrEmpty()) ByteArray(0)
        else
            try {
                Base64.getDecoder().decode(text)
            } catch (err: IllegalArgumentException) {
                throw HubFormatException(
                    "base64",
                    "valid base64 (${err.message ?: err.javaClass.simpleName})",
                )
            }
}
