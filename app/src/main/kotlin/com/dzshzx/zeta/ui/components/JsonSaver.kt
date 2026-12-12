package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import kotlinx.serialization.json.Json

internal val SaverJson = Json { ignoreUnknownKeys = true }

internal inline fun <reified T : Any> jsonSaver(json: Json = SaverJson): Saver<T, String> =
    Saver(
        save = { value -> json.encodeToString(value) },
        restore = { saved -> runCatching { json.decodeFromString<T>(saved) }.getOrNull() },
    )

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

internal inline fun <reified T : Any> nullableJsonSaver(json: Json = SaverJson): Saver<T?, String> =
    Saver(
        save = { value -> if (value == null) "" else json.encodeToString(value) },
        restore = { saved ->
            if (saved.isEmpty()) null
            else runCatching { json.decodeFromString<T>(saved) }.getOrNull()
        },
    )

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
