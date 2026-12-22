package com.dzshzx.zeta

import android.app.Application
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestTimers
import com.dzshzx.zeta.i18n.AppLanguage

/**
 * Zeta 的 Application：进程一起来先定下界面语言（[AppLanguage]），在任何界面、服务、通知出字之前。 测试版另外读一次设备测试调短的计时器（[TestTimers]）。
 */
open class ZetaApp : Application() {
    override fun onCreate() {
        super.onCreate()
        AppLanguage.install(this)
        com.dzshzx.zeta.core.PreviewFileCache.cleanOldAsync(this)
        if (BuildConfig.TEST_BUILD) TestTimers.load(Settings.of(this).stored)
    }
}
