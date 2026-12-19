package com.dzshzx.zeta.phone.tools

import java.time.ZoneId

/**
 * `search_personal(source="orders")` 纯逻辑：融合本地全量通知归档 + 24h 通知历史 + 7 天短信，提取快递与外卖履约动态。
 *
 * 按小米 17 真机实证结论严格分层：
 * - 快递：强信号（快递/驿站/快递柜品牌词 + 强履约动作/取件码，滤营销）；
 * - 外卖：严格限定白名单包名（短信须显式外卖平台名）+ 强履约动词 + 营销黑名单（消除 80–100% 营销误报）。
 */
internal object OrderHints {
    const val DEFAULT_WINDOW_MS = 7L * PersonalQueries.DAY

    enum class Kind(val label: String) {
        Courier("快递"),
        Food("外卖"),
    }

    data class OrderHit(
        val kind: Kind,
        val time: Long,
        val source: String,
        val pickupCode: String?,
        val title: String?,
        val body: String,
    )

    val FOOD_DELIVERY_PACKAGES: Set<String> =
        setOf(
            "com.sankuai.meituan",
            "com.sankuai.meituan.takeoutnew",
            "me.ele",
            "com.jingdong.app.mall",
            "com.jd.jddj",
            "com.dada.mobile.android",
            "com.dianping.v1",
            "com.yaya.zone",
            "com.wudaokou.hippo",
            "com.sankuai.meituan.grocery",
            "com.kfc.android",
            "com.mcdonalds.gma.cn",
            "com.starbucks.cn",
            "com.lucky.luckyclient",
        )

    private val COURIER_PACKAGES: Set<String> =
        setOf(
            "com.cainiao.wireless",
            "com.sf.activity",
            "com.fcbox.hivebox",
            "com.jd.wl",
            "com.kuaidi100.android",
            "com.zhongtong.android",
            "com.yto.express",
            "com.sto.express",
            "com.yunda.android",
            "com.jtexpress.android",
            "com.chinapost.ems",
            "com.deppon.dpapp",
        )

    private val COURIER_BRAND =
        Regex(
            "菜鸟|顺丰|丰巢|中通|圆通|申通|韵达|极兔|京东快递|京东物流|EMS|中国邮政|邮政快递|德邦|跨越速运|" +
                "菜鸟驿站|妈妈驿站|兔喜|近邻宝|蜜罐|快递柜|驿站|快递|快件|包裹",
            RegexOption.IGNORE_CASE,
        )

    private val COURIER_ACTION =
        Regex(
            "取件码|提取码|凭码|开箱码|已到达|已到站|已存放|已存入|已放至|已放入|已签收|已代签|" +
                "派送中|正在派送|正在派件|派件中|即将派送|即将送达|已发货|已揽收|运单号|快递单号|请凭.*取件|及时取件",
        )

    private val FOOD_BRAND =
        Regex(
            "美团外卖|美团|饿了么|京东外卖|京东秒送|京东到家|达达快送|闪送|叮咚买菜|盒马|小象超市|肯德基|麦当劳|瑞幸|星巴克",
        )

    private val FOOD_FULFILLMENT =
        Regex(
            "商家已接单|已接单|正在备餐|备餐中|已出餐|制作完成|骑手已接单|骑手已取餐|骑手正在赶往|骑手正在配送|" +
                "正在配送|配送中|派送中|即将送达|预计.*送达|已送达|已送至|外卖已放|餐品已送达|取餐码|请凭.*取餐|订单已完成",
        )

    private val PROMO_BLACKLIST =
        Regex(
            "红包|优惠券|满减|神券|膨胀|代金券|秒杀|特惠|立减|免单|折扣|限时|领券|下单立享|会员日|" +
                "买一送一|猜你喜欢|精选推荐|每日福利|积分兑换|签到领|邀请好友|大促|补贴|折起|券已到账|到期提醒|" +
                "抽奖|好礼|福利|促销|直播|特价|狂欢|爆款|拼团|立省|囤券|抢购",
        )

    private val PICKUP_CODE =
        Regex(
            "(?:取件码|提取码|凭码|开箱码|取餐码)[为是：:\\s]*([A-Za-z0-9-]{3,14})",
        )

    fun extractPickupCode(text: String): String? =
        PICKUP_CODE.find(text)?.groupValues?.get(1)?.trim()?.takeIf { it.isNotEmpty() }

