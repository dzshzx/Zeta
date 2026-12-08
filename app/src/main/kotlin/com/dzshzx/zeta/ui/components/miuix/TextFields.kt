package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.InputField
import top.yukonga.miuix.kmp.basic.SearchBar
import top.yukonga.miuix.kmp.basic.SearchBarDefaults
import top.yukonga.miuix.kmp.basic.SearchClearButton
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TextField as MiuixTextField
import top.yukonga.miuix.kmp.basic.TextFieldDefaults
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * Miuix 的输入框（HyperOS 的圆角填充框），文字按 String 传进传出。[label] 是框里的占位提示，框里有字就看不见；说明这一栏填什么的 [title]
 * 放在框上方（[modifier] 这时给标题和框整体）。一组只有一个框时也可以用 [FieldGroup] 的分组标题代替。
 * - [compact]：悬浮层、浏览器工具条这类窄处用的小一档：内边距收小，字用 body2，圆角不变。Miuix 框里的占位字固定 17sp，和 body2
 *   的字放在一起一大一小，所以这一档的占位字由这里按 body2 画。
 * - [leadingIcon]：框前面的一个图标，只表示状态，不能点。
 * - [password]：遮住输入的字，末尾放一个显示、隐藏的切换键；也让输入法换成密码键盘。
 * - [showClearButton]：有字时末尾放 Miuix 搜索框的清除键。
 * - [trailingIcon]：调用方自己的行尾内容（查到的结果、「前往」），排在清除键和显示键后面，和它们并排，不互相盖住。
 *
 * 光标由这里管，用 Miuix 的 TextFieldValue 版本：自己打字时光标和输入法的组合区照常保留；第一次显示、文字从外面变了时（清除键、调用方重设），
 * 光标放到末尾。`TextFieldCursorTest` 固定这几种情况。
 */
@Composable
fun TextField(
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    title: String? = null,
    label: String = "",
    enabled: Boolean = true,
    compact: Boolean = false,
    leadingIcon: ImageVector? = null,
    password: Boolean = false,
    showClearButton: Boolean = false,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    trailingIcon: (@Composable () -> Unit)? = null,
    singleLine: Boolean = false,
    maxLines: Int = if (singleLine) 1 else Int.MAX_VALUE,
    minLines: Int = 1,
) {
    val (shown, handleChange) = rememberSyncedFieldValue(value, onValueChange)
    TextField(
        value = shown,
        onValueChange = handleChange,
        modifier = modifier,
        title = title,
        label = label,
        enabled = enabled,
        compact = compact,
        leadingIcon = leadingIcon,
        password = password,
        showClearButton = showClearButton,
        keyboardOptions = keyboardOptions,
        keyboardActions = keyboardActions,
        trailingIcon = trailingIcon,
        singleLine = singleLine,
        maxLines = maxLines,
        minLines = minLines,
    )
}

/** 同一个输入框，文字和选区都由调用方管（比如浏览器地址栏开始编辑时全选网址）。参数同上面的 String 版。 */
@Composable
fun TextField(
    value: TextFieldValue,
    onValueChange: (TextFieldValue) -> Unit,
    modifier: Modifier = Modifier,
    title: String? = null,
    label: String = "",
    enabled: Boolean = true,
    compact: Boolean = false,
    leadingIcon: ImageVector? = null,
    password: Boolean = false,
    showClearButton: Boolean = false,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    trailingIcon: (@Composable () -> Unit)? = null,
    singleLine: Boolean = false,
    maxLines: Int = if (singleLine) 1 else Int.MAX_VALUE,
    minLines: Int = 1,
) {
    var revealed by rememberSaveable { mutableStateOf(false) }
    val ends =
        FieldEnds(
            onClear =
                { onValueChange(TextFieldValue()) }.takeIf {
                    showClearButton && enabled && value.text.isNotEmpty()
                },
            revealed = revealed.takeIf { password && enabled },
            onReveal = { revealed = !revealed },
            trailing = trailingIcon,
        )
    val keyboard =
        if (password) keyboardOptions.copy(keyboardType = KeyboardType.Password)
        else keyboardOptions
    TitledField(title, modifier, insideMargin(compact).width) { fieldModifier ->
        FieldBox(
            value = value,
            onValueChange = onValueChange,
            modifier = fieldModifier,
            label = label,
            enabled = enabled,
            compact = compact,
            leadingIcon = leadingIcon,
            ends = ends,
            // 禁用时没有切换键，明文也遮回去，免得密钥一直露在屏幕上没法收
            masked = password && !(revealed && enabled),
            keyboardOptions = keyboard,
            keyboardActions = keyboardActions,
            lines = FieldLines(singleLine, maxLines, minLines),
        )
    }
}

