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
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 时钟的新建闹钟、便签的整篇写入被 Zeta 自己的工具取代：app_tool 调到时拒绝，并指向该用的工具（clock、edit_note）。 真机上这两个应用装着、带工具清单；这里不装，走不给
 * app、按工具名认的那条路（[AppToolDefs.supersededBy] 的 null 包名）， 再按包名直接核对一遍。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AppToolRefusalTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun call(tool: String): JsonObject =
        AppTools.call(
            CallContext(app, Backends.LOCAL),
            "app_tool",
            buildJsonObject {
                put("tool", tool)
                put("arguments", buildJsonObject {})
            },
        )

    private fun text(result: JsonObject): String =
        ((result["content"] as JsonArray)[0] as JsonObject).str("text").orEmpty()

    @Test
    fun clockAlarmIsRefusedTowardsClock() {
        val result = call("deskclock_add_alarm")
        assertEquals(true, result.bool("isError"))
        assertTrue(
            text(result),
            text(result).startsWith("deskclock_add_alarm 不在这里用：use clock instead"),
        )
        assertTrue(
            AppToolDefs.supersededBy("com.android.deskclock", "deskclock_add_alarm")!!.startsWith(
                "use clock instead:",
            ),
        )
    }

    @Test
    fun noteWriteIsRefusedTowardsEditNote() {
        val result = call("note_write")
        assertEquals(true, result.bool("isError"))
        assertTrue(
            text(result),
            text(result).startsWith("note_write 不在这里用：use edit_note and search_personal instead"),
        )
        assertTrue(
            AppToolDefs.supersededBy("com.miui.notes", "note_write")!!.startsWith(
                "use edit_note and search_personal instead:",
            ),
        )
    }
}
