package com.dzshzx.zeta.core.notify

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.migration.ArchivedNotifyRule

internal object NotifyRuleStore :
    PrefsListStore<NotifyRule>(NotifyRules.KEY, NotifyRules::decode, NotifyRules::encode) {
    private var archivedCache: List<ArchivedNotifyRule>? = null

    /** 界面观察的历史归档通知规则只读列表（先 [load] 或 [archivedRules] 后有内容）。 */
    var archivedObserved by mutableStateOf<List<ArchivedNotifyRule>>(emptyList())
        private set

    override fun onRawLoaded(raw: String?) {
        val archived = NotifyRules.decodeArchivedRules(raw)
        archivedCache = archived
        publishArchived(archived)
    }

    override fun onRawReplaced(raw: String?): Boolean {
        val before = archivedCache.orEmpty()
        val after = NotifyRules.decodeArchivedRules(raw)
        if (after == before) return false
        archivedCache = after
        publishArchived(after)
        return true
    }

    override fun encodeForDisk(list: List<NotifyRule>): String =
        NotifyRules.encodeWithArchived(list, archivedCache.orEmpty())

    override fun onCacheInvalidated() {
        archivedCache = null
    }

    fun find(context: Context, id: String): NotifyRule? = load(context).firstOrNull { it.id == id }

    /** 只读返回本地存储的历史归档通知规则列表。 */
    fun archivedRules(context: Context): List<ArchivedNotifyRule> =
        synchronized(lock) {
            load(context)
            archivedCache.orEmpty()
        }

    /** 删除一条本地历史归档通知规则（不影响活跃规则）。 */
    fun deleteArchivedRule(context: Context, id: String) {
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

    /** 只改一条活跃规则；它已经被删掉了就什么都不做。 */
    fun updateRule(context: Context, id: String, change: (NotifyRule) -> NotifyRule) {
        update(context) { list -> list.map { if (it.id == id) change(it) else it } }
    }

    private fun publishArchived(list: List<ArchivedNotifyRule>) {
        postMain { archivedObserved = synchronized(lock) { archivedCache } ?: list }
    }
}
