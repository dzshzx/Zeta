package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.Stable
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.breathing
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.pingPong
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import com.dzshzx.zeta.ui.components.sweeping
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleClip
import top.yukonga.miuix.kmp.theme.MiuixTheme

class WorkInk(
    val border: Color,
    val muted: Color,
    val subtle: Color,
    val icon: Color,
    val title: Color,
    val active: Color,
    val sweep: Color,
    val rail: Color,
    val chevron: Color,
)

@Composable
fun rememberWorkInk(): WorkInk {
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    val ink = colors.onBackground
    return remember(ink, dark) {
        WorkInk(
            border = ink.copy(alpha = if (dark) 0.10f else 0.065f),
            muted = ink.copy(alpha = if (dark) 0.56f else 0.52f),
            subtle = ink.copy(alpha = if (dark) 0.40f else 0.38f),
            icon = ink.copy(alpha = if (dark) 0.46f else 0.40f),
            title = ink.copy(alpha = if (dark) 0.88f else 0.84f),
            active = ink.copy(alpha = if (dark) 0.72f else 0.68f),
            sweep = ink,
            rail = ink.copy(alpha = if (dark) 0.12f else 0.085f),
            chevron = ink.copy(alpha = if (dark) 0.34f else 0.30f),
        )
    }
}

internal val StepHaloRadius = 9.dp
internal val StepRailWidth = 1.dp
private val BulletSize = 5.dp
private val BulletGap = 8.dp

/** 步骤一级标题行的图标槽宽（图标居中）和它到文字的距离；合并组子项的小圆点槽宽由 [NestedBulletGutter] 定。 */
internal val StepGutter = 18.dp
internal val StepGutterGap = 8.dp
internal val NestedBulletGutter = BulletSize + BulletGap

/** 时间轴竖线在图标处的上下断口半径：从 [StepHaloRadius] 推导，有光晕时多留一圈空隙。 */
internal fun stepRailGap(halo: Boolean): Dp = StepHaloRadius + if (halo) 2.5.dp else 1.25.dp

private val CardTextPad = 6.dp
private val StepTopPad = 13.dp
private val StepBottomPad = 7.dp
private val StepTitleLine = 18.sp

/** 步骤一级标题行首行文字的高度连同上下留白：图标、竖线断开处都对着它的中线，下面还有小字时不跟着往下挪。 */
@Composable
internal fun stepLineHeight(): Dp =
    with(LocalDensity.current) { StepTitleLine.toDp() } + StepTopPad * 2

enum class FoldHeaderLevel(
    internal val minHeight: Dp,
    internal val clickableMinHeight: Dp,
    internal val inset: Dp,
    internal val bodyBottom: Dp,
    internal val chevron: Dp,
) {
    Card(42.dp, 48.dp, 14.dp, 10.dp, 17.dp),

    /** Step 级全员与 [stepLineHeight]（44dp）统一等高，保证时间轴竖线断口中线对可点与不可点步骤均不漂移。 */
    Step(44.dp, 44.dp, 0.dp, 8.dp, 13.dp),
}

/**
 * 一个可折叠块：[header] 是同一 [level] 的 [FoldHeaderRow]（外面可以再套长按菜单），[open] 时下面用折叠动画展开 [content]。
 * 展开的内容和标题行同宽：左缘对着行首图标的左缘（[bodyStart] 可改成对齐标题文字），右缘对着行尾箭头的右缘，上下留白也在这里定；调用处只给内容，不写缩进。 [content]
 * 里的几块之间隔 8。
 */
@Composable
fun FoldBlock(
    open: Boolean,
    header: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    level: FoldHeaderLevel = FoldHeaderLevel.Step,
    bodyStart: Dp = level.inset,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(modifier = modifier.fillMaxWidth()) {
        header()
        AnimatedVisibility(visible = open, enter = FoldEnter, exit = FoldExit) {
            Column(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(start = bodyStart, end = level.inset, bottom = level.bodyBottom),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                content = content,
            )
        }
    }
}

/**
 * 可折叠块的标题行：15dp 图标、标题（[active] 时有一道高光扫过）、[trailing]（用时、增删行数、跳转键），末尾是展开箭头 [Chevron]。 [expanded] 为
 * null 时不画箭头（不能展开，或点了是跳到别处）；[onClick] 为 null 时整行不能点。图标平时是 [rememberWorkInk] 的图标色，[active] 时是主题色， 给了
 * [iconTint] 时用它；[icon] 为 null 时不占图标位。[bullet] 时改画一个小圆点。[hint] 是标题下面的一行小字（路径、命令），[hintFromEnd]
 * 时放不下先省略开头，[hintMono] 时用等宽字，始终用柔灰不整句染色。[halo] 时图标后面衬一圈淡色（在跑、失败）。
 */
