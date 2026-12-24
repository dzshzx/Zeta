package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.text.KeyboardActionScope
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.InputTransformation
import androidx.compose.foundation.text.input.KeyboardActionHandler
import androidx.compose.foundation.text.input.OutputTransformation
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.text.input.delete
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.password
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.tonalFill
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.InputField
import top.yukonga.miuix.kmp.basic.SearchBar
import top.yukonga.miuix.kmp.basic.SearchBarDefaults
import top.yukonga.miuix.kmp.basic.SearchClearButton
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TextField as MiuixTextField
import top.yukonga.miuix.kmp.basic.TextFieldDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 基于 Miuix 原生 `TextField(state: TextFieldState)` 的输入框：同步维护缓冲与光标，并在获焦时把整框外边界滚入视口。 */
@Composable
fun TextField(
    state: TextFieldState,
    modifier: Modifier = Modifier,
    title: String? = null,
    label: String = "",
    enabled: Boolean = true,
    compact: Boolean = false,
    leadingIcon: ImageVector? = null,
    password: Boolean = false,
    showClearButton: Boolean = false,
    inputTransformation: InputTransformation? = null,
    outputTransformation: OutputTransformation? = null,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    onKeyboardAction: KeyboardActionHandler? = null,
    trailingIcon: (@Composable () -> Unit)? = null,
    lineLimits: TextFieldLineLimits = TextFieldLineLimits.Default,
) {
    var revealed by rememberSaveable(password) { mutableStateOf(false) }
    val bringIntoView = remember { BringIntoViewRequester() }
    val scope = rememberCoroutineScope()
    val margin = if (compact) CompactInsideMargin else TextFieldDefaults.InsideMargin
    val textStyle = if (compact) MiuixTheme.textStyles.body2 else MiuixTheme.textStyles.main
    val colors = MiuixTheme.colorScheme
    val bgColor =
        if (!LocalInPanelSurface.current) colors.secondaryContainer
        else if (colors.isDark) colors.tonalFill else colors.fill8
    val placeholderColor =
        if (enabled) colors.fieldPlaceholder else colors.disabledOnSecondaryVariant
    val hasClear = showClearButton && enabled && state.text.isNotEmpty()
    val hasReveal = password && enabled
    val masked = password && !(revealed && enabled)
    val hasEnds = hasClear || hasReveal || trailingIcon != null
    val fieldBody: @Composable (Modifier) -> Unit = { mod ->
        val trailingWidthPx = remember { mutableIntStateOf(0) }
        val showCompactPlaceholder = compact && label.isNotEmpty() && state.text.isEmpty()
        Box(mod, propagateMinConstraints = true) {
            MiuixTextField(
                state = state,
                modifier =
                    Modifier.onFocusChanged { focusState ->
                            if (focusState.isFocused) {
                                scope.launch {
                                    withFrameNanos {}
                                    bringIntoView.bringIntoView()
                                }
                            }
                        }
                        .then(
                            if (masked || (compact && label.isNotEmpty()))
                                Modifier.semantics {
                                    if (masked) password()
                                    if (compact && label.isNotEmpty()) contentDescription = label
                                }
                            else Modifier,
                        ),
                insideMargin = margin,
                colors =
                    TextFieldDefaults.textFieldColors(
                        backgroundColor = bgColor,
                        labelColor = placeholderColor,
                    ),
                label = if (compact) "" else label,
                textStyle = textStyle,
                useLabelAsPlaceholder = true,
                enabled = enabled,
                inputTransformation = inputTransformation,
                outputTransformation = if (masked) PasswordMask else outputTransformation,
                keyboardOptions =
                    if (password) keyboardOptions.copy(keyboardType = KeyboardType.Password)
                    else keyboardOptions,
                onKeyboardAction = onKeyboardAction,
                leadingIcon =
                    leadingIcon?.let { icon ->
                        {
                            Icon(
                                icon,
                                null,
                                Modifier.padding(start = margin.width, end = ZetaSpacing.Sm)
                                    .size(IconSize),
                                colors.onSurfaceContainerHigh,
                            )
                        }
                    },
                trailingIcon =
                    if (!hasEnds) null
                    else
                        ({
                            val end =
                                if (trailingIcon != null) margin.width
                                else margin.width - ButtonInset
                            val rowMod =
                                if (showCompactPlaceholder)
                                    Modifier.onSizeChanged { trailingWidthPx.intValue = it.width }
                                        .padding(end = end)
                                else Modifier.padding(end = end)
                            Row(rowMod, verticalAlignment = Alignment.CenterVertically) {
                                if (hasClear)
                                    SearchClearButton(
                                        { state.clearText() },
                                        Modifier.size(ButtonSize),
                                        Strings.commonClear(),
                                    )
                                if (hasReveal) {
                                    FlatIconButton(
                                        icon =
                                            if (revealed) MiuixSymbolIcons.Hide
                                            else MiuixSymbolIcons.Show,
                                        contentDescription =
                                            if (revealed) Strings.textFieldConceal()
                                            else Strings.textFieldReveal(),
                                        size = IconButtonSize.Medium,
                                        modifier = Modifier.size(ButtonSize),
                                        tint = colors.onSurfaceVariantSummary,
                                        onClick = { revealed = !revealed },
                                    )
                                }
                                trailingIcon?.invoke()
                            }
                        }),
                lineLimits = lineLimits,
            )
            if (showCompactPlaceholder) {
                val measured = with(LocalDensity.current) { trailingWidthPx.intValue.toDp() }
                val endPad =
                    when {
                        !hasEnds -> margin.width
                        measured > 0.dp -> measured
                        else ->
                            (if (hasReveal) ButtonSize else 0.dp) +
                                (if (trailingIcon != null) ButtonSize else 0.dp) +
                                (if (trailingIcon != null) margin.width
                                else margin.width - ButtonInset)
                    }
                SingleLinePlaceholder(
                    label,
                    textStyle,
                    placeholderColor,
                    Modifier.padding(
                        start =
                            margin.width +
                                if (leadingIcon != null) IconSize + ZetaSpacing.Sm else 0.dp,
                        top = margin.height,
                        end = endPad,
                    ),
                )
            }
        }
    }
    if (title == null) fieldBody(modifier.bringIntoViewRequester(bringIntoView))
    else
        Column(modifier.bringIntoViewRequester(bringIntoView)) {
            FieldLabel(
                title,
                Modifier.padding(horizontal = margin.width).padding(bottom = ZetaSpacing.Xs),
            )
            fieldBody(Modifier.fillMaxWidth())
        }
}

