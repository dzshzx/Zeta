package com.dzshzx.zeta.core

/**
 * 侧栏会话列表的排序（中枢 `Settings.SessionSort`）：最新回答、发起时间按所选时间分「今天 / 更早」并从新到旧排；手动排序分「置顶 / 对话」两组，按核心记下的
 * [SessionSummary.rank] 从大到小排。记录文件的修改时刻 [SessionSummary.updated] 不用来排：工具结果一写它就变，会话会跟着跳。
 */
enum class SessionSort(
    /** 存进设置、写进备份的值。 */
    val key: String,
) {
    /** 最新回答（默认）：最后一次回答完的时刻。 */
    Replied("replied"),

    /** 发起时间。 */
    Created("created"),

    /** 手动排序：按 [SessionSummary.rank] 排，大的在上面。 */
    Manual("manual");

    /** 会话 [session] 在时间排法下的时刻（毫秒）。 */
    fun timeOf(session: SessionSummary): Long =
        when (this) {
            Replied -> session.replied
            Created,
            Manual -> session.created
        }

    /** 按当前排法排先后；值相同时按主机、会话号排，每次推来的列表顺序不同也排得一样（与 `hub.compareIn` 相同）。 */
    fun ordered(list: List<SessionSummary>): List<SessionSummary> =
        when (this) {
            Manual ->
                list.sortedWith(
                    compareByDescending(SessionSummary::rank)
                        .thenBy(SessionSummary::backend)
                        .thenBy(SessionSummary::id),
                )
            Replied,
            Created ->
                list.sortedWith(
                    compareByDescending(::timeOf)
                        .thenBy(SessionSummary::backend)
                        .thenBy(SessionSummary::id),
                )
        }

    companion object {
        val Default = Replied

        /** 存着的值 [key] 对应的排法；没存过或不认识的是 [Default]。 */
        fun of(key: String?): SessionSort = entries.firstOrNull { it.key == key } ?: Default
    }
}

private const val RankGap = 1000.0

/**
 * 在同一组 [group] 内把第 [fromIndex] 项移到 [toIndex] 后的乐观 `rank` 变更表（`(backend, id) -> rank`），与中枢
 * `hub.placeRanks` 口径一致：落到首位/末位比邻居大/小 1000，落到中间取上下邻居均值；若浮点数分不开则该组整体均匀重排。
 */
internal fun optimisticMovedRanks(
    group: List<SessionSummary>,
    fromIndex: Int,
    toIndex: Int,
): Map<Pair<String, String>, Double> {
    if (group.size < 2 || fromIndex !in group.indices || toIndex !in group.indices) {
        return emptyMap()
    }
    if (fromIndex == toIndex) return emptyMap()
    val moved = group.toMutableList()
    val item = moved.removeAt(fromIndex)
    moved.add(toIndex, item)
    val nextRank =
        when (toIndex) {
            0 -> moved[1].rank + RankGap
            moved.lastIndex -> moved[toIndex - 1].rank - RankGap
            else -> (moved[toIndex - 1].rank + moved[toIndex + 1].rank) / 2.0
        }
    val aboveOk = toIndex == 0 || nextRank < moved[toIndex - 1].rank
    val belowOk = toIndex == moved.lastIndex || nextRank > moved[toIndex + 1].rank
    if (aboveOk && belowOk) {
        return mapOf((item.backend to item.id) to nextRank)
    }
    val top = moved.maxOf { it.rank } + RankGap
    return buildMap(moved.size) {
        moved.forEachIndexed { index, s -> put(s.backend to s.id, top - index * RankGap) }
    }
}