    /** 从一条通知判定是否属于快递或外卖履约记录；不满足强规则或命中营销黑名单返回 null。 */
    fun classifyNotice(
        notice: PersonalQueries.Notice,
        label: (String) -> String,
    ): OrderHit? {
        val title = notice.title?.trim().orEmpty()
        val body = notice.body?.trim().orEmpty()
        val full = listOf(title, body).filter { it.isNotEmpty() }.joinToString(" ")
        if (full.isBlank()) return null
        val (kind, pickupCode) =
            classifyText(pkg = notice.pkg, full = full, isSms = false) ?: return null
        return OrderHit(
            kind = kind,
            time = notice.time,
            source = label(notice.pkg),
            pickupCode = pickupCode,
            title = title.ifEmpty { null },
            body = body.ifEmpty { title },
        )
    }

    /** 从一条短信判定是否属于快递或外卖履约记录。 */
    fun classifySms(row: Row): OrderHit? {
        val body = row.text("body")?.trim().orEmpty()
        if (body.isBlank()) return null
        val time = row.long("date") ?: 0L
        val address = row.text("address")?.trim().orEmpty().ifEmpty { "短信" }
        val (kind, pickupCode) = classifyText(pkg = null, full = body, isSms = true) ?: return null
        return OrderHit(
            kind = kind,
            time = time,
            source = "短信($address)",
            pickupCode = pickupCode,
            title = null,
            body = body,
        )
    }

    internal fun classifyText(pkg: String?, full: String, isSms: Boolean): Pair<Kind, String?>? {
        val pickup = extractPickupCode(full)
        val hasPromo = PROMO_BLACKLIST.containsMatchIn(full)

        // 1. 强快递规则
        val courierPkg = pkg != null && pkg in COURIER_PACKAGES
        val courierSignal =
            (courierPkg || COURIER_BRAND.containsMatchIn(full)) &&
                (pickup != null || COURIER_ACTION.containsMatchIn(full))
        if (courierSignal && (!hasPromo || pickup != null)) {
            return Kind.Courier to pickup
        }

        // 2. 严外卖规则：必须白名单包名（短信须显式外卖品牌）+ 强履约动词 + 营销黑名单
        val foodOriginOk =
            if (isSms) FOOD_BRAND.containsMatchIn(full)
            else pkg != null && pkg in FOOD_DELIVERY_PACKAGES
        if (foodOriginOk && FOOD_FULFILLMENT.containsMatchIn(full) && !hasPromo) {
            return Kind.Food to pickup
        }
        return null
    }

    /** 融合通知与短信，去重、按时间窗与关键词过滤、按时间倒序排列。 */
    fun collect(
        notices: List<PersonalQueries.Notice>,
        smsRows: List<Row>,
        request: SearchRequest,
        label: (String) -> String,
    ): List<OrderHit> {
        val q = request.query?.trim()?.takeIf { it.isNotEmpty() }
        val start = request.start
        val end = request.end
        val raw = ArrayList<OrderHit>()
        for (n in notices) classifyNotice(n, label)?.let(raw::add)
        for (s in smsRows) classifySms(s)?.let(raw::add)
        return raw.filter { hit ->
                (start == null || hit.time >= start) &&
                    (end == null || hit.time < end) &&
                    (q == null ||
                        hit.kind.label.contains(q, ignoreCase = true) ||
                        hit.source.contains(q, ignoreCase = true) ||
                        hit.pickupCode?.contains(q, ignoreCase = true) == true ||
                        hit.title?.contains(q, ignoreCase = true) == true ||
                        hit.body.contains(q, ignoreCase = true))
            }
            .sortedByDescending { it.time }
            .distinctBy { Triple(it.kind, it.time / 1000L, it.body.take(40)) }
    }

    fun format(
        hits: List<OrderHit>,
        request: SearchRequest,
        zone: ZoneId,
        now: Long,
    ): String {
        val page = hits.drop(request.offset).take(request.limit)
        val more = hits.size > request.offset + request.limit
        val cap = PersonalQueries.itemCap(page.size)
        val lines = page.map { h ->
            buildString {
                append(PersonalQueries.formatTime(h.time, zone))
                append(" [").append(h.kind.label).append("] ")
                append(h.source)
                h.pickupCode?.let { append(" 取件/取餐码=").append(it) }
                append(": ")
                h.title
                    ?.takeIf { it != h.body }
                    ?.let {
                        append(PersonalQueries.clip(it, 120)).append(" — ")
                    }
                append(PersonalQueries.clip(h.body, cap))
            }
        }
        return PersonalQueries.assemble(
            PersonalQueries.header(
                PersonalSource.Orders,
                page.size,
                more,
                request,
                zone,
                now,
                "融合本地通知归档、通知历史与近 7 天短信中的快递与外卖动态，新的在前",
            ),
            lines,
            "没有符合条件的快递或外卖记录。",
        )
    }
}