/** String 便捷重载：底层委托 `TextField(state: TextFieldState)`，仅在外部状态拒绝编辑时经两帧兜底同步保留光标。 */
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
    inputTransformation: InputTransformation? = null,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    trailingIcon: (@Composable () -> Unit)? = null,
    singleLine: Boolean = false,
    maxLines: Int = if (singleLine) 1 else Int.MAX_VALUE,
    minLines: Int = 1,
) {
    val state = remember { TextFieldState(initialText = value) }
    val bridge = remember { StringStateBridge(value) }
    var editSeq by remember { mutableIntStateOf(0) }
    val latestOnChange by rememberUpdatedState(onValueChange)
    val latestTransform by rememberUpdatedState(inputTransformation)
    val emitChange: (String) -> Unit = { next ->
        val expected = bridge.pending.lastOrNull() ?: bridge.lastProp
        if (next != expected) {
            bridge.pending.addLast(next)
            editSeq++
            latestOnChange(next)
        }
    }
    val syncTransform =
        remember(state) {
            InputTransformation {
                latestTransform?.run { transformInput() }
                emitChange(asCharSequence().toString())
            }
        }
    val latestValue by rememberUpdatedState(value)
    // 订阅 editSeq 变化以驱动下方 SideEffect 在 InputTransformation 提交后重新核对外部 value。
    val currentSeq = editSeq
    fun syncPreservingCursor(target: String) {
        if (state.text.toString() == target) return
        val cursor =
            (state.selection.end + (target.length - state.text.length)).coerceIn(0, target.length)
        state.edit {
            replace(0, length, target)
            selection = TextRange(cursor)
        }
    }
    SideEffect {
        if (currentSeq < 0) return@SideEffect
        if (value != bridge.lastProp) {
            bridge.lastProp = value
            val idx = bridge.pending.indexOf(value)
            when {
                idx >= 0 -> repeat(idx + 1) { bridge.pending.removeFirst() }
                bridge.pending.size > 1 -> bridge.pending.removeFirst()
                bridge.pending.isNotEmpty() -> {
                    bridge.pending.clear()
                    syncPreservingCursor(value)
                }
                state.text.toString() != value -> state.setTextAndPlaceCursorAtEnd(value)
            }
        } else if (bridge.pending.lastOrNull() == value) {
            bridge.pending.clear()
        }
    }
    LaunchedEffect(editSeq) {
        if (bridge.pending.isEmpty()) return@LaunchedEffect
        withFrameNanos {}
        withFrameNanos {}
        if (bridge.pending.isNotEmpty() && state.text.toString() != latestValue) {
            bridge.pending.clear()
            syncPreservingCursor(latestValue)
        }
    }
    LaunchedEffect(state) { snapshotFlow { state.text.toString() }.collect(emitChange) }
    TextField(
        state = state,
        modifier = modifier,
        title = title,
        label = label,
        enabled = enabled,
        compact = compact,
        leadingIcon = leadingIcon,
        password = password,
        showClearButton = showClearButton,
        inputTransformation = syncTransform,
        keyboardOptions = keyboardOptions,
        onKeyboardAction = keyboardActions.toActionHandler(keyboardOptions.imeAction),
        trailingIcon = trailingIcon,
        lineLimits =
            if (singleLine) TextFieldLineLimits.SingleLine
            else TextFieldLineLimits.MultiLine(minLines, maxLines),
    )
}

