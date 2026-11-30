package com.dzshzx.zeta.core

import com.dzshzx.zeta.ui.pane.exportedMarkdown
import java.io.File
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test

/**
 * 侧栏和图片读核心的单次方法（docs/core.md「存储与文件」）的结果：对着真的 `zeta-helper serve`（本机架构那份，装进临时 HOME），
 * 应用里那几个解析（[lookedUpSessions]、[exportedMarkdown]）读得出核心答的。
 */
class CoreMethodsTest {
    @get:Rule val dirRule = TestDir("zeta-core-methods")
    private val dir: File
        get() = dirRule.file

    private lateinit var serve: TestHelperServe

    @Before
    fun setUp() {
        serve = TestHelper.serve(dir)
    }

    @After
    fun cleanup() {
        serve.close()
    }

    private fun writeSession(id: String, text: String): File =
        File(dir, ".claude/projects/-w/$id.jsonl").apply {
            parentFile.mkdirs()
            writeText(
                """{"type":"user","cwd":"/w","message":{"content":"$text"}}""" +
                    "\n" +
                    """{"type":"user","message":{"content":[{"type":"text","text":"图"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}]}}""" +
                    "\n",
            )
        }

    private fun call(method: String, params: JsonObject) = checkNotNull(serve.call(method, params))

    @Test
    fun sidebarReadsWhatTheCoreAnswers() {
        val file = writeSession(A, "找一找苹果")
        call(
            "sessions.rename",
            buildJsonObject {
                put("session", A)
                put("title", "改过的名字")
            },
        )
        val found =
            lookedUpSessions(
                call(
                    "sessions.lookup",
                    buildJsonObject { put("sessions", jsonStrings(listOf(A, B))) },
                ),
                "host-1",
            )
        val summary = found!!.single()
        assertEquals(A, summary.id)
        assertEquals("改过的名字", summary.title)
        assertEquals("/w", summary.cwd)
        assertEquals("host-1", summary.backend)

        val exported =
            exportedMarkdown(call("sessions.export", buildJsonObject { put("session", A) }))!!
        assertEquals("改过的名字", exported.title)
        assertTrue(exported.markdown.contains("找一找苹果"))
        assertTrue(exported.fileName, exported.fileName.endsWith(".md"))

        val image =
            call(
                "sessions.image",
                buildJsonObject {
                    put("file", file.path)
                    put("ref", "1.1")
                },
            )
                as JsonObject
        assertEquals("aGk=", image.str("data"))
        assertNotNull(image.str("media_type"))
    }

    private companion object {
        const val A = "aaaaaaaa-0000-0000-0000-000000000001"
        const val B = "bbbbbbbb-0000-0000-0000-000000000002"
    }
}
