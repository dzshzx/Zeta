package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/*
 * 小米超级岛（焦点通知）的参数：通知的 extras 里放 [FocusParam.EXTRA]（JSON）、[FocusParam.PICS]（图标）、
 * [FocusParam.ACTIONS]（按钮），HyperOS 照它画岛和通知栏里的焦点卡片。小米只给申请过权限的应用画，Zeta 的 LSPosed 模块在系统界面里
 * 放行本包（xposed/FocusAuthHook.kt）；模块没启用时系统不认这几项，退回普通通知、不上岛。字段照 HyperOS 3、4 的焦点通知协议（param_v2）。
 *
 * 全应用只在前台服务那唯一一条通知上挂焦点参数（见 AgentService 与 TurnAlerts）：
 * 回答进行中（[of]，接管、暂停时岛自己展开）和等你确认或回答（[waiting]，首次提醒时岛自己展开并带回答按钮）。
 * 对话全部结束后发一条普通完成通知，不上超级岛。这里是不碰 Android 的部分。
 */

/** 岛和焦点卡片上显示什么。大岛左边是图标加 [short]（“待确认”“思考中”这类短词），右边是 [right]（等的是什么、或当前步骤）； [float] 时岛自己展开。 */
internal data class IslandContent(
    val title: String,
    val text: String,
    val short: String,
    val right: String,
    val replies: List<String> = emptyList(),
    val progress: TodoProgress? = null,
    val float: Boolean = false,
)

internal object FocusParam {
    const val EXTRA = "miui.focus.param"
    const val PICS = "miui.focus.pics"
    const val ACTIONS = "miui.focus.actions"

    /** 应用图标（圆形、彩色）在 [PICS] 里的键：焦点卡片左边、大岛小岛、息屏都用它，和小爱一样。 */
    const val PIC_APP = "miui.focus.pic_app_icon"

    /** 进度条填充色：HyperOS 焦点通知插件（TemplateFactoryV3）校验 progressInfo 时要求 colorProgress 非空，否则整张卡片放弃渲染。 */
    const val COLOR_PROGRESS = "#0D84FF"
    const val COLOR_PROGRESS_DARK = "#3B9EFF"

    /** 第 [index] 个回答按钮在 [ACTIONS] 里的键。 */
    fun actionKey(index: Int) = "miui.focus.action_reply$index"

    /** 大岛右边那句截到几个字（再接省略号），再长岛放不下。 */
    const val ISLAND_CHARS = 11

    /** 回答进行中：接管、暂停这类停下来等用户的步骤岛自己展开。 */
    fun of(live: LiveStatus, text: String = live.text) =
        IslandContent(
            title = live.title,
            text = text,
            short = live.short,
            right = live.text,
            progress = live.progress,
            float = live.kind.needsUser,
        )

    /**
     * 等用户确认或回答：标题是对话标题，[text] 是“需要你确认：…”这类一句，[short]、[right] 是大岛左右两边。 [silent] 为 false
     * 时岛自己展开；不设超时，直到用户回应或离开再收起。
     */
    fun waiting(
        title: String,
        text: String,
        short: String,
        right: String,
        replies: List<String>,
        silent: Boolean,
    ) =
        IslandContent(
            title = title,
            text = text,
            short = short,
            right = right,
            replies = replies,
            float = !silent,
        )

    /** [content] 的焦点参数 JSON，放进 [EXTRA]；按钮的键是 [actionKey]，顺序同 [IslandContent.replies]。 */
    fun build(content: IslandContent): String {
        val param = buildJsonObject {
            putJsonObject("param_v2") {
                put("protocol", 1)
                put("business", "zeta")
                put("updatable", true)
                put("ticker", content.text)
                put("enableFloat", content.float)
                put("islandFirstFloat", content.float)
                put("isShowNotification", true)
                put("aodTitle", content.short)
                put("aodPic", PIC_APP)
                put("outEffectSrc", "outer_glow")
                putJsonObject("iconTextInfo") {
                    put("title", content.title)
                    put("colorTitle", "#000000")
                    put("colorTitleDark", "#FFFFFF")
                    put("content", content.text)
                    putJsonObject("animIconInfo") {
                        put("type", 0)
                        put("src", PIC_APP)
                    }
                }
                content.progress?.let { p ->
                    putJsonObject("progressInfo") {
                        put("progress", (p.done * 100 / p.total).coerceIn(0, 100))
                        put("colorProgress", COLOR_PROGRESS)
                        put("colorProgressDark", COLOR_PROGRESS_DARK)
                    }
                }
                if (content.replies.isNotEmpty()) {
                    put(
                        "textButton",
                        buildJsonArray {
                            content.replies.forEachIndexed { i, label ->
                                add(
                                    buildJsonObject {
                                        put("type", 1)
                                        put("actionTitle", label)
                                        put("action", actionKey(i))
                                    },
                                )
                            }
                        },
                    )
                }
                put("param_island", island(content))
            }
        }
        return param.toString()
    }

    /** 岛（照小爱）：小岛只有应用图标；大岛左边应用图标加短词，右边是截短的 [IslandContent.right]。 */
    private fun island(content: IslandContent): JsonObject = buildJsonObject {
        put("islandProperty", 1)
        put("islandPriority", 2)
        putJsonObject("bigIslandArea") {
            putJsonObject("imageTextInfoLeft") {
                put("type", 1)
                putJsonObject("picInfo") {
                    put("type", 1)
                    put("pic", PIC_APP)
                }
                putJsonObject("textInfo") { put("title", content.short) }
            }
            putJsonObject("imageTextInfoRight") {
                put("type", 2)
                putJsonObject("textInfo") { put("title", content.right.clipLine(ISLAND_CHARS)) }
            }
        }
        putJsonObject("smallIslandArea") {
            putJsonObject("picInfo") {
                put("type", 1)
                put("pic", PIC_APP)
            }
        }
    }
}