/**
 * [title] 不为空时放在框上方，[modifier] 给标题和框整体，框横向撑满。标题缩进 [inset]（框的内边距），和框里的字对齐：框外的字对齐框里的字，和 Miuix
 * 分组小标题、组下说明对齐卡片里的字是同一条规矩，所以在编辑页上字段名、分组小标题 SmallTitle、框下说明 FooterHint 是同一条左缘。
 */
@Composable
private fun TitledField(
    title: String?,
    modifier: Modifier,
    inset: Dp,
    field: @Composable (Modifier) -> Unit,
) {
    if (title == null) {
        field(modifier)
    } else {
        Column(modifier) {
            FieldLabel(title, Modifier.padding(horizontal = inset).padding(bottom = 4.dp))
            field(Modifier.fillMaxWidth())
        }
    }
}

/**
 * 字段名：输入框上方的标题（[TextField] 的 title）和表单弹层里的字段标题共用这一个样子。和 Miuix 分组小标题 一样用偏淡的
 * onBackgroundVariant，和下面正文色的选项、框里的字分得开；同一张表单里填字的和选一个的项名字长得一样。
 */
@Composable
internal fun FieldLabel(text: String, modifier: Modifier = Modifier) {
    Text(
        text = text,
        modifier = modifier,
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.onBackgroundVariant,
    )
}

private class FieldLines(val singleLine: Boolean, val maxLines: Int, val minLines: Int)

/** 框本身：Miuix 的输入框，[compact] 时换小一档的内边距和字，占位字由 [SingleLinePlaceholder] 画。 */
@Composable
private fun FieldBox(
    value: TextFieldValue,
    onValueChange: (TextFieldValue) -> Unit,
    modifier: Modifier,
    label: String,
    enabled: Boolean,
    compact: Boolean,
    leadingIcon: ImageVector?,
    ends: FieldEnds,
    masked: Boolean,
    keyboardOptions: KeyboardOptions,
    keyboardActions: KeyboardActions,
    lines: FieldLines,
) {
    val margin = insideMargin(compact)
    val textStyle = fieldTextStyle(compact)
    val trailingWidthPx = remember { mutableIntStateOf(0) }
    val showCompactPlaceholder = compact && label.isNotEmpty() && value.text.isEmpty()
    val onTrailingWidthChanged: ((Int) -> Unit)? =
        if (showCompactPlaceholder) ({ trailingWidthPx.intValue = it }) else null
    val trailingSlot: (@Composable () -> Unit)? =
        if (ends.isEmpty) null else ({ TrailingIcons(ends, margin, onTrailingWidthChanged) })
    // 外面给的宽度下限（[FieldGroup] 里撑满整行）原样传给框；悬浮窗关闭 RuntimeShader 超椭圆时用纯 CPU Path 保持连续曲率底色与聚焦描边
    val interactionSource = remember { MutableInteractionSource() }
    val (containerMod, fieldColors) = fieldSurface(modifier, interactionSource)
    Box(containerMod, propagateMinConstraints = true) {
        MiuixTextField(
            value = value,
            onValueChange = onValueChange,
            modifier = compactLabelSemantics(compact, label),
            insideMargin = margin,
            colors = fieldColors,
            label = if (compact) "" else label,
            textStyle = textStyle,
            useLabelAsPlaceholder = true,
            enabled = enabled,
            keyboardOptions = keyboardOptions,
            keyboardActions = keyboardActions,
            leadingIcon = leadingIcon?.let { { LeadingIcon(it, margin) } },
            trailingIcon = trailingSlot,
            singleLine = lines.singleLine,
            maxLines = lines.maxLines,
            minLines = lines.minLines,
            visualTransformation =
                if (masked) PasswordVisualTransformation() else VisualTransformation.None,
            interactionSource = interactionSource,
        )
        if (showCompactPlaceholder) {
            CompactPlaceholder(
                text = label,
                style = textStyle,
                enabled = enabled,
                margin = margin,
                leading = leadingIcon != null,
                ends = ends,
                trailingWidthPx = { trailingWidthPx.intValue },
            )
        }
    }
}

