package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.i18n.Strings
import java.util.Locale

/** 一次或几次模型请求的 token 数（helper/usage/tokens.go 的 Tokens）；[total] 是核心给的四项之和。 */
@Immutable
data class TokenCounts(
    val input: Long = 0,
    val output: Long = 0,
    val cacheRead: Long = 0,
    val cacheWrite: Long = 0,
    val total: Long = 0,
) {
    /** 总 token 数：优先取非负四项之和与 [total] 中的较大值，避免构造或缺省 JSON 漏传 [total] 时误判为 0。 */
    fun effectiveTotal(): Long {
        val sum =
            input.coerceAtLeast(0) +
                output.coerceAtLeast(0) +
                cacheRead.coerceAtLeast(0) +
                cacheWrite.coerceAtLeast(0)
        return maxOf(total.coerceAtLeast(0), sum)
    }

    /** 缓存命中率（0..100，分母为输入、缓存读、缓存写之和，负数按 0 计）；未命中缓存读或分母为 0 时返回 null。 */
    fun cacheHitRate(): Double? {
        val uncached = input.coerceAtLeast(0)
        val read = cacheRead.coerceAtLeast(0)
        val write = cacheWrite.coerceAtLeast(0)
        val denom = uncached + read + write
        return if (read > 0 && denom > 0) read * 100.0 / denom else null
    }

    /** 格式化后的缓存命中率（如 "97.3%"）；无缓存读时返回 null。 */
    fun formatCacheHitRate(): String? =
        cacheHitRate()?.let { String.format(Locale.US, "%.1f%%", it) }
}

/**
 * 一轮（用户发一次、到 result 为止）的用量。[costUsd] 是按 API 标价折算的费用，算不出来时为 null；[costEstimated] 时它不是 Claude Code
 * 报的，是核心按 token 数和价目表估的：从会话记录恢复的含子代理；基线未知的实时一轮（接上的进程还一轮没跑完、/clear 之后）只有主对话的。
 */
@Immutable
data class TurnUsage(
    val tokens: TokenCounts,
    val costUsd: Double?,
    val durationMs: Long? = null,
    val costEstimated: Boolean = false,
)

enum class ContextLevel {
    Normal,
    Warning,
    Critical,
}

/** 界面要显示的一个对话的用量（conv.state 的 usage，helper/usage/snapshot.go 的 Usage）。各项都是核心算好的，这里照着显示。 */
@Immutable
data class ChatUsage(
    /** 主对话最近一次请求实测的上下文占用；还没有实测或刚压缩完时是 Claude Code 的估算（见 [contextEstimated]）。 */
    val contextTokens: Long? = null,
    val contextEstimated: Boolean = false,
    /** 上下文窗口。 */
    val contextWindow: Long? = null,
    /** 主对话实际用的模型（如 claude-opus-5-5）。 */
    val model: String? = null,
    val turns: List<TurnUsage> = emptyList(),
    val compactions: Int = 0,
    /** Claude Code 报告的、当前实际生效的思考强度。 */
    val appliedEffort: String? = null,
    /** 这个进程开没开自动压缩；还没问到是 null。 */
    val autoCompact: Boolean? = null,
    /** 自动压缩会在上下文到多少 token 时触发；关着或还不知道时是 null。 */
    val compactAt: Long? = null,
    /** 各轮 token 之和。 */
    val total: TokenCounts = TokenCounts(),
    /** 已知费用之和；一轮都算不出来时为 null。 */
    val totalCost: Double? = null,
    /** 有些轮次连估都估不出费用（模型不在价目表里）。 */
    val costPartial: Boolean = false,
    /** 有些轮次（从会话记录恢复的、接上后台进程后的第一轮）的费用是估的。 */
    val costEstimated: Boolean = false,
    /** 上下文占窗口的比例（0..1）；不知道时是 null。 */
    val fraction: Float? = null,
    /** 压缩点在窗口里的位置（0..1）；不知道压缩点时是 null。 */
    val compactFraction: Float? = null,
    /** 快满时提醒的档位。 */
    val level: ContextLevel = ContextLevel.Normal,
)

/** 各工具共用的标准思考强度档位（从低到高，含 Antigravity 的 xhigh 与 Codex 的 ultra）；null 表示不指定，沿用工具自己的设置。 */
val EffortLevels: List<Pair<String, String>>
    get() =
        listOf(
            "low" to Strings.coreEffortLow(),
            "medium" to Strings.coreEffortMedium(),
            "high" to Strings.coreEffortHigh(),
            "xhigh" to Strings.coreEffortXHigh(),
            "max" to Strings.coreEffortMax(),
            "ultra" to Strings.coreEffortUltra(),
        )

/** 指定工具 [harness] 的默认思考强度档位：工具描述下发了固定档位表时只列那些档位，否则回退标准 6 档。 */
fun defaultEffortLevels(harness: String): List<Pair<String, String>> {
    val caps = Harnesses.desc(harness).caps.effortLevels
    return if (caps.isEmpty()) EffortLevels else filterEffortLevels(caps)
}

/** 将档位值列表按顺序映射为「值 → 本地化显示名」选项，未收录的档位原样显示。 */
fun effortChoices(levels: List<String>): List<Pair<String, String>> = levels.map {
    it to (effortLabel(it) ?: it)
}