private class StringStateBridge(var lastProp: String) {
    val pending = ArrayDeque<String>()
}

/** 同步移除首尾空白，保持当前光标位置。 */
val TrimInputTransformation = InputTransformation {
    var lead = 0
    while (lead < length && charAt(lead).isWhitespace()) lead++
    if (lead > 0) delete(0, lead)
    var trail = length
    while (trail > 0 && charAt(trail - 1).isWhitespace()) trail--
    if (trail < length) delete(trail, length)
}

/** 同步移除首尾空白并转小写，保持当前光标位置。 */
val TrimLowercaseInputTransformation = InputTransformation {
    TrimInputTransformation.run { transformInput() }
    val sel = selection
    val s = asCharSequence().toString()
    val lower = s.lowercase()
    if (lower != s) {
        replace(0, length, lower)
        selection = TextRange(sel.start.coerceIn(0, length), sel.end.coerceIn(0, length))
    }
}

/** 同步限制最大字符长度（按 `clipChars` 安全截断），保持光标不越界。 */
fun maxLengthTransformation(max: Int) = InputTransformation {
    if (length > max) {
        val clipped = asCharSequence().toString().clipChars(max)
        if (clipped.length < length) delete(clipped.length, length)
    }
}

private val PasswordMask = OutputTransformation {
    if (length > 0) replace(0, length, "\u2022".repeat(length))
}

private fun KeyboardActions.toActionHandler(imeAction: ImeAction): KeyboardActionHandler? {
    val action =
        when (imeAction) {
            ImeAction.Done -> onDone
            ImeAction.Go -> onGo
            ImeAction.Next -> onNext
            ImeAction.Previous -> onPrevious
            ImeAction.Search -> onSearch
            ImeAction.Send -> onSend
            else -> onDone ?: onGo ?: onSearch ?: onSend
        } ?: return null
    return KeyboardActionHandler { performDefault ->
        action.invoke(
            object : KeyboardActionScope {
                override fun defaultKeyboardAction(imeAction: ImeAction) = performDefault()
            },
        )
    }
}

@Composable
internal fun FieldLabel(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        modifier,
        color = MiuixTheme.colorScheme.onBackgroundVariant,
        style = MiuixTheme.textStyles.footnote1,
    )
}