@Composable
private fun CompactPlaceholder(
    text: String,
    style: TextStyle,
    enabled: Boolean,
    margin: DpSize,
    leading: Boolean,
    ends: FieldEnds,
    trailingWidthPx: () -> Int,
) {
    val measuredTrailingWidth = with(LocalDensity.current) { trailingWidthPx().toDp() }
    SingleLinePlaceholder(
        text = text,
        style = style,
        color = compactPlaceholderColor(enabled),
        modifier =
            compactPlaceholderModifier(
                margin = margin,
                leading = leading,
                endPadding = compactPlaceholderEndPadding(ends, margin, measuredTrailingWidth),
            ),
    )
}

@Composable
@ReadOnlyComposable
private fun compactPlaceholderColor(enabled: Boolean): Color {
    val colors = MiuixTheme.colorScheme
    return if (enabled) fieldPlaceholderColor() else colors.disabledOnSecondaryVariant
}

private fun compactPlaceholderModifier(margin: DpSize, leading: Boolean, endPadding: Dp): Modifier =
    Modifier.padding(
        start = margin.width + if (leading) IconSize + LeadingGap else 0.dp,
        top = margin.height,
        end = endPadding,
    )

private fun compactLabelSemantics(compact: Boolean, label: String): Modifier =
    if (compact && label.isNotEmpty()) Modifier.semantics { contentDescription = label }
    else Modifier

private val FieldCpuSquircleShape = SquircleShape(TextFieldDefaults.CornerRadius)
private val FieldFocusBorderWidth = 2.dp

@Composable
private fun fieldSurface(
    modifier: Modifier,
    interactionSource: MutableInteractionSource,
): Pair<Modifier, top.yukonga.miuix.kmp.basic.TextFieldColors> {
    val bgColor = fieldBackground()
    val placeholderColor = fieldPlaceholderColor()
    if (LocalSquircleEnabled.current) {
        return modifier to
            TextFieldDefaults.textFieldColors(
                backgroundColor = bgColor,
                labelColor = placeholderColor,
            )
    }
    val focused by interactionSource.collectIsFocusedAsState()
    val borderWidth by animateDpAsState(if (focused) FieldFocusBorderWidth else 0.dp)
    val borderMod =
        if (borderWidth > 0.dp) {
            Modifier.border(borderWidth, MiuixTheme.colorScheme.primary, FieldCpuSquircleShape)
        } else {
            Modifier
        }
    return modifier.clip(FieldCpuSquircleShape).background(bgColor).then(borderMod) to
        TextFieldDefaults.textFieldColors(
            backgroundColor = Color.Transparent,
            labelColor = placeholderColor,
            borderColor = Color.Transparent,
        )
}

/** 输入框占位提示色：深浅色均维持约 3.5:1 对比度，比正文柔和但在浅灰/深灰玻璃底上仍能一眼读清。 */
@Composable
@ReadOnlyComposable
private fun fieldPlaceholderColor(): Color {
    val colors = MiuixTheme.colorScheme
    return colors.onBackground.copy(
        alpha = if (colors.isDark) FieldPlaceholderDarkAlpha else FieldPlaceholderLightAlpha,
    )
}