/** 按标准思考强度顺序筛出 [allowed] 包含的档位。 */
fun filterEffortLevels(allowed: List<String>): List<Pair<String, String>> = EffortLevels.filter {
    it.first in allowed
}

fun effortLabel(effort: String?): String? = effort?.let { value ->
    EffortLevels.firstOrNull { it.first == value }?.second ?: value
}

/** 1234 → 1.2K，26618 → 26.6K，123456 → 123K，1234567 → 1.23M。十万以内留一位小数，压缩前后差几百也看得出来。 */
fun formatTokens(value: Long): String {
    val v = value.coerceAtLeast(0)
    return when {
        v >= 999_500 -> trimZeros(String.format(Locale.US, "%.2f", v / 1_000_000.0)) + "M"
        v >= 99_950 -> trimZeros(String.format(Locale.US, "%.0f", v / 1_000.0)) + "K"
        v >= 1_000 -> trimZeros(String.format(Locale.US, "%.1f", v / 1_000.0)) + "K"
        else -> v.toString()
    }
}

private fun trimZeros(text: String): String =
    if (text.contains('.')) text.trimEnd('0').trimEnd('.') else text

/** 精确数，千位分隔。 */
fun formatExactTokens(value: Long): String = String.format(Locale.US, "%,d", value.coerceAtLeast(0))

fun formatCost(usd: Double): String =
    when {
        usd <= 0.0 -> "$0"
        usd < 1.0 -> "$" + String.format(Locale.US, "%.4f", usd)
        else -> "$" + String.format(Locale.US, "%.2f", usd)
    }

/** 本对话累计是否显示：有任意 token、轮次、费用，或存在未读取的更早历史时才展示。 */
internal fun shouldShowTotals(usage: ChatUsage, skippedHistory: Int): Boolean =
    usage.total.effectiveTotal() > 0 ||
        usage.turns.isNotEmpty() ||
        usage.totalCost != null ||
        skippedHistory > 0

/** 本对话累计底部脚注：仅在有未计费轮次或未载入更早历史时拼接短语。 */
internal fun totalsNotes(usage: ChatUsage, skippedHistory: Int): String = buildList {
    if (usage.costPartial) add(Strings.composerCostPartialNote())
    if (skippedHistory > 0) add(Strings.composerSkippedHistoryNote())
}
    .joinToString(" · ")

/** 上下文一节的状态与元信息行：常态实测不显示状态句，仅在非默认或告警状态提示；模型与思考、自动压缩与压缩次数各占一行。 */
internal fun contextNotes(
    usage: ChatUsage,
    modelLabel: String? = usage.model,
    supportsAutoCompact: Boolean = true,
): List<String> = buildList {
    contextStatusNote(usage, supportsAutoCompact)?.let(::add)
    val meta =
        listOfNotNull(
                modelLabel?.takeIf { it.isNotBlank() },
                effortLabel(usage.appliedEffort)?.let { Strings.composerEffortMeta(it) },
            )
            .joinToString(" · ")
    if (meta.isNotEmpty()) add(meta)
    val compactLine = contextCompactLine(usage, supportsAutoCompact)
    if (compactLine.isNotEmpty()) add(compactLine)
}

private fun contextStatusNote(usage: ChatUsage, supportsAutoCompact: Boolean): String? {
    val off = supportsAutoCompact && usage.autoCompact == false
    return when {
        usage.contextTokens == null -> Strings.composerContextEmpty()
        off && usage.level == ContextLevel.Critical -> Strings.composerContextFullNoAuto()
        off -> Strings.composerContextNoAuto()
        usage.level == ContextLevel.Critical -> Strings.composerContextFull()
        usage.contextEstimated -> Strings.composerContextEstimated()
        else -> null
    }
}

private fun contextCompactLine(usage: ChatUsage, supportsAutoCompact: Boolean): String {
    val compactAt = usage.compactAt
    val autoCompact =
        if (supportsAutoCompact && compactAt != null && usage.autoCompact != false) {
            usage.compactFraction?.let {
                Strings.composerCompactAtPercent(formatTokens(compactAt), (it * 100).toInt())
            } ?: Strings.composerCompactAt(formatTokens(compactAt))
        } else {
            null
        }
    val compactions =
        if (usage.compactions > 0) Strings.composerCompactions(usage.compactions) else null
    return listOfNotNull(autoCompact, compactions).joinToString(" · ")
}

/** 拼出单轮 token 明细；整轮为 0 时返回空串，按整场对话是否出现过缓存读写决定展示哪些分项。 */
internal fun formatTurnTokens(
    tokens: TokenCounts,
    showCacheRead: Boolean,
    showCacheWrite: Boolean,
): String {
    if (tokens.effectiveTotal() <= 0) return ""
    val parts = buildList {
        add(Strings.composerTurnInput(formatTokens(tokens.input)))
        if (showCacheRead) {
            val readText = formatTokens(tokens.cacheRead)
            val rate = tokens.formatCacheHitRate()
            add(
                if (rate != null) Strings.composerTurnCacheReadRate(readText, rate)
                else Strings.composerTurnCacheRead(readText),
            )
        }
        if (showCacheWrite) {
            add(Strings.composerTurnCacheWrite(formatTokens(tokens.cacheWrite)))
        }
        add(Strings.composerTurnOutput(formatTokens(tokens.output)))
    }
    return parts.joinToString(" · ")
}
