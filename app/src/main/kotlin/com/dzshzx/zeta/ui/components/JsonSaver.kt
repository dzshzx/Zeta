package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import kotlinx.serialization.json.Json

internal val SaverJson = Json { ignoreUnknownKeys = true }

/** 用 `kotlinx.serialization.json.Json` 序列化可保存状态，替代按位置下标拼装的 `listSaver`。 */
internal inline fun <reified T : Any> jsonSaver(json: Json = SaverJson): Saver<T, String> =
    Saver(
        save = { value -> json.encodeToString(value) },
        restore = { saved -> runCatching { json.decodeFromString<T>(saved) }.getOrNull() },
    )

/**
 * 记住非空可序列化表单状态：使用 `rememberSaveable(saver = ...)` 而非 `stateSaver`， 确保进程重建反序列化失败返回 `null` 时安全回退执行
 * [init]，不产出内部值为 `null` 的非空 [MutableState]。
 */
@Composable
internal inline fun <reified T : Any> rememberJsonState(
    vararg inputs: Any?,
    json: Json = SaverJson,
    noinline init: () -> T,
): MutableState<T> {
    val saver =
        Saver<MutableState<T>, String>(
            save = { state -> json.encodeToString(state.value) },
            restore = { saved ->
                runCatching { json.decodeFromString<T>(saved) }.getOrNull()?.let(::mutableStateOf)
            },
        )
    return rememberSaveable(*inputs, saver = saver) { mutableStateOf(init()) }
}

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
