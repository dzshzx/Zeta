package com.dzshzx.zeta.core

/**
 * 侧栏会话列表的排序（中枢 `Settings.SessionSort`）：最新回答、发起时间分「今天 / 更早」，手动排序分「置顶 /
 * 对话」。先后和归不归「今天」都由中枢定（`hub/order.go`）， 推来的列表已经排好、每行带着 [SessionSummary.today]，这里只记选的是哪种。
 */
enum class SessionSort(
    /** 存进设置、写进备份的值。 */
    val key: String,
) {
    /** 最新回答（默认）：最后一次回答完的时刻。 */
    Replied("replied"),

    /** 发起时间。 */
    Created("created"),

    /** 手动排序：按核心记下的位置排，拖动改位置。 */
    Manual("manual");

    companion object {
        val Default = Replied

        /** 存着的值 [key] 对应的排法；没存过或不认识的是 [Default]。 */
        fun of(key: String?): SessionSort = entries.firstOrNull { it.key == key } ?: Default
    }
}
