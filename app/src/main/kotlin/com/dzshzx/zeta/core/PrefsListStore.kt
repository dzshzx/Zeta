package com.dzshzx.zeta.core

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement

/**
 * 存在 Zeta 自己的设置（shared_prefs/zeta.xml）里 [key] 下的一份清单（JSON 文本，由 [decode]、[encode] 换算）。
 * 界面、闹钟、通知监听、手机工具（工具线程）都会读写，用一把锁串起来；清单真改了以后在调用的线程上做 [onChanged]。定时任务、通知触发规则各是一份。
 */
open class PrefsListStore<T>(
    val key: String,
    private val decode: (String?) -> List<T>,
    private val encode: (List<T>) -> String,
    private val onChanged: (Context, List<T>) -> Unit = { _, _ -> },
) {
    private val lock = Any()
    private var cache: List<T>? = null
    private var cacheVersion: Long = 0L
    private val main = MainHandler()

    /** 界面看的那份（可观察），在主线程上更新。先 [load] 过才有内容。 */
    var observed by mutableStateOf<List<T>>(emptyList())
        private set

    protected open fun postMain(block: () -> Unit) {
        if (MainLoop.isMainThread()) block() else main.post(block)
    }

    private fun prefs(context: Context) =
        context.applicationContext.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

    private fun writeDiskLocked(context: Context, list: List<T>) {
        prefs(context).edit().putString(key, encode(list)).apply()
    }

    fun load(context: Context): List<T> =
        synchronized(lock) {
            cache
                ?: decode(prefs(context).getString(key, null)).also {
                    cache = it
                    publish(it, ++cacheVersion)
                }
        }

    /** 丢掉内存里的那份，从存储重读。 */
    fun reload(context: Context): List<T> =
        synchronized(lock) {
            cache = null
            cacheVersion++
            load(context)
        }

    /** 改清单并存盘。返回改后的清单。 */
    fun update(context: Context, change: (List<T>) -> List<T>): List<T> {
        val next =
            synchronized(lock) {
                val before = load(context)
                val after = change(before)
                if (after == before) return before
                cache = after
                writeDiskLocked(context, after)
                publish(after, ++cacheVersion)
                after
            }
        onChanged(context, next)
        return next
    }

    /** 设置备份导入：整份换成存储写法 [text] 解出来的清单，和别的改动一样存盘、更新界面；仅当列表变化时调用 [onChanged]（定时任务据此重排闹钟）。 */
    fun replace(context: Context, text: String?): List<T> {
        val after =
            synchronized(lock) {
                val before = load(context)
                val decoded = decode(text)
                if (decoded == before) return before
                cache = decoded
                writeDiskLocked(context, decoded)
                publish(decoded, ++cacheVersion)
                decoded
            }
        onChanged(context, after)
        return after
    }

    private fun publish(list: List<T>, version: Long) {
        postMain {
            synchronized(lock) {
                if (cacheVersion != version) return@postMain
                observed = cache ?: list
            }
        }
    }
}

/** 容错解码 JSON 数组清单：非数组或空串返回空表，忽略单条解码失败或返回 null 的条目并按 [id] 去重。 */
internal inline fun <T> decodeJsonList(
    json: Json,
    text: String?,
    id: (T) -> String,
    decodeItem: (JsonElement) -> T?,
): List<T> {
    if (text.isNullOrBlank()) return emptyList()
    val array =
        runCatching { json.parseToJsonElement(text) as? JsonArray }.getOrNull()
            ?: return emptyList()
    val active = ArrayList<T>()
    val seen = HashSet<String>()
    for (element in array) {
        val item = runCatching { decodeItem(element) }.getOrNull() ?: continue
        if (seen.add(id(item))) active += item
    }
    return active
}
