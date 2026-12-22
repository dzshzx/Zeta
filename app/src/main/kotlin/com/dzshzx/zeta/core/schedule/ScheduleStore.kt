package com.dzshzx.zeta.core.schedule

import android.content.Context
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.ZetaRuntime

/** 定时任务清单（见 [PrefsListStore]），实例由 [ZetaRuntime] 持有，避免进程全局单例在多实例测试间串扰。 */
internal class ScheduleStore :
    PrefsListStore<ScheduledTask>(
        key = Schedules.KEY,
        decode = Schedules::decode,
        encode = Schedules::encode,
        onChanged = { context, tasks -> ScheduleAlarms.sync(context, tasks) },
    ) {
    fun find(context: Context, id: String): ScheduledTask? =
        load(context).firstOrNull { it.id == id }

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