private const val FieldPlaceholderLightAlpha = 0.48f
private const val FieldPlaceholderDarkAlpha = 0.55f

/**
 * 框的底：页面上照 Miuix 的输入框用实色 secondaryContainer；玻璃面板（对话框、半屏弹层，[LocalOnGlassPanel]）上： 深色取
 * [tonalFill]（14% 反白），浅色取 [fill8]（8% 中性灰），无论落在浅灰磨砂面板还是纯白分组卡里都能一眼看清边界。
 */
@Composable
@ReadOnlyComposable
private fun fieldBackground(): Color {
    val colors = MiuixTheme.colorScheme
    if (!LocalOnGlassPanel.current) return colors.secondaryContainer
    return if (colors.isDark) colors.tonalFill else colors.fill8
}

/** 单行省略占位提示：供紧凑输入框与胶囊搜索框共用，避免折行撑高输入容器；无障碍提示已同步到外层输入节点，此处对读屏隐藏。 */
@Composable
private fun SingleLinePlaceholder(
    text: String,
    style: TextStyle,
    color: Color,
    modifier: Modifier = Modifier,
) {
    Text(
        text = text,
        style = style,
        color = color,
        maxLines = 1,
        softWrap = false,
        overflow = TextOverflow.Ellipsis,
        modifier = modifier.semantics { hideFromAccessibility() },
    )
}

/** 计算紧凑占位提示右侧应预留的避让宽度：优先用行尾区域实测宽度，首帧未测量前按显式尾标估算，避免与密码切换键或自定义尾标叠字。 */
private fun compactPlaceholderEndPadding(
    ends: FieldEnds,
    margin: DpSize,
    measuredTrailingWidth: Dp,
): Dp {
    if (ends.isEmpty) return margin.width
    if (measuredTrailingWidth > 0.dp) return measuredTrailingWidth
    val revealedWidth = if (ends.revealed != null) ButtonSize else 0.dp
    val trailingWidth = if (ends.trailing != null) ButtonSize else 0.dp
    val endInset = if (ends.trailing != null) margin.width else margin.width - ButtonInset
    return revealedWidth + trailingWidth + endInset
}

/** 框末尾的几样：清除键（[onClear] 不为空时）、显示切换键（[revealed] 不为空时）、调用方的 [trailing]。 */
private class FieldEnds(
    val onClear: (() -> Unit)?,
    val revealed: Boolean?,
    val onReveal: () -> Unit,
    val trailing: (@Composable () -> Unit)?,
) {
    val isEmpty
        get() = onClear == null && revealed == null && trailing == null
}

/** Miuix 框有前置图标时不留起始内边距，由图标这边留：左边留框的内边距，和文字隔 [LeadingGap]。 */
@Composable
private fun LeadingIcon(icon: ImageVector, margin: DpSize) {
    Icon(
        imageVector = icon,
        contentDescription = null,
        modifier = Modifier.padding(start = margin.width, end = LeadingGap).size(IconSize),
        tint = MiuixTheme.colorScheme.onSurfaceContainerHigh,
    )
}

/** Miuix 框有行尾内容时不留末尾内边距，由这里留：最后一样是键时，键本身四周就空着 [ButtonInset]，只补差额；是调用方的内容时留满框的内边距。 */
@Composable
private fun TrailingIcons(
    ends: FieldEnds,
    margin: DpSize,
    onWidthChanged: ((Int) -> Unit)? = null,
) {
    val end = if (ends.trailing != null) margin.width else margin.width - ButtonInset
    val rowModifier =
        if (onWidthChanged != null) {
            Modifier.onSizeChanged { onWidthChanged(it.width) }.padding(end = end)
        } else {
            Modifier.padding(end = end)
        }
    Row(rowModifier, verticalAlignment = Alignment.CenterVertically) {
        ends.onClear?.let {
            SearchClearButton(
                onClick = it,
                modifier = Modifier.size(ButtonSize),
                contentDescription = Strings.commonClear(),
            )
        }
        ends.revealed?.let { revealed ->
            FlatIconButton(
                icon = if (revealed) MiuixSymbolIcons.Hide else MiuixSymbolIcons.Show,
                contentDescription =
                    if (revealed) Strings.textFieldConceal() else Strings.textFieldReveal(),
                size = KeySize,
                modifier = Modifier.size(ButtonSize),
                tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                onClick = ends.onReveal,
            )
        }
        ends.trailing?.invoke()
    }
}

