package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.BackgroundUsageView
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.contextNotes
import com.dzshzx.zeta.core.conv.ComposerSpeed
import com.dzshzx.zeta.core.effortChoices
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.core.totalsNotes
import com.dzshzx.zeta.core.turnHeader
import com.dzshzx.zeta.core.turnsTruncatedNote
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SheetSectionCard
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.toStableList
import java.util.concurrent.ConcurrentHashMap
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.LinearProgressIndicator
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
fun EffortChip(
    effort: String?,
    enabled: Boolean = true,
    allowed: List<String>,
    onChange: (String) -> Unit,
    modes: List<Pair<String, String>> = emptyList(),
    speed: ComposerSpeed = ComposerSpeed(),
    onSpeed: (String) -> Unit = {},
) {
    val lang = UiLanguage.current
    val levels = remember(allowed, lang) { effortChoices(allowed) }
    val choose by rememberUpdatedState(onChange)
    val setSpeed by rememberUpdatedState(onSpeed)
    val entries: StableList<MenuEntry> =
        remember(effort, levels, modes, speed, lang) {
            effortMenuEntries(
                    effort,
                    levels,
                    speed,
                    { setSpeed(it) },
                    modes,
                ) {
                    choose(it)
                }
                .toStableList()
        }
    if (entries.isEmpty()) return
    val mode = modes.firstOrNull { it.first == effort }
    val level = allowed.indexOfFirst { it == effort } + 1
    val faster = speed.fasterLabel
    val bolts =
        when {
            speed.active == ComposerSpeed.ULTRAFAST -> 2
            faster != null -> 1
            else -> 0
        }
    val icon =
        mode?.takeUnless { bolts == 2 }?.let { modeIcon(it.first) }
            ?: effortGauge(level, levels.size, bolts)
    val name = mode?.second ?: effortLabel(effort)
    BarMenuButton(
        description =
            when {
                name == null -> Strings.chatEffort()
                faster != null -> Strings.composerEffortDescriptionSpeed(name, faster)
                else -> Strings.composerEffortDescription(name)
            },
        entries = entries,
        enabled = enabled,
    ) {
        Icon(imageVector = icon, contentDescription = null)
    }
}

private fun modeIcon(value: String) =
    when (value) {
        "ultra" -> ZetaIcons.Ultra
        "persistent" -> ZetaIcons.Persistent
        else -> effortGauge(0, 1)
    }

internal fun effortMenuEntries(
    effort: String?,
    shownLevels: List<Pair<String, String>>,
    speed: ComposerSpeed = ComposerSpeed(),
    onSpeed: (String) -> Unit = {},
    modes: List<Pair<String, String>> = emptyList(),
    onPick: (String) -> Unit,
): List<MenuEntry> = buildList {
    fun choice(value: String, label: String, icon: ImageVector) =
        MenuItem(
            text = label,
            icon = icon,
            selected = value == effort,
            check = false,
            onClick = { onPick(value) },
        )
    if (shownLevels.isNotEmpty())
        add(
            MenuEntry(
                items =
                    shownLevels.mapIndexed { index, (v, label) ->
                        choice(v, label, effortGauge(index + 1, shownLevels.size))
                    },
            ),
        )
    if (modes.isNotEmpty())
        add(MenuEntry(items = modes.map { (v, label) -> choice(v, label, modeIcon(v)) }))
    if (speed.choices.isNotEmpty()) add(speedGroup(speed, onSpeed))
}

private fun speedGroup(speed: ComposerSpeed, onSpeed: (String) -> Unit): MenuEntry =
    MenuEntry(
        items =
            speed.choices.map { (value, label) ->
                MenuItem(
                    text = label,
                    icon = speedIcon(value),
                    selected = value == speed.active,
                    check = false,
                    onClick = { onSpeed(value) },
                )
            },
    )

private fun speedIcon(value: String): ImageVector =
    when (value) {
        ComposerSpeed.STANDARD -> ZetaIcons.SpeedOff
        ComposerSpeed.ULTRAFAST -> ZetaIcons.BoltDouble
        else -> ZetaIcons.SpeedOn
    }

private val EffortGaugeCache = ConcurrentHashMap<Long, ImageVector>()

/** 思考强度的刻度表：按格数、亮起的档位和闪电数量缓存。 */
fun effortGauge(level: Int, steps: Int, bolts: Int = 0): ImageVector {
    val count = steps.coerceAtLeast(1)
    val clamped = level.coerceIn(0, count)
    val key = (count.toLong() shl 33) or (clamped.toLong() shl 2) or bolts.toLong()
    return EffortGaugeCache.computeIfAbsent(key) { ZetaIcons.gauge(clamped, count, bolts) }
}

@Composable
private fun levelColor(level: ContextLevel): Color =
    statusColor(
        when (level) {
            ContextLevel.Critical -> StatusTone.Error
            ContextLevel.Warning -> StatusTone.Warning
            ContextLevel.Normal -> StatusTone.Success
        },
    )