@Composable
fun FoldHeaderRow(
    icon: ImageVector?,
    title: String,
    expanded: Boolean?,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    level: FoldHeaderLevel = FoldHeaderLevel.Card,
    active: Boolean = false,
    fillTitle: Boolean = true,
    onClickLabel: String? = null,
    hint: String = "",
    hintFromEnd: Boolean = false,
    hintMono: Boolean = false,
    halo: Boolean = false,
    bullet: Boolean = false,
    iconTint: Color = Color.Unspecified,
    trailing: (@Composable RowScope.() -> Unit)? = null,
) {
    val ink = rememberWorkInk()
    val label =
        onClickLabel ?: expanded?.let { if (it) Strings.chatCollapse() else Strings.chatExpand() }
    val expandState = expanded?.let { if (it) Strings.chatCollapse() else Strings.chatExpand() }
    val stateSemantics =
        if (expandState != null) Modifier.semantics { stateDescription = expandState } else Modifier
    val press =
        when {
            onClick == null -> Modifier
            level == FoldHeaderLevel.Step ->
                Modifier.squircleClip(ZetaCorner.Control)
                    .then(stateSemantics)
                    .clickable(role = Role.Button, onClickLabel = label, onClick = onClick)
            else ->
                Modifier.then(stateSemantics)
                    .clickable(role = Role.Button, onClickLabel = label, onClick = onClick)
        }
    val step = level == FoldHeaderLevel.Step
    val minHeight = if (onClick != null) level.clickableMinHeight else level.minHeight
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .heightIn(min = minHeight)
                .then(press)
                .padding(horizontal = level.inset),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            val tint =
                if (active) MiuixTheme.colorScheme.primary else iconTint.takeOrElse { ink.icon }
            if (step) {
                StepNodeIcon(icon = icon, tint = tint, halo = halo, pulsing = halo && active)
                Spacer(Modifier.width(StepGutterGap))
            } else {
                Icon(icon, null, Modifier.size(15.dp), tint)
                Spacer(Modifier.width(10.dp))
            }
        } else if (bullet) {
            val dotTint =
                if (active) MiuixTheme.colorScheme.primary else iconTint.takeOrElse { ink.icon }
            Box(
                Modifier.align(Alignment.Top).height(stepLineHeight()),
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    Modifier.size(BulletSize).breathing(active).background(dotTint, CircleShape),
                )
            }
            Spacer(Modifier.width(BulletGap))
        }
        val small = MiuixTheme.textStyles.footnote2.copy(fontSize = 11.5.sp, lineHeight = 15.sp)
        val titleColor =
            when {
                !step -> ink.title
                active -> ink.active
                else -> ink.muted
            }
        FoldHeaderTitle(
            title = title,
            hint = hint,
            hintStyle =
                (if (hintMono) small.mono(fontSize = 11.sp) else small).copy(color = ink.subtle),
            hintFromEnd = hintFromEnd,
            color = titleColor,
            sweepColor = ink.sweep,
            active = active,
            fillTitle = fillTitle,
            step = step,
        )
        trailing?.invoke(this)
        if (expanded != null) {
            if (step) {
                Chevron(
                    expanded = expanded,
                    modifier = Modifier.padding(start = if (fillTitle) 6.dp else 4.dp, end = 4.dp),
                    size = level.chevron,
                    tint = ink.chevron,
                )
            } else {
                Chevron(expanded, size = level.chevron)
            }
        }
    }
}

@Composable
private fun RowScope.StepNodeIcon(
    icon: ImageVector,
    tint: Color,
    halo: Boolean,
    pulsing: Boolean,
) {
    val clock = if (pulsing) rememberIndicatorClock(IndicatorPace.Slow) else null
    val haloAlpha = if (pulsing) 0.12f else 0.10f
    val ring =
        if (!halo) Modifier
        else
            Modifier.drawBehind {
                val pulse = clock?.let { pingPong(it.value, 820, 0.55f, 1f) } ?: 1f
                drawCircle(tint.copy(alpha = haloAlpha * pulse), radius = StepHaloRadius.toPx())
            }
    val iconModifier =
        Modifier.size(if (halo) 12.dp else 13.5.dp).let { base ->
            if (clock == null) base
            else
                base.graphicsLayer {
                    compositingStrategy = CompositingStrategy.ModulateAlpha
                    alpha = pingPong(clock.value, 820, 0.55f, 1f)
                }
        }
    Box(
        Modifier.align(Alignment.Top).size(StepGutter, stepLineHeight()).then(ring),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, null, iconModifier, tint)
    }
}

