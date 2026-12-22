package com.dzshzx.zeta.core.notify

import android.content.Context
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.ZetaRuntime

/** 通知触发规则清单，实例由 [ZetaRuntime] 持有，避免进程全局单例在多实例测试间串扰。 */
internal class NotifyRuleStore :
    PrefsListStore<NotifyRule>(
        key = NotifyRules.KEY,
        decode = NotifyRules::decode,
        encode = NotifyRules::encode,
    ) {
    fun find(context: Context, id: String): NotifyRule? = load(context).firstOrNull { it.id == id }

    /** 只改一条活跃规则；它已经被删掉了就什么都不做。 */
    fun updateRule(context: Context, id: String, change: (NotifyRule) -> NotifyRule) {
        update(context) { list -> list.map { if (it.id == id) change(it) else it } }
    }

    companion object {
        /** 进程已装配 [ZetaRuntime] 时复用其宿主实例；冷启动系统回调未装配时创建临时实例，不拉起 runtime 也不留全局状态。 */
        fun forContext(context: Context): NotifyRuleStore =
            ZetaRuntime.ifCreated()?.notifyRules ?: NotifyRuleStore()
    }
}