@Composable
private fun SingleLinePlaceholder(
    text: String,
    style: TextStyle,
    color: Color,
    modifier: Modifier = Modifier,
) {
    Text(
        text,
        modifier.semantics { hideFromAccessibility() },
        color = color,
        style = style,
        maxLines = 1,
        softWrap = false,
        overflow = TextOverflow.Ellipsis,
    )
}

private val CompactInsideMargin = DpSize(ZetaSpacing.Md, ZetaSpacing.Sm)
private val IconSize = IconButtonSize.Medium.icon
private val ButtonSize = IconButtonSize.Large.box
private val ButtonInset = (ButtonSize - IconSize) / 2
private val SearchPlaceholderModifier =
    Modifier.padding(
        start =
            SearchBarDefaults.LeadingIconStartPadding +
                IconSize +
                SearchBarDefaults.LeadingIconEndPadding,
        end = SearchBarDefaults.TrailingIconEndPadding,
    )

/** 轻量半透明陶瓷胶囊搜索栏。 */
@Composable
fun SearchField(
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
    elevated: Boolean = LocalInFloatingBar.current,
) {
    val handleCancel =
        onCancel
            ?: {
                onExpandedChange(false)
                onQueryChange("")
            }
    SearchBar(
        modifier = modifier.fillMaxWidth(),
        inputField = {
            SearchInputField(
                query,
                onQueryChange,
                expanded,
                onExpandedChange,
                label = label,
                onSearch = onSearch,
                color = color,
                elevated = elevated,
            )
        },
        outsideEndAction = {
            if (elevated)
                IconActionButton(
                    MiuixSymbolIcons.Close1,
                    cancelDescription,
                    Modifier.padding(start = ZetaSpacing.Sm),
                    elevated = true,
                    onClick = handleCancel,
                )
            else
                FlatIconButton(
                    MiuixSymbolIcons.Close1,
                    cancelDescription,
                    IconButtonSize.Medium,
                    Modifier.padding(start = ZetaSpacing.Xs),
                    onClick = handleCancel,
                )
        },
        expanded = expanded,
        onExpandedChange = onExpandedChange,
        content = {},
    )
}

/** 纯胶囊搜索输入框，[elevated] 时采用轻量半透明陶瓷胶囊（[solidCapsule]）+ `0.75dp` 定向高光描边。 */
@Composable
fun SearchInputField(
    query: String,
    onQueryChange: (String) -> Unit,
    expanded: Boolean,
    onExpandedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    label: String = "",
    onSearch: (String) -> Unit = onQueryChange,
    color: Color = Color.Unspecified,
    elevated: Boolean = LocalInFloatingBar.current,
) {
    val fallback =
        when {
            color != Color.Unspecified -> color
            LocalInPanelSurface.current -> MiuixTheme.colorScheme.tonalFill
            else -> MiuixTheme.colorScheme.surfaceContainerHigh
        }
    val showPlaceholder = query.isEmpty() && label.isNotEmpty()
    val fieldHeight =
        if (LocalDensity.current.fontScale > 1f) Modifier.heightIn(min = FloatingPillHeight)
        else Modifier.height(FloatingPillHeight)
    val fieldMod =
        fieldHeight
            .then(if (elevated) Modifier.solidCapsule(color, fallback) else Modifier)
            .semantics { if (showPlaceholder) contentDescription = label }
    Box(modifier.fillMaxWidth(), contentAlignment = Alignment.CenterStart) {
        InputField(
            query,
            onQueryChange,
            onSearch,
            expanded,
            onExpandedChange,
            fieldMod,
            label = "",
            color = if (elevated) Color.Transparent else fallback,
        )
        if (showPlaceholder) {
            val base = MiuixTheme.textStyles.main
            SingleLinePlaceholder(
                label,
                remember(base) {
                    base.copy(
                        fontSize = SearchBarDefaults.InputFieldFontSize,
                        fontWeight = ZetaFontWeight.Label,
                    )
                },
                MiuixTheme.colorScheme.fieldPlaceholder,
                SearchPlaceholderModifier,
            )
        }
    }
}