@Composable
private fun RowScope.FoldHeaderTitle(
    title: String,
    hint: String,
    hintStyle: TextStyle,
    hintFromEnd: Boolean,
    color: Color,
    sweepColor: Color,
    active: Boolean,
    fillTitle: Boolean,
    step: Boolean,
) {
    val style = MiuixTheme.textStyles.body2.copy(fontSize = 13.5.sp, lineHeight = StepTitleLine)
    if (hint.isEmpty()) {
        Text(
            text = title,
            style = style,
            color = color,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = fillTitle).sweeping(active, sweepColor),
        )
        return
    }
    Column(
        modifier =
            Modifier.weight(1f, fill = fillTitle)
                .then(
                    if (step) Modifier.padding(top = StepTopPad, bottom = StepBottomPad)
                    else Modifier.padding(vertical = CardTextPad),
                ),
    ) {
        Text(
            text = title,
            style = style,
            color = color,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.sweeping(active, sweepColor),
        )
        Text(
            text = hint,
            style = hintStyle,
            maxLines = 1,
            overflow = if (hintFromEnd) TextOverflow.StartEllipsis else TextOverflow.Ellipsis,
        )
    }
}

/** 卡片末尾折叠切换与跳页底栏共用的内边距与最小高度，避免每次重组重新分配 [PaddingValues]。 */
internal val WorkCardFooterPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp)
internal val WorkCardFooterMinHeight = 40.dp

/** 工作区卡片内各段之间的细分隔线。 */
@Composable
internal fun WorkCardDivider() {
    HorizontalDivider(thickness = 0.5.dp, color = rememberWorkInk().border)
}

/** 折叠行或卡片底栏尾部共用的等宽数字计数文本。 */
@Composable
internal fun FoldTrailingCount(text: String) {
    val base = MiuixTheme.textStyles.footnote2
    val style = remember(base) { base.copy(fontSize = 11.sp, fontFeatureSettings = "tnum") }
    Text(
        text = text,
        style = style,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.padding(start = 8.dp, end = 4.dp),
    )
}

/** 工作区卡片末尾进入整页详情的统一操作行。 */
@Composable
internal fun WorkCardFooter(text: String, countLabel: String?, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val base = MiuixTheme.textStyles.footnote1
    val titleStyle =
        remember(base) { base.copy(fontSize = 12.sp, fontWeight = ZetaFontWeight.Label) }
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = WorkCardFooterMinHeight)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(WorkCardFooterPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = text,
            style = titleStyle,
            color = colors.primary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (countLabel != null) {
            FoldTrailingCount(countLabel)
        }
        Icon(
            imageVector = MiuixSymbolIcons.ChevronForward,
            contentDescription = null,
            modifier = Modifier.size(15.dp),
            tint = colors.onSurfaceVariantSummary,
        )
    }
}

/**
 * 卡片末尾展开、收起的一行：[text]（「展开」「收起」或带行数的说法）后面跟纵向展开箭头 [VerticalChevron]（收起朝下、展开朝上），整行可点；字是 footnote1、说明灰。
 * [contentPadding] 让字的左缘对齐卡片里正文的左缘。内置 [DisableSelection]，避免在可选区容器内把按钮文字误框选。
 */
@Composable
fun FoldToggleRow(
    text: String,
    expanded: Boolean,
    contentPadding: PaddingValues,
    onToggle: () -> Unit,
    minHeight: Dp = Dp.Unspecified,
    trailing: String? = null,
) {
    DisableSelection {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier =
                Modifier.fillMaxWidth()
                    .let { if (minHeight != Dp.Unspecified) it.heightIn(min = minHeight) else it }
                    .clickable(role = Role.Button, onClick = onToggle)
                    .padding(contentPadding),
        ) {
            SmallNote(text, modifier = Modifier.weight(1f, fill = trailing != null))
            if (trailing != null) {
                FoldTrailingCount(trailing)
            }
            VerticalChevron(expanded)
        }
    }
}

/** 块级内容（长代码块、大表格、超长静态 Markdown）通用的折叠状态原语。 */
@Stable
class ContentFoldState
internal constructor(
    private val expandedState: MutableState<Boolean>,
    val collapsible: Boolean,
    val forcedOpen: Boolean,
) {
    val expanded: Boolean
        get() = expandedState.value

    val open: Boolean
        get() = !collapsible || expanded || forcedOpen

    val showToggle: Boolean
        get() = collapsible && !forcedOpen

    fun toggle() {
        expandedState.value = !expanded
    }
}

@Composable
fun rememberContentFoldState(
    key1: Any?,
    key2: Any?,
    key3: Any?,
    collapsible: Boolean,
    forcedOpen: Boolean = false,
): ContentFoldState {
    val expandedState = rememberSaveable(key1, key2, key3) { mutableStateOf(false) }
    return remember(expandedState, collapsible, forcedOpen) {
        ContentFoldState(expandedState, collapsible, forcedOpen)
    }
}

