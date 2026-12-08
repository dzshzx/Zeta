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
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * view_media 看聊天图片，编号对不上任何一张时的报错：说清是哪个应用的图、该先用哪个来源查。 编号超出范围时不列目录（不用 root）就认定没有，
 * 和列了目录没找到报的是同一句（[ChatImages.view]）。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ChatImageMissingTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun view(kind: String, id: Long): JsonObject =
        PersonalTools.call(
            CallContext(app, Backends.LOCAL),
            "view_media",
            buildJsonObject {
                put("kind", kind)
                put("id", id)
            },
        )

    private fun text(result: JsonObject): String =
        ((result["content"] as JsonArray)[0] as JsonObject).str("text").orEmpty()

    @Test
    fun missingQqImageNamesTheSourceToSearch() {
        val result = view("qq", 0)
        assertEquals(true, result.bool("isError"))
        assertEquals("没有编号为 0 的 QQ 图片：先用 search_personal 查 qq_images", text(result))
    }

    @Test
    fun missingWechatImageNamesTheSourceToSearch() {
        val result = view("wechat", 1L shl 52)
        assertEquals(true, result.bool("isError"))
        assertEquals(
            "没有编号为 ${1L shl 52} 的微信图片：先用 search_personal 查 wechat_images",
            text(result),
        )
    }
}
