package com.dzshzx.zeta.phone.tools

import java.time.ZoneId
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class OrderHintsTest {
    private val zone: ZoneId = ZoneId.of("Asia/Shanghai")

    private fun smsRow(address: String, date: Long, body: String): Row =
        mapOf(
            "address" to JsonPrimitive(address) as JsonElement,
            "date" to JsonPrimitive(date) as JsonElement,
            "body" to JsonPrimitive(body) as JsonElement,
        )

    @Test
    fun courierStrongRulesAndPickupCodeExtraction() {
        val sms =
            smsRow(
                "10690000",
                1_700_000_000_000L,
                "【菜鸟驿站】您的顺丰包裹已到达北门菜鸟驿站，取件码：3-2-1048，请及时取件。",
            )
        val hit = OrderHints.classifySms(sms)
        assertNotNull(hit)
        assertEquals(OrderHints.Kind.Courier, hit!!.kind)
        assertEquals("3-2-1048", hit.pickupCode)

        val notice =
            PersonalQueries.Notice(
                pkg = "com.sf.activity",
                time = 1_700_000_100_000L,
                state = "archive",
                ongoing = false,
                title = "顺丰速运",
                body = "您的快件正在派送中，预计今天送达",
            )
        val noticeHit = OrderHints.classifyNotice(notice) { "顺丰" }
        assertNotNull(noticeHit)
        assertEquals(OrderHints.Kind.Courier, noticeHit!!.kind)
    }

    @Test
    fun foodDeliveryRequiresStrictWhitelistAndFulfillmentAndRejectsPromoNoise() {
        val promoFromMeituan =
            PersonalQueries.Notice(
                pkg = "com.sankuai.meituan.takeoutnew",
                time = 1_700_000_200_000L,
                state = "active",
                ongoing = false,
                title = "美团外卖神券到账",
                body = "限时满减红包 20 元，骑手正在配送附近爆款美食，立减优惠券别错过！",
            )
        assertNull("外卖营销必须被黑名单拦截", OrderHints.classifyNotice(promoFromMeituan) { "美团外卖" })

        val promoOnly =
            PersonalQueries.Notice(
                pkg = "me.ele",
                time = 1_700_000_300_000L,
                state = "history",
                ongoing = false,
                title = "饿了么每日福利",
                body = "领券下单立享满减折扣",
            )
        assertNull(OrderHints.classifyNotice(promoOnly) { "饿了么" })

        val randomAppFoodWords =
            PersonalQueries.Notice(
                pkg = "com.random.news.app",
                time = 1_700_000_400_000L,
                state = "active",
                ongoing = false,
                title = "新闻推送",
                body = "骑手已取餐正在配送，预计 10 分钟送达",
            )
        assertNull("非白名单包名不得误报为外卖", OrderHints.classifyNotice(randomAppFoodWords) { "新闻" })

        val realFood =
            PersonalQueries.Notice(
                pkg = "me.ele",
                time = 1_700_000_500_000L,
                state = "archive",
                ongoing = true,
                title = "饿了么订单动态",
                body = "骑手已取餐，正在配送中，预计 12:25 送达",
            )
        val hit = OrderHints.classifyNotice(realFood) { "饿了么" }
        assertNotNull(hit)
        assertEquals(OrderHints.Kind.Food, hit!!.kind)
    }

    @Test
    fun collectFusesArchiveNotificationsAndSmsAndFormats() {
        val req =
            SearchRequest(
                source = PersonalSource.Orders,
                query = null,
                start = 1_700_000_000_000L,
                end = null,
                id = null,
                limit = 20,
                offset = 0,
            )
        val notices =
            listOf(
                PersonalQueries.Notice(
                    pkg = "com.sankuai.meituan.takeoutnew",
                    time = 1_700_000_500_000L,
                    state = "archive",
                    ongoing = false,
                    title = "美团外卖",
                    body = "商家已接单，正在备餐中",
                ),
            )
        val sms =
            listOf(
                smsRow("10690000", 1_700_000_600_000L, "【丰巢】您的包裹已存放至丰巢快递柜，取件码 884210"),
            )
        val hits = OrderHints.collect(notices, sms, req) { "美团外卖" }
        assertEquals(2, hits.size)
        assertEquals(OrderHints.Kind.Courier, hits[0].kind)
        assertEquals("884210", hits[0].pickupCode)
        assertEquals(OrderHints.Kind.Food, hits[1].kind)

        val formatted = OrderHints.format(hits, req, zone, 1_700_000_700_000L)
        assertTrue(formatted.contains("[快递]"))
        assertTrue(formatted.contains("884210"))
        assertTrue(formatted.contains("[外卖]"))
    }
}
