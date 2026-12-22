package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Immutable

/**
 * 不可变快照列表包装：显式告知 Compose 编译器该只读列表不会原地变更，避免把通用的 `kotlin.collections.List` 全局标稳导致传入可变
 * `ArrayList`/`SnapshotStateList` 时静默漏重组。
 *
 * 调用方须保证交出后不再修改底层列表；从可变集合或 `SnapshotStateList` 构造时请用 [toStableList] 先拍快照。
 */
@Immutable @JvmInline value class StableList<out T>(val items: List<T>) : List<T> by items

/** 不可变快照映射包装。 */
@Immutable
@JvmInline
value class StableMap<K, out V>(val entriesMap: Map<K, V>) : Map<K, V> by entriesMap

fun <T> List<T>.toStableList(): StableList<T> =
    when (this) {
        is StableList<T> -> this
        else -> StableList(if (isEmpty()) emptyList() else toList())
    }

fun <K, V> Map<K, V>.toStableMap(): StableMap<K, V> =
    when (this) {
        is StableMap<K, V> -> this
        else -> StableMap(if (isEmpty()) emptyMap() else toMap())
    }

fun <T> stableListOf(vararg elements: T): StableList<T> =
    StableList(if (elements.isEmpty()) emptyList() else elements.asList())

fun <T> emptyStableList(): StableList<T> = StableList(emptyList())

fun <K, V> emptyStableMap(): StableMap<K, V> = StableMap(emptyMap())
