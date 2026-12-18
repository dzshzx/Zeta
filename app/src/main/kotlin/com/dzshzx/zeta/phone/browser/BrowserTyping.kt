package com.dzshzx.zeta.phone.browser

import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.SECRET_TYPED_MARK
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** 往网页里输入的结果怎么告诉 Claude：以页面最后留下的内容为准，不说“输入了”就算数。密码框里的字一律不写出来。 */
internal object BrowserTyping {
    fun target(value: JsonObject): String =
        (value["what"] as? JsonObject)
            ?.let { BrowserPage.element(it) }
            ?.let(BrowserPage::line)
            .orEmpty()

    /** 第一步（[BrowserScripts.typeStart]）就不行时的说明；行就是 null。 */
    fun problem(begun: JsonObject, text: String): String? {
        val what = target(begun)
        return when (val error = begun.str("error")) {
            null -> null
            "nofocus" -> "没有给 element，页面上也没有获得焦点的输入框"
            "noteditable" -> "$what 不能输入文字（复选框、按钮这类用 click；点开才有输入框的先 click）"
            "readonly" -> "$what 是只读或不可用的"
            "option" -> {
                val options =
                    (begun["options"] as? JsonArray)
                        ?.joinToString("、") { (it as? JsonPrimitive)?.content.orEmpty() }
                        .orEmpty()
                "$what 里没有叫“$text”的选项。可选：$options"
            }
            "format" -> "$what 不收“$text”：${format(begun)}"
            else -> "输入失败：$error"
        }
    }

    private fun format(begun: JsonObject): String {
        val like =
            when (begun.str("type")?.lowercase()) {
                "date" -> "日期要写成 2026-01-31 这样"
                "time" -> "时间要写成 09:30 这样"
                "datetime-local" -> "要写成 2026-01-31T09:30 这样"
                "month" -> "月份要写成 2026-01 这样"
                "week" -> "周要写成 2026-W05 这样"
                "color" -> "颜色要写成 #rrggbb"
                else -> "要写数字"
            }
        val range =
            listOfNotNull(
                begun.str("min")?.takeIf { it.isNotEmpty() }?.let { "最小 $it" },
                begun.str("max")?.takeIf { it.isNotEmpty() }?.let { "最大 $it" },
                begun.str("step")?.takeIf { it.isNotEmpty() }?.let { "步长 $it" },
            )
        return like + if (range.isEmpty()) "" else "（${range.joinToString("，")}）"
    }

    /** 换了办法还是没输进去时的说明；输进去了（哪怕页面改过格式）就是 null。 */
    fun rejected(typed: JsonObject, text: String): String? {
        if (typed.str("error") != null) return "输入到一半输入框没了（页面重画过），看看现在的样子再决定要不要重来"
        if (typed.bool("same") == true) return null
        val empty = (typed.int("length") ?: 0) == 0
        if (typed.bool("unchanged") != true && !(empty && text.isNotEmpty())) return null
        val now =
            when {
                empty -> "现在是空的"
                typed.bool("secret") == true -> "还是原来的内容"
                else -> "现在还是“${typed.str("value")}”"
            }
        return "没有输进去：${target(typed)} 不接受这次输入，$now"
    }

    /** 输好以后的说明。 */
    fun done(typed: JsonObject, text: String): List<String> {
        val secret = typed.bool("secret") == true
        val head =
            "在 ${target(typed)} 里输入了 ${text.length} 个字" + if (secret) "（$SECRET_TYPED_MARK）" else ""
        val changed = typed.bool("fixed") != true && typed.bool("same") != true
        return listOfNotNull(
            head,
            when {
                !changed -> null
                secret -> "页面改过内容，现在是 ${typed.int("length") ?: 0} 个字"
                else -> "页面把内容改成了“${typed.str("value")}”，核对一下对不对"
            },
        )
    }
}
