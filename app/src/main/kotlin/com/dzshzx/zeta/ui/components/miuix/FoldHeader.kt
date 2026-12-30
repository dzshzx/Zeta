package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.LayoutAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.FirstLineAlignedRow
import com.dzshzx.zeta.ui.components.FirstLineTrailingAlignment
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaDotSize
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.breathing
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.pingPong
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

class WorkInk(
    val border: Color,
    val muted: Color,
    val subtle: Color,
    val icon: Color,
    val title: Color,
    val active: Color,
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
            rail = ink.copy(alpha = if (dark) 0.12f else 0.085f),
            chevron = ink.copy(alpha = if (dark) 0.34f else 0.30f),
        )
    }
}

internal val StepHaloRadius = 9.dp
internal val StepRailWidth = ZetaStroke.Focus.dp
private val BulletSize = ZetaDotSize.Md
private val BulletGap = ZetaSpacing.Sm

/** 步骤一级标题行的图标槽宽（图标居中）和它到文字的距离；合并组子项的小圆点槽宽由 [NestedBulletGutter] 定。 */
internal val StepGutter = ZetaIconSize.Lg
internal val StepGutterGap = ZetaSpacing.Sm
internal val NestedBulletGutter = BulletSize + BulletGap

/** 时间轴竖线在图标处的上下断口半径：从 [StepHaloRadius] 推导，有光晕时多留一圈空隙。 */
internal fun stepRailGap(halo: Boolean): Dp = StepHaloRadius + if (halo) 2.5.dp else 1.25.dp

private val StepTextPad = ZetaSpacing.Xs
private val StepTitleLine = 18.sp

/** 时间轴竖线宿主向行内 [StepNodeIcon] 暴露的只读锚点注册接口；在 [FoldBlock] 展开子树内被清空，防止嵌套子项误注册到父节点。 */
internal interface StepRailHost {
    fun registerIcon(coords: LayoutCoordinates)

    fun unregisterIcon(coords: LayoutCoordinates)
}

internal val LocalStepRailHost = staticCompositionLocalOf<StepRailHost?> { null }

