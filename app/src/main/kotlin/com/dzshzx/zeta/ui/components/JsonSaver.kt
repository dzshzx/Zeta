package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.saveable.Saver
import kotlinx.serialization.json.Json

internal val SaverJson = Json { ignoreUnknownKeys = true }

/** 用 `kotlinx.serialization.json.Json` 序列化可保存状态，替代按位置下标拼装的 `listSaver`。 */
internal inline fun <reified T : Any> jsonSaver(json: Json = SaverJson): Saver<T, String> =
    Saver(
        save = { value -> json.encodeToString(value) },
        restore = { saved -> runCatching { json.decodeFromString<T>(saved) }.getOrNull() },
    )

/** 可空版本的 [jsonSaver]：null 存为空串，反序列化失败时退回 null。 */
internal inline fun <reified T : Any> nullableJsonSaver(json: Json = SaverJson): Saver<T?, String> =
    Saver(
        save = { value -> if (value == null) "" else json.encodeToString(value) },
        restore = { saved ->
            if (saved.isEmpty()) null
            else runCatching { json.decodeFromString<T>(saved) }.getOrNull()
        },
    )

/** 需要把界面状态对象与可序列化快照互转时的通用 [Saver]。 */
internal inline fun <T : Any, reified S : Any> mappedJsonSaver(
    crossinline toSaved: (T) -> S,
    crossinline fromSaved: (S) -> T,
    json: Json = SaverJson,
): Saver<T, String> =
    Saver(
        save = { value -> json.encodeToString(toSaved(value)) },
        restore = { saved ->
            runCatching { fromSaved(json.decodeFromString<S>(saved)) }.getOrNull()
        },
    )
