package com.dzshzx.zeta.core

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/**
 * 存在 Zeta 自己的设置（shared_prefs/zeta.xml）里 [key] 下的一份清单（JSON 文本，由 [decode]、[encode] 换算）。
 * 界面、闹钟、通知监听、手机工具（工具线程）都会读写，用一把锁串起来；清单真改了以后在调用的线程上做 [onChanged]。 定时任务、通知触发规则、常用指令各是一份。
 */
open class PrefsListStore<T>(
    val key: String,
    private val decode: (String?) -> List<T>,
    private val encode: (List<T>) -> String,
    private val onChanged: (Context, List<T>) -> Unit = { _, _ -> },
) {
    protected val lock = Any()
    protected var cache: List<T>? = null
    private val main = MainHandler()

    /** 界面看的那份（可观察），在主线程上更新。先 [load] 过才有内容。 */
    var observed by mutableStateOf<List<T>>(emptyList())
        private set

    protected fun postMain(block: () -> Unit) {
        if (MainLoop.isMainThread()) block() else main.post(block)
    }

    protected fun prefs(context: Context) =
        context.applicationContext.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

    protected open fun onRawLoaded(raw: String?) {}

    /** 备份整份替换时更新旁路数据（如历史归档项），返回旁路数据是否发生变化。 */
    protected open fun onRawReplaced(raw: String?): Boolean = false

    protected open fun encodeForDisk(list: List<T>): String = encode(list)

    protected open fun onCacheInvalidated() {}

    fun load(context: Context): List<T> =
        synchronized(lock) {
            cache
                ?: run {
                    val raw = prefs(context).getString(key, null)
                    onRawLoaded(raw)
                    decode(raw).also {
                        cache = it
                        publish(it)
                    }
                }
        }

    /** 丢掉内存里的那份，从存储重读。 */
    fun reload(context: Context): List<T> =
        synchronized(lock) {
            cache = null
            onCacheInvalidated()
            load(context)
        }

    /** 仅清内存缓存，不立即打开 SharedPreferences（供 `ZetaPrefsMigration` 磁盘迁移后使用）。 */
    internal fun invalidateCache() =
        synchronized(lock) {
            cache = null
            onCacheInvalidated()
        }

    /** 改清单并存盘。返回改后的清单。 */
    fun update(context: Context, change: (List<T>) -> List<T>): List<T> {
        val next =
            synchronized(lock) {
                val before = load(context)
                val after = change(before)
                if (after == before) return before
                cache = after
                prefs(context).edit().putString(key, encodeForDisk(after)).apply()
                publish(after)
                after
            }
        onChanged(context, next)
        return next
    }

    /** 在同一把锁内修改旁路数据（如删除历史归档项）并写盘。 */
    protected fun updateArchived(context: Context, change: () -> Boolean) {
        synchronized(lock) {
            val active = load(context)
            if (!change()) return
            prefs(context).edit().putString(key, encodeForDisk(active)).apply()
        }
    }

    /** 设置备份导入：整份换成存储写法 [text] 解出来的清单，和别的改动一样存盘、更新界面、做 [onChanged]（定时任务据此重排闹钟）。 */
    fun replace(context: Context, text: String?): List<T> {
        val next =
            synchronized(lock) {
                val before = load(context)
                val after = decode(text)
                val archivedChanged = onRawReplaced(text)
                if (after == before && !archivedChanged) return before
                cache = after
                prefs(context).edit().putString(key, encodeForDisk(after)).apply()
                publish(after)
                after
            }
        onChanged(context, next)
        return next
    }

    private fun publish(list: List<T>) {
        postMain { observed = synchronized(lock) { cache } ?: list }
    }
}
