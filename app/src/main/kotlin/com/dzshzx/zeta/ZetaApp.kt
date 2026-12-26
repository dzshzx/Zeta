package com.dzshzx.zeta

import android.app.Application
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestTimers
import com.dzshzx.zeta.i18n.AppLanguage
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import java.io.File
import java.security.KeyStore
import kotlin.concurrent.thread

/**
 * Zeta 的 Application：进程一起来先定下界面语言（[AppLanguage]），在任何界面、服务、通知出字之前。 测试版另外读一次设备测试调短的计时器（[TestTimers]）。
 */
open class ZetaApp : Application() {
    override fun onCreate() {
        super.onCreate()
        AppLanguage.install(this)
        com.dzshzx.zeta.core.PrivilegedProcessLauncher.bindAppContext(this)
        com.dzshzx.zeta.core.PreviewFileCache.cleanOldAsync(this)
        cleanRetiredVoiceCredentialsAsync()
        if (BuildConfig.TEST_BUILD) TestTimers.load(Settings.of(this).stored)
    }

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        staticMarkdownDocumentCache.onTrimMemory(level)
    }

    /** 清理已下线云端语音输入模块在旧版本遗留的本地加密配置与 KeyStore 密钥，防止死密文滞留。 */
    private fun cleanRetiredVoiceCredentialsAsync() {
        val legacyDir = File(filesDir, "voice_input")
        thread(name = "zeta-legacy-clean", isDaemon = true) {
            if (legacyDir.exists()) {
                try {
                    legacyDir.deleteRecursively()
                } catch (_: Throwable) {}
            }
            try {
                val ks = KeyStore.getInstance("AndroidKeyStore")
                ks.load(null)
                if (ks.containsAlias(RETIRED_VOICE_KEY_ALIAS)) {
                    ks.deleteEntry(RETIRED_VOICE_KEY_ALIAS)
                }
            } catch (_: Throwable) {}
        }
    }

    private companion object {
        const val RETIRED_VOICE_KEY_ALIAS = "zeta-voice-input-aes"
    }
}
