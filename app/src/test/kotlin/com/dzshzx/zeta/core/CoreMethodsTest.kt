package com.dzshzx.zeta.core

import com.dzshzx.zeta.ui.pane.exportedMarkdown
import java.io.File
import kotlinx.serialization.json.JsonArray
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
        File(dir, ".codex/sessions/2026/12/05/rollout-2026-12-05T01-00-00-$id.jsonl").apply {
            parentFile.mkdirs()
            writeText(
                """{"ordinal":1,"timestamp":"2026-12-05T01:00:00.000Z","type":"session_meta","payload":{"id":"$id","session_id":"$id","cwd":"/w","timestamp":"2026-12-05T01:00:00.000Z","cli_version":"0.174.0"}}""" +
                    "\n" +
                    """{"ordinal":2,"timestamp":"2026-12-05T01:00:01.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"$text"},{"type":"input_image","image_url":"data:image/png;base64,aGk="}]}}""" +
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
            call(
                "sessions.lookup",
                buildJsonObject { put("sessions", jsonStrings(listOf(A, B))) },
            )
                as JsonArray
        val summary = found.single() as JsonObject
        assertEquals(A, summary.str("id"))
        assertEquals("改过的名字", summary.str("title"))
        assertEquals("/w", summary.str("cwd"))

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
                    put("ref", "1.0")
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
