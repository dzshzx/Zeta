package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubAccountsDecoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class QuotaTest {
    private fun obj(text: String): JsonObject = Json.parseToJsonElement(text).jsonObject

    private val hub =
        obj(
            """
        {"plan":"Max","unavailable":false,"login_ended":false,"blocked":true,"blocked_until":"45 分钟后重置",
         "windows":[
           {"label":"5 小时","percent":"31.5%","used":0.315,"severity":"normal","reset":"2 小时 5 分钟后重置"},
           {"label":"每周 · 全部模型","percent":"86%","used":0.86,"severity":"warning","reset":"周六 01:00 重置"},
           {"label":"每周 · Fable","percent":"78%","used":0.78,"severity":"critical","reset":""}],
         "extra":{"label":"额外用量（本月）","amount":"剩余 $37.66","used":0.25,"detail":"已用 $12.34 / $50.00"},
         "footnote":"3 分钟前更新","refreshing":true,
         "headline":{"label":"每周 · 全部模型","percent":"86%","used":0.86,"severity":"warning","reset":"周六 01:00 重置"}}
        """,
        )

    private fun decodeQuota(q: JsonObject?): QuotaView? =
        HubAccountsDecoder.decode(
                buildJsonObject {
                    put("loaded", true)
                    if (q != null) put("quota", q)
                },
            )
            .quota

    @Test
    fun resetCreditIsOptionalAndPreservesConfirmationKey() {
        assertNull(decodeQuota(hub)!!.resetCredit)
        val v =
            decodeQuota(
                obj(
                    """{"reset_credit":{"label":"剩余 2 张","action":"使用","title":"确认","confirm":"使用一张","key":"request","note":""}}""",
                ),
            )
        assertEquals(ResetCredit("剩余 2 张", "使用", "确认", "使用一张", "request", ""), v?.resetCredit)
    }

    @Test
    fun hubTextIsShownAsSent() {
        val v = decodeQuota(hub)!!
        assertEquals("Max", v.plan)
        assertTrue(v.blocked)
        assertEquals("45 分钟后重置", v.blockedUntil)
        assertEquals(listOf("5 小时", "每周 · 全部模型", "每周 · Fable"), v.windows.map { it.label })
        assertEquals(listOf("31.5%", "86%", "78%"), v.windows.map { it.percent })
        assertEquals(
            listOf(QuotaSeverity.Normal, QuotaSeverity.Warning, QuotaSeverity.Critical),
            v.windows.map { it.severity },
        )
        assertEquals(listOf("2 小时 5 分钟后重置", "周六 01:00 重置", ""), v.windows.map { it.reset })
        assertEquals(
            ExtraUsage(
                amount = "剩余 $37.66",
                used = 0.25,
                label = "额外用量（本月）",
                detail = "已用 $12.34 / $50.00",
            ),
            v.extra,
        )
        assertEquals("3 分钟前更新", v.footnote)
        assertTrue(v.refreshing)
        assertEquals(v.windows[1], v.headline)
        assertFalse(v.loginEnded)
    }

    @Test
    fun countsAndMissingQuotaHaveNoBar() {
        val v =
            decodeQuota(
                obj(
                    """{"windows":[{"label":"A","percent":"0 remaining","used":null},{"label":"B","percent":"Quota unavailable","used":null}]}""",
                ),
            )!!
        assertEquals(listOf("0 remaining", "Quota unavailable"), v.windows.map { it.percent })
        assertTrue(v.windows.all { it.used == null })
    }

    @Test
    fun missingOrMalformedQuotaIsNothing() {
        assertNull(decodeQuota(null))
        val v =
            decodeQuota(
                obj(
                    """{"plan":null,"footnote":null,"extra":{"label":"","amount":"   "},"windows":[null,{"percent":"3%"},{"label":"x","percent":"3%","used":0.03}]}""",
                ),
            )!!
        assertEquals("", v.plan)
        assertEquals(listOf("x"), v.windows.map { it.label })
        assertEquals(QuotaSeverity.Normal, v.windows.single().severity)
        assertNull(v.extra)
        assertNull(v.headline)
        assertEquals("", v.footnote)
    }
}
