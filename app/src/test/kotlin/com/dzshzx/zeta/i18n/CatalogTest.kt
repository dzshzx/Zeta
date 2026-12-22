package com.dzshzx.zeta.i18n

import com.dzshzx.zeta.core.NoticeItem
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CatalogTest {
    private val test = Catalog("test")

    @After
    fun restore() {
        UiLanguage.current = UiLanguage.SOURCE
    }

    @Test
    fun saysInTheLanguageWithPluralsAndNamedArgs() {
        val args = { n: Int -> mapOf("count" to n, "host" to "work-pc") }
        assertEquals("work-pc 上选了 1 个文件", test.say("files", args(1), "zh-Hans"))
        assertEquals("1 file selected on work-pc", test.say("files", args(1), "en"))
        assertEquals("3 files selected on work-pc", test.say("files", args(3), "en"))
        UiLanguage.current = "en"
        assertEquals("2 files selected on work-pc", test.say("files", args(2)))
    }

    @Test
    fun fallsBackToTheSourceLanguage() {
        assertEquals("只有中文", test.say("onlyChinese", lang = "en"))
        assertEquals(
            "work-pc 上选了 2 个文件",
            test.say("files", mapOf("count" to 2, "host" to "work-pc"), "de"),
        )
        assertNull(test.sayOrNull("missing"))
        assertEquals("missing", test.say("missing"))
    }

    @Test
    fun quotesFollowIcu() {
        assertEquals("写成 {名字} 的是字面", test.say("quoted"))
        assertEquals("{name} is literal", test.say("quoted", lang = "en"))
    }

    @Test
    fun packagedCatalogsMatchEverySourceMessage() {
        val catalogs =
            mapOf(Strings.catalog to "src/main/locales", CoreStrings.catalog to "../helper/locales")
        for ((catalog, dir) in catalogs) {
            for (lang in UiLanguage.supported) {
                val file = File(dir, "$lang.json")
                val source = Json.parseToJsonElement(file.readText()).jsonObject
                val expected =
                    source
                        .filterKeys { !it.startsWith('@') }
                        .mapValues { it.value.jsonPrimitive.content }
                assertEquals(file.path, expected, catalog.messages(lang))
            }
        }
    }

    @Test
    fun generatedAccessorsReadThePackagedCatalogs() {
        assertEquals("语言", Strings.settingsLanguage())
        assertEquals("已停止", CoreStrings.noticeStopped())
        UiLanguage.current = "en"
        assertEquals("Language", Strings.settingsLanguage())
        assertEquals("Stopped", CoreStrings.noticeStopped())
        for (catalog in listOf(Strings.catalog, CoreStrings.catalog)) {
            for (lang in UiLanguage.supported) {
                assertTrue(lang, catalog.messages(lang).isNotEmpty())
            }
        }
    }

    /** 不带 Robolectric 时 android.icu 是空壳，出字用测试登记的 ICU4J（登记的先后见 [Icu4jMessageFormatter]）。 */
    @Test
    fun unitTestsFormatWithIcu4j() {
        assertTrue(MessageFormatter.current is Icu4jMessageFormatter)
    }

    @Test
    fun noticesWithACodeAreSaidInTheUiLanguage() {
        val stopped = NoticeItem("n-1", "已停止", error = false, code = "noticeStopped")
        assertEquals("已停止", stopped.said())
        UiLanguage.current = "en"
        assertEquals("Stopped", stopped.said())
        assertEquals("旧文字", NoticeItem("n-2", "旧文字", error = false, code = "noticeNew").said())
        assertEquals("Claude Code 的原文", NoticeItem("n-3", "Claude Code 的原文", error = true).said())
    }

    @Test
    fun coreMessagesAreSaidRecursively() {
        fun args(json: String) = Json.parseToJsonElement(json) as JsonObject
        val nested = args("""{"reason":{"code":"noticeStopped"}}""")
        assertEquals(
            "Couldn't start: Stopped",
            inEnglish { coreSaid("noticeStartFailed", nested, "x") },
        )
        val deeper =
            args("""{"reason":{"code":"noticeStartFailed","args":{"reason":"disk full"}}}""")
        assertEquals(
            "Couldn't start: Couldn't start: disk full",
            inEnglish { coreSaid("noticeStartFailed", deeper, "x") },
        )
        val list = args("""{"reason":[{"code":"turnDone"},{"code":"noticeStopped"}]}""")
        assertEquals(
            "Couldn't start: Done, Stopped",
            inEnglish { coreSaid("noticeStartFailed", list, "x") },
        )
        assertEquals("启动失败：已完成、已停止", coreSaid("noticeStartFailed", list, "x"))
        assertEquals(
            "Request failed, retrying (attempt 2)",
            inEnglish { coreSaid("statusRetrying", args("""{"attempt":2}"""), "x") },
        )
        val unknown = args("""{"reason":{"code":"noticeFromTheFuture"}}""")
        assertEquals("源语言文字", inEnglish { coreSaid("noticeStartFailed", unknown, "源语言文字") })
        assertEquals("原文", inEnglish { coreSaid("", null, "原文") })
        assertEquals("原文", inEnglish { CoreMsg("missing").said("原文") })
    }

    private fun <T> inEnglish(block: () -> T): T {
        UiLanguage.current = UiLanguage.ENGLISH
        try {
            return block()
        } finally {
            UiLanguage.current = UiLanguage.SOURCE
        }
    }

    @Test
    fun resolvesTheReadersLanguage() {
        val cases =
            mapOf(
                listOf("en-US") to "en",
                listOf("en-GB", "zh-CN") to "en",
                listOf("zh-CN") to "zh-Hans",
                listOf("zh-Hans-SG") to "zh-Hans",
                listOf("zh") to "zh-Hans",
                listOf("zh-TW", "en-US") to "en",
                listOf("zh-Hant-CN", "en") to "en",
                listOf("fr-FR", "en-US") to "en",
                listOf("fr-FR", "zh-HK") to "zh-Hans",
                emptyList<String>() to "zh-Hans",
            )
        for ((preferred, want) in cases) assertEquals(
            "$preferred",
            want,
            UiLanguage.resolve(preferred),
        )
    }

    @Test
    fun forAgentSaysTheSourceLanguageOnThisThreadOnly() {
        UiLanguage.current = UiLanguage.ENGLISH
        var other: String? = null
        val inside = UiLanguage.forAgent {
            val t = Thread { other = Strings.settingsLanguage() }
            t.start()
            t.join()
            UiLanguage.forAgent { Strings.settingsLanguage() } + Strings.settingsLanguage()
        }
        assertEquals("语言语言", inside)
        assertEquals("Language", other)
        assertEquals("Language", Strings.settingsLanguage())
        assertEquals(UiLanguage.ENGLISH, UiLanguage.current)
    }
}