/** 将外部 [String] 值与本地 `TextFieldValue` 光标/待确认队列对齐，避免弹层跨帧延迟引发误回滚。 */
@Composable
private fun rememberSyncedFieldValue(
    value: String,
    onValueChange: (String) -> Unit,
): Pair<TextFieldValue, (TextFieldValue) -> Unit> {
    var typed by remember { mutableStateOf(atEnd(value)) }
    var pendingSeq by remember { mutableIntStateOf(0) }
    val sync = remember { StringFieldSync(value) }
    val res = sync.resolve(value, typed)
    SideEffect {
        sync.commit(value, res)
        typed = res.shown
    }
    val currentValue by rememberUpdatedState(value)
    LaunchedEffect(pendingSeq) {
        if (pendingSeq == 0 || sync.pending.isEmpty()) return@LaunchedEffect
        // Miuix DialogLayout 在 MainContent 之后的 SideEffect 才写入弹窗状态，外部 value 最多滞后一帧；按 Compose
        // 帧等两帧再判是否真被调用方拒收。
        withFrameNanos {}
        withFrameNanos {}
        sync.settleStale(currentValue, typed)?.let { typed = it }
    }
    val handleChange: (TextFieldValue) -> Unit = { next ->
        val prev = typed
        typed = next
        sync.enqueueIfChanged(prev, next)?.let {
            pendingSeq++
            onValueChange(it)
        }
    }
    return res.shown to handleChange
}

/** 跟踪尚未被调用方 [value] 追平的本地输入，避免 Miuix 弹层跨帧延迟期间把刚打出的字误回滚。 */
private class StringFieldSync(initial: String) {
    var lastValue: String = initial
    val pending: ArrayDeque<TextFieldValue> = ArrayDeque()
    var beforeEdit: TextFieldValue? = null

    fun resolve(value: String, typed: TextFieldValue): SyncResolution {
        if (value == lastValue) {
            return SyncResolution(shown = typed)
        }
        val matchIdx = pending.indexOfFirst { it.text == value }
        if (matchIdx >= 0) {
            return if (matchIdx == pending.lastIndex) {
                SyncResolution(shown = typed, clearPending = true)
            } else {
                SyncResolution(shown = typed, consumeUpTo = matchIdx)
            }
        }
        if (beforeEdit != null) {
            if (pending.size > 1) {
                return SyncResolution(shown = typed, consumeUpTo = 0, rewriteBeforeEdit = true)
            }
            return SyncResolution(
                shown = TextFieldValue(value, adjustedSelection(value, typed)),
                clearPending = true,
            )
        }
        return SyncResolution(shown = atEnd(value), clearPending = true)
    }

    fun commit(value: String, res: SyncResolution) {
        lastValue = value
        if (res.clearPending) {
            pending.clear()
            beforeEdit = null
        } else if (res.consumeUpTo >= 0) {
            var lastRemoved = beforeEdit
            repeat(res.consumeUpTo + 1) { lastRemoved = pending.removeFirst() }
            beforeEdit =
                if (res.rewriteBeforeEdit && lastRemoved != null) {
                    TextFieldValue(value, adjustedSelection(value, lastRemoved))
                } else {
                    lastRemoved
                }
        }
    }

    fun enqueueIfChanged(prev: TextFieldValue, next: TextFieldValue): String? {
        if (next.text == prev.text) return null
        if (pending.isEmpty()) beforeEdit = prev
        pending.addLast(next)
        return next.text
    }

