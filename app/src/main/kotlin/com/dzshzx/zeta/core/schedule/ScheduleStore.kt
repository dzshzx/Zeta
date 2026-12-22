package com.dzshzx.zeta.core.schedule

import android.content.Context
import com.dzshzx.zeta.core.ArchivedPrefsListStore
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.migration.ArchivedScheduledTask

/**
 * 定时任务清单（见 [ArchivedPrefsListStore]）。活跃任务与历史归档项分流存放；界面、闹钟、手机工具只操作活跃任务，写盘时自动保留归档项。 实例由 [ZetaRuntime]
 * 持有，避免进程全局单例在多实例测试间串扰。
 */
internal class ScheduleStore :
    ArchivedPrefsListStore<ScheduledTask, ArchivedScheduledTask>(
        key = Schedules.KEY,
        decodePartitioned = Schedules::decodePartitioned,
        encodePartitioned = Schedules::encodeWithArchived,
        archivedId = ArchivedScheduledTask::id,
        onChanged = { context, tasks -> ScheduleAlarms.sync(context, tasks) },
    ) {
    fun find(context: Context, id: String): ScheduledTask? =
        load(context).firstOrNull { it.id == id }

    /** 只读返回本地存储的历史归档定时任务列表。 */
    fun archivedTasks(context: Context): List<ArchivedScheduledTask> = archivedItems(context)

    /** 删除一条本地历史归档定时任务（不影响活跃任务与闹钟）。 */
    fun deleteArchivedTask(context: Context, id: String) {
        deleteArchived(context, id)
    }

    /** 只改一个活跃任务；它已经被删掉了就什么都不做。 */
    fun updateTask(context: Context, id: String, change: (ScheduledTask) -> ScheduledTask) {
        update(context) { list -> list.map { if (it.id == id) change(it) else it } }
    }

    companion object {
        /** 进程已装配 [ZetaRuntime] 时复用其宿主实例；冷启动系统回调未装配时创建临时实例，不拉起 runtime 也不留全局状态。 */
        fun forContext(context: Context): ScheduleStore =
            ZetaRuntime.ifCreated()?.schedules ?: ScheduleStore()
    }
}
