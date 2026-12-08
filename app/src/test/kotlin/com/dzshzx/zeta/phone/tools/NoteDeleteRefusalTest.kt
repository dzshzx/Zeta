package com.dzshzx.zeta.phone.tools

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** edit_note 不删便签：工具定义里只有 create、update，调到 delete 时不碰便签，说明便签没有开放删除、要用户自己删。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class NoteDeleteRefusalTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun text(result: JsonObject): String =
        ((result["content"] as JsonArray)[0] as JsonObject).str("text").orEmpty()

    @Test
    fun deleteIsRefused() {
        val result =
            NoteTools.call(
                CallContext(app, Backends.LOCAL),
                "edit_note",
                buildJsonObject {
                    put("action", "delete")
                    put("note_id", 42)
                },
            )
        assertEquals(true, result.bool("isError"))
        assertEquals("action 是 create 或 update；便签没有开放删除，要删请用户在便签里自己删", text(result))
    }

    @Test
    fun definitionOffersNoDelete() {
        val action =
            NoteTools.tools
                .single()
                .definition["inputSchema"]!!
                .jsonObject["properties"]!!
                .jsonObject["action"]!!
                .jsonObject["enum"]!!
                .jsonArray
                .map { it.jsonPrimitive.content }
        assertEquals(listOf("create", "update"), action)
        assertTrue(
            NoteTools.tools
                .single()
                .definition
                .str("description")!!
                .contains("Notes cannot be deleted"),
        )
    }
}