    fun settleStale(currentValue: String, typed: TextFieldValue): TextFieldValue? {
        if (pending.isEmpty()) return null
        val revert =
            if (currentValue != typed.text) {
                beforeEdit?.takeIf { it.text == currentValue }
                    ?: TextFieldValue(currentValue, adjustedSelection(currentValue, typed))
            } else {
                null
            }
        pending.clear()
        beforeEdit = null
        return revert
    }
}

private data class SyncResolution(
    val shown: TextFieldValue,
    val consumeUpTo: Int = -1,
    val clearPending: Boolean = false,
    val rewriteBeforeEdit: Boolean = false,
)

/** 调用方改写或滤掉光标前字符时保留未改动后缀对应的光标位置，其余情况夹紧到新文本范围。 */
private fun adjustedSelection(value: String, typed: TextFieldValue): TextRange {
    if (typed.selection.collapsed && value.length < typed.text.length) {
        val suffix = typed.text.substring(typed.selection.end)
        if (suffix.isNotEmpty() && value.endsWith(suffix)) {
            return TextRange(value.length - suffix.length)
        }
    }
    return TextRange(
        typed.selection.start.coerceIn(0, value.length),
        typed.selection.end.coerceIn(0, value.length),
    )
}

private fun atEnd(text: String) = TextFieldValue(text, TextRange(text.length))

private fun insideMargin(compact: Boolean) =
    if (compact) CompactInsideMargin else TextFieldDefaults.InsideMargin

@Composable
private fun fieldTextStyle(compact: Boolean) =
    if (compact) MiuixTheme.textStyles.body2 else MiuixTheme.textStyles.main

/** 小一档的内边距：框高约 42dp，和 Miuix 搜索框（最低 45dp）、图标按钮（40dp）同一量级。 */
private val CompactInsideMargin = DpSize(12.dp, 10.dp)

/** 框里图标的大小（20dp），对齐 [IconButtonSize.Medium] 图标与 Miuix 搜索框清除键图标。 */
private val IconSize = IconButtonSize.Medium.icon

/** 前置图标和文字的间隔，同 Miuix 搜索框。 */
private val LeadingGap = 8.dp

/** 显示切换键用的平图标按钮档位：图标同 [IconSize]，外框撑到 [ButtonSize]，和 Miuix 的清除键一样大。 */
private val KeySize = IconButtonSize.Medium

/** 框里键的点击区边长（40dp），对齐 [IconButtonSize.Large] 外框与 Miuix 搜索框的清除键。 */
private val ButtonSize = IconButtonSize.Large.box

/** 键的图标到点击区边缘的空白。 */
private val ButtonInset = (ButtonSize - IconSize) / 2

/** 搜索框单行占位提示的内边距：避开 Miuix `InputField` 默认前置搜索图标与尾部边距。 */
private val SearchPlaceholderModifier =
    Modifier.padding(
        start =
            SearchBarDefaults.LeadingIconStartPadding +
                IconSize +
                SearchBarDefaults.LeadingIconEndPadding,
        end = SearchBarDefaults.TrailingIconEndPadding,
    )

/**
 * 统一的胶囊搜索栏（基于 Miuix `SearchBar` + [GlassSearchInputField]）：展开时右侧显示关闭图标按钮（玻璃模式下为同尺寸透明液态玻璃 `×`
 * 圆钮，非玻璃模式下为轻量图标钮）。外部容器自行承载右侧操作槽位时直接使用 [GlassSearchInputField]。
 */
