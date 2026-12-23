package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.i18n.Strings
import java.util.Locale

enum class ContextLevel {
    Normal,
    Warning,
    Critical;

    companion object {
        fun of(raw: String): ContextLevel =
            when (raw) {
                "warning" -> Warning
                "critical" -> Critical
                else -> Normal
            }
    }
}

/** 用量弹窗各轮明细的单轮视图（中枢 `hub/mobile.TurnView`）：已按新在前排好并截断到最近 50 轮。 */
@Immutable
data class UsageTurnView(
    val n: Int = 0,
    val turnId: String = "",
    val inFlight: Boolean = false,
    val duration: String = "",
    val ttft: String = "",
    val speed: String = "",
    val cost: String = "",
    val detail: String = "",
    val thoughtTokens: Long = 0L,
    val cacheDrop: String = "",
)

/** 用量弹窗中不属于单一父轮的后台协同成员小计视图（中枢 `hub/mobile.BackgroundUsageView`）。 */
@Immutable
data class BackgroundUsageView(
    val cost: String = "",
    val detail: String = "",
    val thoughtTokens: Long = 0L,
)

/** 界面直接消费的对话用量视图（中枢 `hub/mobile.UsageView`）：数值与明细已由中枢按当前界面语言格式化好。 */
@Immutable
data class UsageView(
    val fraction: Float? = null,
    val level: ContextLevel = ContextLevel.Normal,
    val context: String = "",
    val contextKnown: Boolean = false,
    val contextEstimated: Boolean = false,
    val compactions: Int = 0,
    val model: String = "",
    val appliedEffort: String = "",
    val showTotals: Boolean = false,
    val showCacheRead: Boolean = false,
    val showCacheWrite: Boolean = false,
    val cacheHitRate: String = "",
    val input: String = "",
    val cacheRead: String = "",
    val cacheWrite: String = "",
    val output: String = "",
    val thoughtTokens: String = "",
    val totalThoughtTokens: Long = 0L,
    val cost: String = "",
    val ttft: String = "",
    val speed: String = "",
    val costPartial: Boolean = false,
    val earlier: Boolean = false,
    val turnCount: Int = 0,
    val turns: List<UsageTurnView> = emptyList(),
    val background: BackgroundUsageView? = null,
    val turnStats: Map<String, String> = emptyMap(),
)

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

internal fun totalsNotes(usage: UsageView): String = buildList {
    if (usage.costPartial) add(Strings.composerCostPartialNote())
    if (usage.earlier) add(Strings.composerSkippedHistoryNote())
}
    .joinToString(" · ")

internal fun turnHeader(turn: UsageTurnView): String = buildList {
    add(Strings.composerTurnNumber(turn.n.toString()))
    if (turn.inFlight) add(Strings.composerTurnInProgress())
    if (turn.duration.isNotEmpty()) add(turn.duration)
}
    .joinToString(" · ")

internal fun turnsTruncatedNote(usage: UsageView): String =
    if (usage.turnCount > usage.turns.size && usage.turns.isNotEmpty()) {
        Strings.composerTurnsTruncatedNote(usage.turns.size, usage.turnCount)
    } else {
        ""
    }

internal fun contextNotes(usage: UsageView): List<String> = buildList {
    contextStatusNote(usage)?.let(::add)
    val meta =
        listOfNotNull(
                usage.model.ifEmpty { null },
                usage.appliedEffort
                    .ifEmpty { null }
                    ?.let { eff ->
                        effortLabel(eff)?.let { Strings.composerEffortMeta(it) }
                    },
            )
            .joinToString(" · ")
    if (meta.isNotEmpty()) add(meta)
    val compactLine = contextCompactLine(usage)
    if (compactLine.isNotEmpty()) add(compactLine)
}

private fun contextStatusNote(usage: UsageView): String? =
    when {
        !usage.contextKnown -> Strings.composerContextEmpty()
        usage.level == ContextLevel.Critical -> Strings.composerContextFull()
        usage.contextEstimated -> Strings.composerContextEstimated()
        else -> null
    }

private fun contextCompactLine(usage: UsageView): String =
    if (usage.compactions > 0) Strings.composerCompactions(usage.compactions) else ""
