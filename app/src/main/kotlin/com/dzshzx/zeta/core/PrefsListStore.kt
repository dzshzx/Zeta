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
    protected var cacheVersion: Long = 0L
    private val main = MainHandler()

    /** 界面看的那份（可观察），在主线程上更新。先 [load] 过才有内容。 */
    var observed by mutableStateOf<List<T>>(emptyList())
        private set

    protected open fun postMain(block: () -> Unit) {
        if (MainLoop.isMainThread()) block() else main.post(block)
    }

    protected fun prefs(context: Context) =
        context.applicationContext.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

    protected class ReplaceResult<T>(val active: List<T>, val activeChanged: Boolean)

    protected open fun loadLocked(raw: String?): List<T> =
        decode(raw).also {
            cache = it
            publish(it, ++cacheVersion)
        }

    protected open fun replaceLocked(text: String?, before: List<T>): ReplaceResult<T>? {
        val after = decode(text)
        if (after == before) return null
        cache = after
        publish(after, ++cacheVersion)
        return ReplaceResult(after, activeChanged = true)
    }

    protected open fun encodeForDisk(list: List<T>): String = encode(list)

    protected open fun clearCacheLocked() {
        cache = null
        cacheVersion++
    }

    protected fun writeDiskLocked(context: Context, list: List<T>) {
        prefs(context).edit().putString(key, encodeForDisk(list)).apply()
    }

    protected fun assignObserved(list: List<T>) {
        observed = list
    }

    fun load(context: Context): List<T> =
        synchronized(lock) { cache ?: loadLocked(prefs(context).getString(key, null)) }

    /** 丢掉内存里的那份，从存储重读。 */
    fun reload(context: Context): List<T> =
        synchronized(lock) {
            clearCacheLocked()
            load(context)
        }

    /** 仅清内存缓存，不立即打开 SharedPreferences（供 `ZetaPrefsMigration` 磁盘迁移后使用）。 */
    internal fun invalidateCache() = synchronized(lock) { clearCacheLocked() }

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

    /** 设置备份导入：整份换成存储写法 [text] 解出来的清单，和别的改动一样存盘、更新界面；仅当活跃列表变化时调用 [onChanged]（定时任务据此重排闹钟）。 */
    fun replace(context: Context, text: String?): List<T> {
        val outcome =
            synchronized(lock) {
                val before = load(context)
                val result = replaceLocked(text, before) ?: return before
                writeDiskLocked(context, result.active)
                result
            }
        if (outcome.activeChanged) onChanged(context, outcome.active)
        return outcome.active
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

/**
 * 同一份 [key] 下同时存放活跃列表 [T] 与只读历史归档列表 [A] 的清单存储。 在 [load] 与 [replace] 中仅解析一次 JSON
 * 并同步更新活跃与归档缓存，再合并于单次主线程回调发布 [observed] 与 [archivedObserved]。
 */
open class ArchivedPrefsListStore<T, A>(
    key: String,
    private val decodePartitioned: (String?) -> Pair<List<T>, List<A>>,
    private val encodePartitioned: (List<T>, List<A>) -> String,
    private val archivedId: (A) -> String,
    onChanged: (Context, List<T>) -> Unit = { _, _ -> },
) :
    PrefsListStore<T>(
        key = key,
        decode = { decodePartitioned(it).first },
        encode = { encodePartitioned(it, emptyList()) },
        onChanged = onChanged,
    ) {
    private var archivedCache: List<A>? = null

    /** 界面观察的历史归档只读列表（先 [load] 或 [archivedItems] 后有内容）。 */
    var archivedObserved by mutableStateOf<List<A>>(emptyList())
        private set

    final override fun loadLocked(raw: String?): List<T> {
        val (active, archived) = decodePartitioned(raw)
        cache = active
        archivedCache = archived
        publishBoth(active, archived, ++cacheVersion)
        return active
    }

    final override fun replaceLocked(text: String?, before: List<T>): ReplaceResult<T>? {
        val (after, archivedAfter) = decodePartitioned(text)
        val activeChanged = after != before
        val archivedBefore = archivedCache.orEmpty()
        val archivedChanged = archivedAfter != archivedBefore
        if (!activeChanged && !archivedChanged) return null
        if (activeChanged) cache = after
        if (archivedChanged) archivedCache = archivedAfter
        val version = ++cacheVersion
        if (activeChanged) {
            publishBoth(after, archivedCache.orEmpty(), version)
        } else {
            publishArchived(archivedAfter, version)
        }
        return ReplaceResult(if (activeChanged) after else before, activeChanged = activeChanged)
    }

    final override fun encodeForDisk(list: List<T>): String =
        encodePartitioned(list, archivedCache.orEmpty())

    final override fun clearCacheLocked() {
        super.clearCacheLocked()
        archivedCache = null
    }

    /** 只读返回本地存储的历史归档项列表。 */
    protected fun archivedItems(context: Context): List<A> =
        synchronized(lock) {
            load(context)
            archivedCache.orEmpty()
        }

    /** 删除一条本地历史归档项（不影响活跃列表与 [onChanged] 副作用）。 */
    protected fun deleteArchived(context: Context, id: String): Boolean =
        synchronized(lock) {
            val active = load(context)
            val before = archivedCache.orEmpty()
            val after = before.filterNot { archivedId(it) == id }
            if (after.size == before.size) return false
            archivedCache = after
            writeDiskLocked(context, active)
            publishArchived(after, ++cacheVersion)
            true
        }

    private fun publishArchived(archived: List<A>, version: Long) {
        postMain {
            synchronized(lock) {
                if (cacheVersion != version) return@postMain
                archivedObserved = archivedCache ?: archived
            }
        }
    }

    private fun publishBoth(active: List<T>, archived: List<A>, version: Long) {
        postMain {
            synchronized(lock) {
                if (cacheVersion != version) return@postMain
                assignObserved(cache ?: active)
                archivedObserved = archivedCache ?: archived
            }
        }
    }
}
