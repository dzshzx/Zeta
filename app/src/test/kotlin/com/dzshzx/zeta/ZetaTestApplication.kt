package com.dzshzx.zeta

import android.app.Application
import androidx.core.content.FileProvider
import com.dzshzx.zeta.core.AgentService
import com.dzshzx.zeta.core.ScreenLock
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.i18n.UiLanguage

/**
 * 单元测试里的 Application（robolectric.properties 指定）。Robolectric 每个用例新建一个，这时清掉上一个用例登记的运行时，
 * `ZetaRuntime.get` 拿到的都是这个用例自己的；同时清空 [FileProvider] 按 authority 缓存的静态路径表，避免同进程后跑的用例拿新 `cacheDir`
 * 命中上一用例的旧目录。
 *
 * 界面语言固定成简体中文（源语言），不像 [ZetaApp] 那样跟 Android 的语言走：Robolectric 的系统语言是英语，跟着走的话界面上的字全是英文，
 * 测试照中文断言。要验语言跟随、切换的测试自己调 `AppLanguage.install`。
 */
class ZetaTestApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        clearFileProviderCache()
        ZetaRuntime.setForTest(null)
        AgentService.forgetState()
        ScreenLock.resetForTest()
        UiLanguage.current = UiLanguage.SOURCE
    }

    private fun clearFileProviderCache() {
        val field =
            FileProvider::class.java.getDeclaredField("sCache").apply { isAccessible = true }
        val cache = field.get(null) as MutableMap<*, *>
        synchronized(cache) { cache.clear() }
    }
}