@Composable
fun UsageButton(usage: UsageView, onClick: () -> Unit) {
    val percent = usage.fraction?.let { (it * 100).toInt() }
    BarButton(
        description =
            percent?.let { Strings.composerContextUsagePercent(it) }
                ?: usage.context
                    .takeIf { usage.contextKnown && it.isNotEmpty() }
                    ?.let { Strings.composerContextUsageTokens(it) }
                ?: Strings.composerContextUsage(),
        onClick = onClick,
    ) {
        ContextRing(usage.fraction)
    }
}

@Composable
private fun ContextRing(fraction: Float?) {
    val colors = MiuixTheme.colorScheme
    val ink = LocalContentColor.current
    Box(
        Modifier.size(IconButtonSize.Medium.icon).clearAndSetSemantics {},
        contentAlignment = Alignment.Center,
    ) {
        CircularProgressIndicator(
            progress = fraction ?: 0f,
            colors =
                ProgressIndicatorDefaults.progressIndicatorColors(
                    foregroundColor = if (fraction == null) Color.Transparent else ink,
                    backgroundColor =
                        colors.onBackground.copy(alpha = if (colors.isDark) 0.16f else 0.12f),
                ),
            strokeWidth = RING_STROKE,
            size = IconButtonSize.Medium.icon * ZetaIcons.ROUND_OUTER / 24f,
        )
    }
}

@Composable
fun UsageDialog(
    visible: Boolean,
    usage: UsageView?,
    canCompact: Boolean,
    onCompact: () -> Unit,
    onDismissRequest: () -> Unit,
    hostLoad: (@Composable () -> Unit)? = null,
    quota: (@Composable () -> Unit)? = null,
) {
    val shown = rememberRetained(usage) ?: UsageView()
    PageBottomSheet(
        show = visible,
        onDismissRequest = onDismissRequest,
        title = Strings.composerUsageTitle(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerCompact(),
                    enabled = canCompact && shown.contextKnown,
                    role = ButtonRole.Primary,
                    onClick = {
                        onDismissRequest()
                        onCompact()
                    },
                ),
            )
        },
    ) {
        hostLoad?.let { section ->
            SheetSectionCard(insideMargin = UsageCardPadding) { section() }
        }
        SheetSectionCard(insideMargin = UsageCardPadding) {
            quota?.invoke()
            ContextSection(shown)
        }
        if (shown.showTotals) {
            SheetSectionCard(insideMargin = UsageCardPadding) { TotalsSection(shown) }
        }
        if (shown.turns.isNotEmpty() || shown.background != null) {
            SheetSectionCard(insideMargin = UsageCardPadding) { TurnsSection(shown) }
        }
    }
}

@Composable
private fun TotalsSection(usage: UsageView) {
    UsageSectionHeader(
        Strings.composerTotals(),
        if (usage.turnCount == 0) null else Strings.composerTurnCount(usage.turnCount),
    )
    TotalsLines(usage)
    val notes = totalsNotes(usage)
    if (notes.isNotEmpty()) SmallNote(notes, Modifier.padding(top = 8.dp))
}

@Composable
private fun TotalsLines(usage: UsageView) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        StatLine(Strings.composerInput(), usage.input)
        if (usage.showCacheRead) {
            StatLine(Strings.composerCacheRead(), usage.cacheRead)
            if (usage.cacheHitRate.isNotEmpty()) {
                StatLine(Strings.composerCacheRate(), usage.cacheHitRate)
            }
        }
        if (usage.showCacheWrite) {
            StatLine(Strings.composerCacheWrite(), usage.cacheWrite)
        }
        StatLine(Strings.composerOutput(), usage.output)
        val thoughtTokens =
            usage.thoughtTokens.ifEmpty {
                usage.totalThoughtTokens.takeIf { it > 0L }?.let(::formatTokens).orEmpty()
            }
        if (thoughtTokens.isNotEmpty()) {
            StatLine(CoreStrings.exportThinking(), thoughtTokens)
        }
        StatLine(Strings.composerCost(), usage.cost.ifEmpty { "—" })
        if (usage.ttft.isNotEmpty()) {
            StatLine(Strings.composerTTFT(), usage.ttft)
        }
        if (usage.speed.isNotEmpty()) {
            StatLine(Strings.composerOutputSpeed(), usage.speed)
        }
    }
}

@Composable
private fun TurnsSection(usage: UsageView) {
    UsageSectionHeader(Strings.composerPerTurn(), null)
    val baseFootnote = MiuixTheme.textStyles.footnote1
    val detailStyle =
        remember(baseFootnote) {
            baseFootnote.copy(
                fontSize = 12.sp,
                lineHeight = 16.sp,
                fontFeatureSettings = "tnum",
            )
        }
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        usage.background?.let { bg -> BackgroundUsageRow(bg, detailStyle) }
        for (turn in usage.turns) {
            key(turn.n) { TurnRow(turn, detailStyle) }
        }
        val truncatedNote = turnsTruncatedNote(usage)
        if (truncatedNote.isNotEmpty()) {
            SmallNote(truncatedNote)
        }
    }
}

