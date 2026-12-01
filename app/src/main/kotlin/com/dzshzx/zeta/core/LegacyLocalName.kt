package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubCallRejected

/**
 * 把 v0.7.30 及更早版本存在 `zeta.xml` 的本机自定义名（键 [KEY]）迁进中枢。那些版本只在 Android 本机存这个名字、没有同步进中枢，
 * 现在本机自定义名只在中枢（`device.rename`）。用户都升到过 0.8.0 之后可以删掉这个对象和 [ConversationHub] 里调用它的地方。
 */
internal object LegacyLocalName {
    const val KEY = "localName"

    enum class Outcome {
        /** 没有要迁的旧名字。 */
        None,

        /** 写进了中枢。 */
        Moved,

        /** 中枢已经有名字（升级后用户又起过名），不覆盖。 */
        HubHasName,

        /** 中枢明确拒绝这个名字（过长、和别的设备重名），迁不了。 */
        Rejected,

        /** 中枢没答复（没起来、调用出错），旧键留着下次启动再试。 */
        Retry,
    }

    /**
     * 迁一次：[hubName] 是中枢里现在的本机自定义名，[rename] 经中枢改名。除 [Outcome.Retry] 外都删掉 [prefs] 里的旧键。阻塞，在后台线程调用。
     */
    fun migrate(prefs: PrefStore, hubName: String?, rename: (String) -> Result<Unit>): Outcome {
        if (!prefs.contains(KEY)) return Outcome.None
        val legacy = prefs.getString(KEY, null)?.trim().orEmpty()
        val outcome =
            when {
                legacy.isEmpty() -> Outcome.None
                !hubName.isNullOrBlank() -> Outcome.HubHasName
                else ->
                    rename(legacy)
                        .fold(
                            onSuccess = { Outcome.Moved },
                            onFailure = {
                                if (it is HubCallRejected) Outcome.Rejected else Outcome.Retry
                            },
                        )
            }
        if (outcome != Outcome.Retry) prefs.edit().remove(KEY).commit()
        return outcome
    }
}
