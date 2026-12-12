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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.contextNotes
import com.dzshzx.zeta.core.conv.ComposerSpeed
import com.dzshzx.zeta.core.effortChoices
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.totalsNotes
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.UsageBar
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.statusColor
import java.util.concurrent.ConcurrentHashMap
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 普通档位和特殊模式共同单选，速度与 Ultracode 独立。各组由中枢按模型能力提供。 */
@Composable
fun EffortChip(
    effort: String?,
    enabled: Boolean = true,
    allowed: List<String>,
    onChange: (String) -> Unit,
    modes: List<Pair<String, String>> = emptyList(),
    ultracode: Boolean? = null,
    onUltracode: (Boolean) -> Unit = {},
    speed: ComposerSpeed = ComposerSpeed(),
    onSpeed: (String) -> Unit = {},
) {
    val lang = UiLanguage.current
    val levels = remember(allowed, lang) { effortChoices(allowed) }
    val choose by rememberUpdatedState(onChange)
    val toggle by rememberUpdatedState(onUltracode)
    val setSpeed by rememberUpdatedState(onSpeed)
    val entries =
        remember(effort, levels, modes, ultracode, speed, lang) {
            effortMenuEntries(
                effort,
                levels,
                ultracode,
                { toggle(it) },
                speed,
                { setSpeed(it) },
                modes,
            ) {
                choose(it)
            }
        }
    if (entries.isEmpty()) return
    val mode = modes.firstOrNull { it.first == effort }
    val level = allowed.indexOfFirst { it == effort } + 1
    val faster = speed.fasterLabel
    val icon =
        mode?.let { modeIcon(it.first) }
            ?: effortGauge(level, levels.size, ultracode == true || faster != null)
    val name = mode?.second ?: effortLabel(effort)
    BarMenuButton(
        description =
            when {
                name == null -> Strings.chatEffort()
                ultracode == true -> Strings.composerEffortDescriptionUltracode(name)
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
    ultracode: Boolean? = null,
    onUltracode: (Boolean) -> Unit = {},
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
    if (ultracode != null) add(ultracodeGroup(ultracode, onUltracode))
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
        ComposerSpeed.STANDARD -> ZetaIcons.UltracodeOff
        ComposerSpeed.ULTRAFAST -> ZetaIcons.BoltDouble
        else -> ZetaIcons.UltracodeOn
    }

private fun ultracodeGroup(on: Boolean, onToggle: (Boolean) -> Unit): MenuEntry {
    val toggle =
        MenuItem(
            text = ULTRACODE,
            icon = if (on) ZetaIcons.UltracodeOn else ZetaIcons.UltracodeOff,
            stateDescription =
                if (on) Strings.composerUltracodeOn() else Strings.composerUltracodeOff(),
            onClick = { onToggle(!on) },
        )
    return MenuEntry(items = listOf(toggle))
}

/** Claude Code 的产品名，各语言都不翻译。 */
private const val ULTRACODE = "Ultracode"

private val EffortGaugeCache = ConcurrentHashMap<Long, ImageVector>()

/** 思考强度的刻度表（按格数、档位与 Ultracode 缓存）：[steps] 格刻度，亮 [level] 格（0 是不知道档位），[ultracode] 时压在闪电上。 */
fun effortGauge(level: Int, steps: Int, ultracode: Boolean = false): ImageVector {
    val count = steps.coerceAtLeast(1)
    val clamped = level.coerceIn(0, count)
    val key = (count.toLong() shl 32) or (clamped.toLong() shl 1) or (if (ultracode) 1L else 0L)
    return EffortGaugeCache.computeIfAbsent(key) { ZetaIcons.gauge(clamped, count, ultracode) }
}

/** 上下文用了多少的颜色，三档固定：够用是成功色，快满是警告色，马上要压缩或发不出去了是出错色。供用量弹窗里的进度条使用。 */
@Composable
private fun levelColor(level: ContextLevel): Color =
    statusColor(
        when (level) {
            ContextLevel.Critical -> StatusTone.Error
            ContextLevel.Warning -> StatusTone.Warning
            ContextLevel.Normal -> StatusTone.Success
        },
    )

/** 思考强度后面的用量按钮：单色上下文圆环，百分比在读屏说明和用量弹窗里。点开是用量弹窗（订阅额度、上下文、累计）。 上下文用量还不知道时是空环，照样点得开。 */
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

/**
 * 上下文圆环：Miuix 的定量圆环，画在底栏图标位（[IconButtonSize.Medium.icon]）正中，外径按 [ZetaIcons.ROUND_OUTER]
 * 折算，和思考强度的刻度表一样大、一样和按钮同心； 前景取底栏统一单色（[LocalContentColor]），轨道用半透明字色；[fraction] 不知道时只画轨道。
 */
@Composable
private fun ContextRing(fraction: Float?) {
    val colors = MiuixTheme.colorScheme
    val ink = LocalContentColor.current
    Box(Modifier.size(IconButtonSize.Medium.icon), contentAlignment = Alignment.Center) {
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

/** 用量统计：订阅额度（[quota]）、上下文占用、本对话累计、各轮明细，底部是一键压缩。 */
@Composable
fun UsageDialog(
    visible: Boolean,
    usage: UsageView,
    canCompact: Boolean,
    onCompact: () -> Unit,
    onDismissRequest: () -> Unit,
    quota: (@Composable () -> Unit)? = null,
) {
    PageBottomSheet(
        show = visible,
        onDismissRequest = onDismissRequest,
        title = Strings.composerUsageTitle(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerCompact(),
                    // 还没有上下文的数（一轮都没答完）时没有可压缩的
                    enabled = canCompact && usage.contextKnown,
                    role = ButtonRole.Primary,
                    onClick = {
                        onDismissRequest()
                        onCompact()
                    },
                ),
            )
        },
    ) {
        GlassSectionCard(insideMargin = UsageCardPadding) {
            // 额度段自己在下面留出和上下文一段的间距：它什么都不画（不显示额度）时不留空
            quota?.invoke()
            ContextSection(usage)
        }
        if (usage.showTotals) {
            GlassSectionCard(insideMargin = UsageCardPadding) { TotalsSection(usage) }
        }
        if (usage.turns.isNotEmpty()) {
            GlassSectionCard(insideMargin = UsageCardPadding) { TurnsSection(usage) }
        }
    }
}

/** 本对话累计：各类 token 和费用，有缺的注明。 */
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
        StatLine(Strings.composerCost(), usage.cost.ifEmpty { "—" })
    }
}

