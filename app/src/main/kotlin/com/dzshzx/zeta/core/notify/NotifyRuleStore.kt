package com.dzshzx.zeta.core.notify

import android.content.Context
import com.dzshzx.zeta.core.ArchivedPrefsListStore
import com.dzshzx.zeta.core.migration.ArchivedNotifyRule

internal object NotifyRuleStore :
    ArchivedPrefsListStore<NotifyRule, ArchivedNotifyRule>(
        key = NotifyRules.KEY,
        decodePartitioned = NotifyRules::decodePartitioned,
        encodePartitioned = NotifyRules::encodeWithArchived,
        archivedId = ArchivedNotifyRule::id,
    ) {
    fun find(context: Context, id: String): NotifyRule? = load(context).firstOrNull { it.id == id }

    /** 只读返回本地存储的历史归档通知规则列表。 */
    fun archivedRules(context: Context): List<ArchivedNotifyRule> = archivedItems(context)

    /** 删除一条本地历史归档通知规则（不影响活跃规则）。 */
    fun deleteArchivedRule(context: Context, id: String) {
        deleteArchived(context, id)
    }

    /** 只改一条活跃规则；它已经被删掉了就什么都不做。 */
    fun updateRule(context: Context, id: String, change: (NotifyRule) -> NotifyRule) {
        update(context) { list -> list.map { if (it.id == id) change(it) else it } }
    }
}