@Composable
fun rememberContentFoldState(
    key1: Any?,
    key2: Any?,
    key3: Any?,
    key4: Any?,
    collapsible: Boolean,
    forcedOpen: Boolean = false,
): ContentFoldState {
    val expandedState = rememberSaveable(key1, key2, key3, key4) { mutableStateOf(false) }
    return remember(expandedState, collapsible, forcedOpen) {
        ContentFoldState(expandedState, collapsible, forcedOpen)
    }
}

@Composable
fun ContentFoldToggle(state: ContentFoldState, contentPadding: PaddingValues) {
    FoldStateToggle(
        expanded = state.expanded,
        showToggle = state.showToggle,
        contentPadding = contentPadding,
        onToggle = state::toggle,
    )
}

/** 带视觉溢出探测的长文本折叠状态原语（用户气泡、协同消息、蜂群长消息、数字助理长提问、长文字卡共用）。 */
@Stable
class TextOverflowFoldState
internal constructor(
    private val expandedState: MutableState<Boolean>,
    private val visualOverflowState: MutableState<Boolean>,
    val truncated: Boolean,
    val forcedOpen: Boolean,
) {
    val expanded: Boolean
        get() = expandedState.value

    val overflows: Boolean
        get() = truncated || visualOverflowState.value

    val open: Boolean
        get() = expanded || forcedOpen

    val showToggle: Boolean
        get() = !forcedOpen && (overflows || expanded)

    fun updateVisualOverflow(hasOverflow: Boolean) {
        visualOverflowState.value = hasOverflow
    }

    fun toggle(onExpand: (() -> Unit)? = null) {
        if (!expanded) onExpand?.invoke()
        expandedState.value = !expanded
    }

    internal fun withTruncated(truncated: Boolean): TextOverflowFoldState =
        if (this.truncated == truncated) this
        else TextOverflowFoldState(expandedState, visualOverflowState, truncated, forcedOpen)
}

@Composable
fun rememberTextOverflowFoldState(
    key1: Any?,
    truncated: Boolean,
    forcedOpen: Boolean = false,
    visualResetKey: Any? = null,
): TextOverflowFoldState {
    val expandedState = rememberSaveable(key1) { mutableStateOf(false) }
    val visualOverflowState =
        if (visualResetKey == null) remember(key1) { mutableStateOf(false) }
        else remember(key1, visualResetKey) { mutableStateOf(false) }
    return remember(expandedState, visualOverflowState, truncated, forcedOpen) {
        TextOverflowFoldState(expandedState, visualOverflowState, truncated, forcedOpen)
    }
}

@Composable
fun rememberTextOverflowFoldState(
    key1: Any?,
    key2: Any?,
    key3: Any?,
    truncated: Boolean,
    forcedOpen: Boolean = false,
    visualResetKey: Any? = null,
): TextOverflowFoldState {
    val expandedState = rememberSaveable(key1, key2, key3) { mutableStateOf(false) }
    val visualOverflowState =
        if (visualResetKey == null) remember(key1, key2, key3) { mutableStateOf(false) }
        else remember(key1, key2, key3, visualResetKey) { mutableStateOf(false) }
    return remember(expandedState, visualOverflowState, truncated, forcedOpen) {
        TextOverflowFoldState(expandedState, visualOverflowState, truncated, forcedOpen)
    }
}

@Composable
fun rememberTextOverflowFoldState(
    key1: Any?,
    key2: Any?,
    key3: Any?,
    key4: Any?,
    truncated: Boolean,
    forcedOpen: Boolean = false,
    visualResetKey: Any? = null,
): TextOverflowFoldState {
    val expandedState = rememberSaveable(key1, key2, key3, key4) { mutableStateOf(false) }
    val visualOverflowState =
        if (visualResetKey == null) remember(key1, key2, key3, key4) { mutableStateOf(false) }
        else remember(key1, key2, key3, key4, visualResetKey) { mutableStateOf(false) }
    return remember(expandedState, visualOverflowState, truncated, forcedOpen) {
        TextOverflowFoldState(expandedState, visualOverflowState, truncated, forcedOpen)
    }
}

@Composable
fun TextOverflowFoldToggle(
    state: TextOverflowFoldState,
    contentPadding: PaddingValues,
    onExpand: (() -> Unit)? = null,
) {
    FoldStateToggle(
        expanded = state.expanded,
        showToggle = state.showToggle,
        contentPadding = contentPadding,
        onToggle = { state.toggle(onExpand) },
    )
}

@Composable
private fun FoldStateToggle(
    expanded: Boolean,
    showToggle: Boolean,
    contentPadding: PaddingValues,
    onToggle: () -> Unit,
) {
    if (!showToggle) return
    FoldToggleRow(
        text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
        expanded = expanded,
        contentPadding = contentPadding,
        onToggle = onToggle,
    )
}
