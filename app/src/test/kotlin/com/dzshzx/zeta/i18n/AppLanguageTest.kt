package com.dzshzx.zeta.i18n

import android.app.Application
import android.app.LocaleManager
import android.content.res.Configuration
import android.os.LocaleList
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 界面语言照 Android 的应用语言走（[AppLanguage]）：没单独设时跟随系统语言（不是中英文时用简体中文），设置里选了就用选的；语言变了时触发
 * [AppLanguage.onLanguageChanged] 通知共用中枢。Robolectric 的系统语言是 en-US；测试的 Application 把界面语言固定成简体中文，这里自己
 * install。也核对 android.icu 和单元测试用的 ICU4J 出的字一样。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AppLanguageTest {
    private val app: Application = ApplicationProvider.getApplicationContext()

    @After
    fun cleanup() {
        AppLanguage.onLanguageChanged = {}
        UiLanguage.current = UiLanguage.SOURCE
    }

    @Test
    fun followsTheSystemUntilAChoiceIsMade() {
        AppLanguage.install(app)
        assertEquals("en", UiLanguage.current)
        assertNull(AppLanguage.choice(app))

        AppLanguage.choose(app, "zh-Hans")
        assertEquals("zh-Hans", UiLanguage.current)
        assertEquals("zh-Hans", AppLanguage.choice(app))
        assertEquals(
            "zh-Hans",
            app.getSystemService(LocaleManager::class.java).applicationLocales.toLanguageTags(),
        )

        AppLanguage.choose(app, null)
        assertEquals("en", UiLanguage.current)
        assertNull(AppLanguage.choice(app))
    }

    @Test
    fun picksUpChangesMadeInSystemSettings() {
        AppLanguage.install(app)
        app.getSystemService(LocaleManager::class.java).applicationLocales =
            LocaleList.forLanguageTags("zh-CN")
        assertEquals("en", UiLanguage.current)
        app.onConfigurationChanged(Configuration(app.resources.configuration))
        assertEquals("zh-Hans", UiLanguage.current)
        assertEquals("zh-Hans", AppLanguage.choice(app))
    }

    @Test
    @Config(qualifiers = "fr-rFR")
    fun otherSystemLanguagesGetSimplifiedChinese() {
        AppLanguage.install(app)
        assertEquals("zh-Hans", UiLanguage.current)
    }

    @Test
    fun changingTheLanguageNotifiesHubHook() {
        val reported = java.util.concurrent.LinkedBlockingQueue<String>()
        AppLanguage.onLanguageChanged = { reported.put(it) }
        AppLanguage.choose(app, "en")
        assertEquals("en", reported.poll(5, java.util.concurrent.TimeUnit.SECONDS))
        AppLanguage.choose(app, "zh-Hans")
        assertEquals("zh-Hans", reported.poll(5, java.util.concurrent.TimeUnit.SECONDS))
    }

    @Test
    fun androidIcuAndIcu4jSayTheSame() {
        val android = IcuMessageFormatter()
        val icu4j = Icu4jMessageFormatter()
        var compared = 0
        for (catalog in listOf(Strings.catalog, CoreStrings.catalog, Catalog("test"))) {
            for (lang in UiLanguage.supported) {
                for ((key, pattern) in catalog.messages(lang)) {
                    val names = com.ibm.icu.text.MessageFormat(pattern).argumentNames
                    for (n in listOf(1, 3)) {
                        val args = names.associateWith { n }
                        val want = runCatching { icu4j.format(pattern, lang, args) }.getOrNull()
                        assertEquals(
                            "$lang $key",
                            want,
                            runCatching { android.format(pattern, lang, args) }.getOrNull(),
                        )
                        if (want != null) compared++
                    }
                }
            }
        }
        assertTrue(compared > 0)
    }
}
