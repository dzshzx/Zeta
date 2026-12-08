package com.dzshzx.zeta.phone.tools

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.str
import java.time.ZoneId
import java.time.ZonedDateTime
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * search_personal 查到的照片、视频，view_media 按编号看：辅助进程交回的那一条和画面拼成结果（[PersonalTools.viewed]）， 照片的 AI
 * 索引（photo_content）不给 query 时的报错。读相册、取画面要 root，这里直接摆上辅助进程的回答；照片、路径都是编造的。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class MediaViewTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val zone: ZoneId = ZoneId.of("Asia/Shanghai")
    private val now = ZonedDateTime.of(2026, 11, 19, 10, 30, 0, 0, zone).toInstant().toEpochMilli()
    private val taken = ZonedDateTime.of(2026, 11, 18, 21, 5, 0, 0, zone).toInstant().toEpochMilli()

    private fun json(text: String): JsonObject = Json.parseToJsonElement(text).jsonObject

    /** 辅助进程查一条照片或视频的回答（列名同 PersonalQueries 的媒体查询）。 */
    private fun meta(vararg rows: String) =
        json(
            """{"ok":true,"columns":["_id","datetaken","date_added","width","height","_size","mime_type","relative_path","_display_name","duration"],
               "rows":[${rows.joinToString(",")}],"more":false}""",
        )

    private val photoRow =
        """[7,$taken,0,4000,3000,2500000,"image/jpeg","DCIM/Camera/","IMG_1.jpg",null]"""

    private val image =
        json(
            """{"ok":true,"width":1024,"height":768,"sourceWidth":4000,"sourceHeight":3000,"jpeg":"QUJD"}""",
        )

    private fun text(result: JsonObject): String =
        ((result["content"] as JsonArray)[0] as JsonObject).str("text").orEmpty()

    @Test
    fun photoByIdGivesOneLineAndTheImage() {
        val result =
            PersonalTools.viewed(
                7,
                PersonalTools.mediaRequest(7, false),
                meta(photoRow),
                image,
                zone,
                now,
            )
        assertEquals(
            "#7 2026-11-18 21:05 DCIM/Camera/IMG_1.jpg 4000x3000 2.4MB\n画面 1024x768（原图 4000x3000）",
            text(result),
        )
        val picture = (result["content"] as JsonArray)[1] as JsonObject
        assertEquals("image", picture.str("type"))
        assertEquals("image/jpeg", picture.str("mimeType"))
        assertEquals("QUJD", picture.str("data"))
        assertTrue(result["isError"] == null)
    }

    @Test
    fun videoLineCarriesItsDurationAndNoSourceSizeWhenUnknown() {
        val row = """[9,$taken,0,1920,1080,30000000,"video/mp4","DCIM/Camera/","VID_1.mp4",75000]"""
        val frame = json("""{"ok":true,"width":512,"height":288,"jpeg":"QUJD"}""")
        val result =
            PersonalTools.viewed(
                9,
                PersonalTools.mediaRequest(9, true),
                meta(row),
                frame,
                zone,
                now,
            )
        assertEquals(
            "#9 2026-11-18 21:05 DCIM/Camera/VID_1.mp4 1920x1080 28.6MB 1m15s\n画面 512x288",
            text(result),
        )
    }

    @Test
    fun missingIdAndFailedImageAreReported() {
        val missing =
            assertThrows(BadInput::class.java) {
                PersonalTools.viewed(
                    8,
                    PersonalTools.mediaRequest(8, false),
                    meta(),
                    image,
                    zone,
                    now,
                )
            }
        assertEquals("没有编号为 8 的照片：先用 search_personal 查", missing.message)
        val noVideo =
            assertThrows(BadInput::class.java) {
                PersonalTools.viewed(
                    8,
                    PersonalTools.mediaRequest(8, true),
                    meta(),
                    image,
                    zone,
                    now,
                )
            }
        assertEquals("没有编号为 8 的视频：先用 search_personal 查", noVideo.message)
        val noFrame =
            assertThrows(IllegalStateException::class.java) {
                PersonalTools.viewed(
                    7,
                    PersonalTools.mediaRequest(7, false),
                    meta(photoRow),
                    json("""{"ok":false,"error":"decode failed"}"""),
                    zone,
                    now,
                )
            }
        assertEquals("画面没取到：decode failed", noFrame.message)
    }

    /** photo_content 按图里的文字、标签、地点找，不给 query 时在读索引之前就报错，说清要给什么。 */
    @Test
    fun photoContentWithoutQueryAsksForOne() {
        val result =
            PersonalTools.call(
                CallContext(app, Backends.LOCAL),
                "search_personal",
                buildJsonObject { put("source", "photo_content") },
            )
        assertEquals(true, result.bool("isError"))
        assertEquals(PhotoContent.NEEDS_QUERY, text(result))
        assertTrue(text(result).startsWith("photo_content 要给 query："))
    }
}