/** 各轮明细（中枢已按新在前排好并截断到最近 50 轮）。 */
@Composable
private fun TurnsSection(usage: UsageView) {
    UsageSectionHeader(Strings.composerPerTurn(), null)
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        for (turn in usage.turns) {
            key(turn.n) { TurnRow(turn) }
        }
    }
}

@Composable
private fun ContextSection(usage: UsageView) {
    UsageSectionHeader(Strings.composerContext(), usage.context.ifEmpty { null })
    val detail = contextNotes(usage)
    usage.fraction?.let { fraction ->
        val color = levelColor(usage.level)
        UsageBar(fraction, color)
        if (detail.isNotEmpty()) Spacer(Modifier.height(8.dp))
    }
    if (detail.isNotEmpty()) {
        SmallNote(detail.joinToString("\n"))
    }
}

/** 用量弹窗里各段之间的距离（额度、上下文、累计、各轮）。 */
internal val UsageSectionGap = 18.dp

/** 用量弹窗里分组卡片的内边距。 */
private val UsageCardPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp)

/** 用量弹窗里一段的标题行：左边标题，右边一个值（默认和标题同色，数字等宽）。 */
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
                MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, fontWeight = FontWeight.Medium),
            color = ink,
            modifier = Modifier.weight(1f),
        )
        if (value != null) {
            Text(
                text = value,
                style =
                    MiuixTheme.textStyles.body2.copy(
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        fontFeatureSettings = "tnum",
                    ),
                color = valueColor,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun TurnRow(turn: UsageTurnView) {
    val colors = MiuixTheme.colorScheme
    Column(modifier = Modifier.fillMaxWidth()) {
        StatLine(
            Strings.composerTurnNumber(turn.n.toString()) +
                if (turn.duration.isNotEmpty()) " · ${turn.duration}" else "",
            turn.cost.ifEmpty { "—" },
        )
        if (turn.detail.isNotEmpty()) {
            Text(
                text = turn.detail,
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 11.5.sp,
                        lineHeight = 16.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = colors.onSurfaceVariantSummary,
            )
        }
    }
}

/** 上下文圆环的线宽（见 [ContextRing]）。 */
private val RING_STROKE = 1.6.dp