@Composable
fun GlassSearchField(
    query: String,
    onQueryChange: (String) -> Unit,
    expanded: Boolean,
    onExpandedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    label: String = "",
    onSearch: (String) -> Unit = onQueryChange,
    onCancel: (() -> Unit)? = null,
    cancelDescription: String = Strings.commonCancel(),
    color: Color = Color.Unspecified,
    glass: Boolean = LocalInGlassTopBar.current,
) {
    val backdrop = if (glass) currentGlassBackdrop() else null
    val handleCancel =
        onCancel
            ?: {
                onExpandedChange(false)
                onQueryChange("")
            }
    SearchBar(
        modifier = modifier.fillMaxWidth(),
        inputField = {
            GlassSearchInputField(
                query = query,
                onQueryChange = onQueryChange,
                expanded = expanded,
                onExpandedChange = onExpandedChange,
                label = label,
                onSearch = onSearch,
                color = color,
                glass = glass,
                backdrop = backdrop,
            )
        },
        outsideEndAction = {
            SearchCancelIconButton(
                description = cancelDescription,
                glass = glass,
                backdrop = backdrop,
                onClick = handleCancel,
            )
        },
        expanded = expanded,
        onExpandedChange = onExpandedChange,
        content = {},
    )
}

/**
 * 纯胶囊搜索输入框（基于 Miuix `InputField` + 单行省略占位提示），不带 `SearchBar` 外壳与内置取消按钮，适合由外层底栏统一管理 边距与右侧操作槽位的场景。高度对齐
 * [GlassPillGroupHeight]（44dp）；[glass] 为 true 时统一经 [clearGlassCapsule] 渲染透明液态玻璃或降级实底与外沿细线。
 */
@Composable
fun GlassSearchInputField(
    query: String,
    onQueryChange: (String) -> Unit,
    expanded: Boolean,
    onExpandedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    label: String = "",
    onSearch: (String) -> Unit = onQueryChange,
    color: Color = Color.Unspecified,
    glass: Boolean = LocalInGlassTopBar.current,
    backdrop: Backdrop? = if (glass) currentGlassBackdrop() else null,
) {
    val fallbackColor =
        when {
            color != Color.Unspecified -> color
            LocalOnGlassPanel.current -> MiuixTheme.colorScheme.tonalFill
            else -> MiuixTheme.colorScheme.surfaceContainerHigh
        }
    val showPlaceholder = query.isEmpty() && !expanded && label.isNotEmpty()
    val fieldModifier =
        Modifier.height(GlassPillGroupHeight)
            .then(
                if (glass) Modifier.clearGlassCapsule(backdrop, fallbackFill = color) else Modifier,
            )
            .semantics { if (showPlaceholder) contentDescription = label }
    Box(modifier = modifier.fillMaxWidth(), contentAlignment = Alignment.CenterStart) {
        InputField(
            query = query,
            onQueryChange = onQueryChange,
            onSearch = onSearch,
            expanded = expanded,
            onExpandedChange = onExpandedChange,
            label = "",
            color = if (glass) Color.Transparent else fallbackColor,
            modifier = fieldModifier,
        )
        if (showPlaceholder) {
            val baseStyle = MiuixTheme.textStyles.main
            val style =
                remember(baseStyle) {
                    baseStyle.copy(
                        fontSize = SearchBarDefaults.InputFieldFontSize,
                        fontWeight = FontWeight.Medium,
                    )
                }
            SingleLinePlaceholder(
                text = label,
                style = style,
                color = MiuixTheme.colorScheme.onSurfaceContainerHigh,
                modifier = SearchPlaceholderModifier,
            )
        }
    }
}

/** 搜索框展开时右侧的关闭图标按钮：玻璃模式下使用同尺寸液态玻璃 `×` 圆钮，避免无底文字在滚动列表上叠字。 */
@Composable
private fun SearchCancelIconButton(
    description: String,
    glass: Boolean,
    backdrop: top.yukonga.miuix.kmp.blur.Backdrop?,
    onClick: () -> Unit,
) {
    if (glass) {
        IconActionButton(
            icon = MiuixSymbolIcons.Close1,
            contentDescription = description,
            modifier = Modifier.padding(start = 8.dp),
            glass = true,
            backdrop = backdrop,
            onClick = onClick,
        )
    } else {
        FlatIconButton(
            icon = MiuixSymbolIcons.Close1,
            contentDescription = description,
            size = IconButtonSize.Medium,
            modifier = Modifier.padding(start = 4.dp),
            onClick = onClick,
        )
    }
}