enum class FoldHeaderLevel(
    internal val minHeight: Dp,
    internal val inset: Dp,
    internal val bodyBottom: Dp,
    internal val chevron: Dp,
) {
    Card(42.dp, ZetaSpacing.Md, ZetaSpacing.Md, ZetaIconSize.Md),
    Step(30.dp, 0.dp, ZetaSpacing.Sm, ZetaIconSize.Sm),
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
        val initialExpanded = remember { open }
        var everOpened by remember { mutableStateOf(open) }
        if (open && !everOpened) everOpened = true
        if (open || everOpened) {
            val visibleState = remember { MutableTransitionState(initialExpanded) }
            visibleState.targetState = open
            AnimatedVisibility(visibleState = visibleState, enter = FoldEnter, exit = FoldExit) {
                CompositionLocalProvider(LocalStepRailHost provides null) {
                    Column(
                        modifier =
                            Modifier.fillMaxWidth()
                                .padding(
                                    start = bodyStart,
                                    end = level.inset,
                                    bottom = level.bodyBottom,
                                ),
                        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                        content = content,
                    )
                }
            }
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
    fillWidth: Boolean = true,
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
                Modifier.then(stateSemantics)
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = rememberSquircleIndication(ZetaCorner.Control),
                        role = Role.Button,
                        onClickLabel = label,
                        onClick = onClick,
                    )
            else ->
                Modifier.then(stateSemantics)
                    .clickable(role = Role.Button, onClickLabel = label, onClick = onClick)
        }
    val step = level == FoldHeaderLevel.Step
    val titleStyle =
        MiuixTheme.textStyles.body2.copy(
            lineHeight = StepTitleLine,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    val leading: (@Composable () -> Unit)? =
        when {
            icon != null && step -> {
                {
                    val tint =
                        if (active) MiuixTheme.colorScheme.primary
                        else iconTint.takeOrElse { ink.icon }
                    StepNodeIcon(icon = icon, tint = tint, halo = halo, pulsing = halo && active)
                }
            }
            icon != null -> {
                {
                    val tint =
                        if (active) MiuixTheme.colorScheme.primary
                        else iconTint.takeOrElse { ink.icon }
                    Icon(icon, null, Modifier.size(ZetaIconSize.Md), tint)
                }
            }
            bullet -> {
                {
                    val dotTint =
                        if (active) MiuixTheme.colorScheme.primary
                        else iconTint.takeOrElse { ink.icon }
                    Box(
                        Modifier.size(BulletSize)
                            .breathing(active)
                            .background(dotTint, CircleShape),
                    )
                }
            }
            else -> null
        }
    val leadingGap =
        when {
            icon != null && step -> StepGutterGap
            icon != null -> ZetaSpacing.Sm
            bullet -> BulletGap
            else -> 0.dp
        }
    val trailingSlot: (@Composable () -> Unit)? =
        if (trailing != null || expanded != null) {
            {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    trailing?.invoke(this)
                    if (expanded != null) {
                        if (step) {
                            Chevron(
                                expanded = expanded,
                                modifier = Modifier.padding(horizontal = ZetaSpacing.Xs),
                                size = level.chevron,
                                tint = ink.chevron,
                            )
                        } else {
                            Chevron(expanded, size = level.chevron)
                        }
                    }
                }
            }
        } else {
            null
        }
    val small = ZetaType.Caption
    val titleColor =
        when {
            !step -> ink.title
            active -> ink.active
            else -> ink.muted
        }
    val hintStyle =
        foldHintTextStyle(
            hintMono = hintMono,
            smallStyle = small,
            microStyle = ZetaType.Micro,
            color = ink.subtle,
        )
    FirstLineAlignedRow(
        firstLineStyle = titleStyle,
        leading = leading,
        trailing = trailingSlot,
        supporting =
            if (hint.isNotEmpty()) {
                {
                    Text(
                        text = hint,
                        style = hintStyle,
                        maxLines = 1,
                        overflow =
                            if (hintFromEnd) TextOverflow.StartEllipsis else TextOverflow.Ellipsis,
                    )
                }
            } else {
                null
            },
        leadingGap = leadingGap,
        verticalPadding = StepTextPad,
        minHeight = level.minHeight,
        fillContent = fillTitle,
        trailingAlignment =
            if (step) FirstLineTrailingAlignment.FirstLine
            else FirstLineTrailingAlignment.CenterVertically,
        modifier =
            modifier
                .let { if (fillWidth) it.fillMaxWidth() else it }
                .then(press)
                .padding(horizontal = level.inset),
    ) {
        Text(
            text = title,
            style = titleStyle,
            color = titleColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

internal fun foldHintTextStyle(
    hintMono: Boolean,
    smallStyle: TextStyle,
    microStyle: TextStyle,
    color: Color,
): TextStyle = (if (hintMono) microStyle.mono() else smallStyle).copy(color = color)

@Composable
private fun StepNodeIcon(
    icon: ImageVector,
    tint: Color,
    halo: Boolean,
    pulsing: Boolean,
) {
    val railHost = LocalStepRailHost.current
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
        Modifier.size(if (halo) ZetaIconSize.Xs else ZetaIconSize.Sm).let { base ->
            if (clock == null) base
            else
                base.graphicsLayer {
                    compositingStrategy = CompositingStrategy.ModulateAlpha
                    alpha = pingPong(clock.value, 820, 0.55f, 1f)
                }
        }
    Box(
        Modifier.size(StepGutter).then(StepRailAnchorElement(railHost)).then(ring),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, null, iconModifier, tint)
    }
}

private class StepRailAnchorNode(var host: StepRailHost?) :
    Modifier.Node(), LayoutAwareModifierNode {
    private var lastCoords: LayoutCoordinates? = null

    override fun onPlaced(coordinates: LayoutCoordinates) {
        lastCoords = coordinates
        host?.registerIcon(coordinates)
    }

    override fun onDetach() {
        lastCoords?.let { host?.unregisterIcon(it) }
        lastCoords = null
    }

    fun update(newHost: StepRailHost?) {
        if (host === newHost) return
        lastCoords?.let { host?.unregisterIcon(it) }
        host = newHost
        lastCoords?.takeIf { it.isAttached }?.let { newHost?.registerIcon(it) }
    }
}

private data class StepRailAnchorElement(val host: StepRailHost?) :
    ModifierNodeElement<StepRailAnchorNode>() {
    override fun create(): StepRailAnchorNode = StepRailAnchorNode(host)

    override fun update(node: StepRailAnchorNode) = node.update(host)

    override fun InspectorInfo.inspectableProperties() {
        name = "stepRailAnchor"
    }
}

/** 卡片末尾折叠切换与跳页底栏共用的内边距与最小高度，避免每次重组重新分配 [PaddingValues]。 */
internal val WorkCardFooterPadding =
    PaddingValues(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Sm)
internal val WorkCardFooterMinHeight = ZetaControlSize.Lg

/** 工作区卡片内各段之间的细分隔线。 */
@Composable
internal fun WorkCardDivider() {
    HorizontalDivider(color = rememberWorkInk().border)
}

/** 折叠行或卡片底栏尾部共用的等宽数字计数文本。 */
@Composable
internal fun FoldTrailingCount(text: String) {
    Text(
        text = text,
        style = ZetaType.Micro,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.padding(start = ZetaSpacing.Sm, end = ZetaSpacing.Xs),
    )
}

/** 工作区卡片末尾进入整页详情的统一操作行。 */
@Composable
internal fun WorkCardFooter(text: String, countLabel: String?, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val base = ZetaType.Caption
    val titleStyle = remember(base) { base.copy(fontWeight = ZetaFontWeight.Label) }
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
            modifier = Modifier.size(ZetaIconSize.Md),
            tint = colors.onSurfaceVariantSummary,
        )
    }
}

/**
 * 卡片末尾展开、收起的一行：[text]（「展开」「收起」或带行数的说法）后面跟纵向展开箭头 [VerticalChevron]（收起朝下、展开朝上），整行可点；字是 footnote1、说明灰。
 * [contentPadding] 让字的左缘对齐卡片里正文的左缘。内置 [DisableTextSelection]，避免在可选区容器内把按钮文字误框选。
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
    DisableTextSelection {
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

/** 带视觉溢出探测的长文本折叠状态原语（用户气泡、协同消息、蜂群长消息、长文字卡共用）。 */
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