@Composable
private fun BackgroundUsageRow(bg: BackgroundUsageView, detailStyle: TextStyle) {
    val colors = MiuixTheme.colorScheme
    val thoughtPart =
        bg.thoughtTokens
            .takeIf { it > 0L }
            ?.let { "${CoreStrings.exportThinking()} ${formatTokens(it)}" }
    val detailLine = listOfNotNull(bg.detail.ifEmpty { null }, thoughtPart).joinToString(" · ")
    Column(modifier = Modifier.fillMaxWidth()) {
        StatLine(Strings.composerBackgroundUsage(), bg.cost.ifEmpty { "—" })
        if (detailLine.isNotEmpty()) {
            Text(
                text = detailLine,
                style = detailStyle,
                color = colors.onSurfaceVariantSummary,
            )
        }
    }
}

@Composable
private fun ContextSection(usage: UsageView) {
    UsageSectionHeader(Strings.composerContext(), usage.context.ifEmpty { null })
    val detail = contextNotes(usage)
    usage.fraction?.let { fraction ->
        UsageMeterBar(
            fraction = fraction,
            foregroundColor = levelColor(usage.level),
        )
        if (detail.isNotEmpty()) Spacer(Modifier.height(8.dp))
    }
    if (detail.isNotEmpty()) {
        SmallNote(detail.joinToString("\n"))
    }
}

internal val UsageSectionGap = 18.dp

private val UsageCardPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp)

@Composable
internal fun UsageMeterBar(
    fraction: Float,
    foregroundColor: Color,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val clamped = if (fraction.isFinite()) fraction.coerceIn(0f, 1f) else 0f
    LinearProgressIndicator(
        progress = { clamped },
        modifier =
            modifier.semantics { progressBarRangeInfo = ProgressBarRangeInfo(clamped, 0f..1f) },
        colors =
            ProgressIndicatorDefaults.progressIndicatorColors(
                foregroundColor = foregroundColor,
                backgroundColor =
                    colors.onBackground.copy(alpha = if (colors.isDark) 0.12f else 0.07f),
            ),
        height = 6.dp,
    )
}

@Composable
internal fun UsageSectionHeader(
    title: String,
    value: String?,
    valueColor: Color = MiuixTheme.colorScheme.onBackground,
) {
    val ink = MiuixTheme.colorScheme.onBackground
    Row(
        modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = title,
            style =
                MiuixTheme.textStyles.body2.copy(
                    fontSize = 14.sp,
                    fontWeight = ZetaFontWeight.SectionTitle,
                ),
            color = ink,
            modifier = Modifier.weight(1f).semantics { heading() },
        )
        if (value != null) {
            Text(
                text = value,
                style =
                    MiuixTheme.textStyles.body2.copy(
                        fontSize = 14.sp,
                        fontWeight = ZetaFontWeight.ItemTitle,
                        fontFeatureSettings = "tnum",
                    ),
                color = valueColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun TurnRow(turn: UsageTurnView, detailStyle: TextStyle) {
    val colors = MiuixTheme.colorScheme
    val thoughtPart =
        turn.thoughtTokens
            .takeIf { it > 0L }
            ?.let { "${CoreStrings.exportThinking()} ${formatTokens(it)}" }
    val detailLine = listOfNotNull(turn.detail.ifEmpty { null }, thoughtPart).joinToString(" · ")
    Column(modifier = Modifier.fillMaxWidth()) {
        StatLine(
            turnHeader(turn),
            turn.cost.ifEmpty { "—" },
        )
        if (detailLine.isNotEmpty()) {
            Text(
                text = detailLine,
                style = detailStyle,
                color = colors.onSurfaceVariantSummary,
            )
        }
        if (turn.cacheDrop.isNotEmpty()) {
            val sepIdx = turn.cacheDrop.indexOf(" · ")
            if (sepIdx > 0) {
                val warningColor = statusTextColor(StatusTone.Warning)
                Text(
                    text =
                        buildAnnotatedString {
                            withStyle(SpanStyle(color = warningColor)) {
                                append(turn.cacheDrop.substring(0, sepIdx))
                            }
                            append(turn.cacheDrop.substring(sepIdx))
                        },
                    style = detailStyle,
                    color = colors.onSurfaceVariantSummary,
                )
            } else {
                Text(
                    text = turn.cacheDrop,
                    style = detailStyle,
                    color = colors.onSurfaceVariantSummary,
                )
            }
        }
    }
}

private val RING_STROKE = 1.6.dp
