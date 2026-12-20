package com.dzshzx.zeta.core.schedule

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.migration.ArchivedScheduledTask

/** 定时任务清单（见 [PrefsListStore]）。活跃任务与历史归档项分流存放；界面、闹钟、手机工具只操作活跃任务，写盘时自动保留归档项。 */
internal object ScheduleStore :
    PrefsListStore<ScheduledTask>(
        Schedules.KEY,
        Schedules::decode,
        Schedules::encode,
        onChanged = { context, tasks -> ScheduleAlarms.sync(context, tasks) },
    ) {
    private var archivedCache: List<ArchivedScheduledTask>? = null

    /** 界面观察的历史归档定时任务只读列表（先 [load] 或 [archivedTasks] 后有内容）。 */
    var archivedObserved by mutableStateOf<List<ArchivedScheduledTask>>(emptyList())
        private set

    override fun onRawLoaded(raw: String?) {
        val archived = Schedules.decodeArchivedTasks(raw)
        archivedCache = archived
        publishArchived(archived)
    }

    override fun onRawReplaced(raw: String?): Boolean {
        val before = archivedCache.orEmpty()
        val after = Schedules.decodeArchivedTasks(raw)
        if (after == before) return false
        archivedCache = after
        publishArchived(after)
        return true
    }

    override fun encodeForDisk(list: List<ScheduledTask>): String =
        Schedules.encodeWithArchived(list, archivedCache.orEmpty())

    override fun onCacheInvalidated() {
        archivedCache = null
    }

    fun find(context: Context, id: String): ScheduledTask? =
        load(context).firstOrNull { it.id == id }

    /** 只读返回本地存储的历史归档定时任务列表。 */
    fun archivedTasks(context: Context): List<ArchivedScheduledTask> =
        synchronized(lock) {
            load(context)
            archivedCache.orEmpty()
        }

    /** 删除一条本地历史归档定时任务（不影响活跃任务与闹钟）。 */
    fun deleteArchivedTask(context: Context, id: String) {
        updateArchived(context) {
            val before = archivedCache.orEmpty()
            val after = before.filterNot { it.id == id }
            if (after.size == before.size) {
                false
            } else {
                archivedCache = after
                publishArchived(after)
                true
            }
        }
    }

    /** 只改一个活跃任务；它已经被删掉了就什么都不做。 */
    fun updateTask(context: Context, id: String, change: (ScheduledTask) -> ScheduledTask) {
        update(context) { list -> list.map { if (it.id == id) change(it) else it } }
    }

    private fun publishArchived(list: List<ArchivedScheduledTask>) {
        postMain { archivedObserved = synchronized(lock) { archivedCache } ?: list }
    }
}
