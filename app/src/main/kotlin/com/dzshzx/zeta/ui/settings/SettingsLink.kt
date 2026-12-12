package com.dzshzx.zeta.ui.settings

import android.content.Intent
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.BuildConfig

internal object SettingsLink {
    const val EXTRA = "com.dzshzx.zeta.extra.SETTINGS_PAGE"

    const val HOST_EXTRA = "com.dzshzx.zeta.extra.SETTINGS_HOST"

    /** 要打开的设置子页；主线程上读写，可观察。 */
    var pending by mutableStateOf<SettingsSubPage?>(null)

    /** 要打开的主机页（主机的编号，只有测试版会记）；主线程上读写，可观察。 */
    var pendingHost by mutableStateOf<String?>(null)

    fun accept(intent: Intent?, testBuild: Boolean = BuildConfig.TEST_BUILD) {
        if (testBuild) acceptHost(intent)
        val link = intent?.getStringExtra(EXTRA) ?: return
        intent.removeExtra(EXTRA)
        pending = page(link) ?: return
    }

    private fun acceptHost(intent: Intent?) {
        val host = intent?.getStringExtra(HOST_EXTRA) ?: return
        intent.removeExtra(HOST_EXTRA)
        if (host.isNotEmpty()) pendingHost = host
    }

    fun page(link: String): SettingsSubPage? =
        SettingsSubPage.entries.firstOrNull { it.link == link }
}
