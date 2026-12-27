package com.dzshzx.zeta.ui.components.miuix

import android.view.WindowInsetsController
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.InputTransformation
import androidx.compose.foundation.text.input.KeyboardActionHandler
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.IntrinsicMeasurable
import androidx.compose.ui.layout.IntrinsicMeasureScope
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.getTextLayoutResult
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.text
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.LineBreak
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.constrainWidth
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogWindowProvider
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.OverflowFadeMaxLength
import com.dzshzx.zeta.ui.components.PanelBringIntoViewBottomClearance
import com.dzshzx.zeta.ui.components.ProvideScrollEdgeBringIntoView
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.overflowFade
import kotlin.math.ceil
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.layout.DialogDefaults
import top.yukonga.miuix.kmp.layout.DialogSurfaceScope
import top.yukonga.miuix.kmp.overlay.OverlayDialog
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val DialogCornerRadius = ZetaCorner.Sheet
internal val DialogOutsideMargin = DpSize(ZetaSpacing.Md, ZetaSpacing.Sm)
val DialogContentPadding: Dp = CardRowHorizontalPadding
private val DialogBlockGap = ZetaSpacing.Md
private val PanelInsideMargin = DpSize(0.dp, DialogContentPadding)

/** 上游 Miuix PR #534 临时薄垫片（`0.9.5-rc06` 尚未包含）：为 `WindowDialog` 同步系统状态栏/导航栏明暗。 */
@Composable
internal fun SyncDialogSystemBarsAppearance() {
    val isLight = MiuixTheme.colorScheme.background.luminance() >= 0.5f
    val view = LocalView.current
    SideEffect {
        val window = (view.parent as? DialogWindowProvider)?.window ?: return@SideEffect
        window.isNavigationBarContrastEnforced = false
        val mask =
            WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or
                WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS
        window.insetsController?.setSystemBarsAppearance(if (isLight) mask else 0, mask)
    }
}

/** 轻量半透明陶瓷对话框（基于 Miuix `OverlayDialog` + [solidPanelSurface] 32dp 原生超椭圆 + `0.75dp` 定向高光描边）。 */
@Composable
fun PageDialog(
    show: Boolean,
    onDismissRequest: () -> Unit,
    modifier: Modifier = Modifier,
    title: String? = null,
    summary: String? = null,
    customContent: (@Composable () -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val latestShow by rememberUpdatedState(show)
    val latestDismiss by rememberUpdatedState(onDismissRequest)
    val guardedDismiss: () -> Unit = remember { { if (latestShow) latestDismiss() } }
    val fill = SolidSurface.panelFill()
    val stroke = SolidSurface.panelStrokeColor()
    val surface: @Composable DialogSurfaceScope.() -> Modifier =
        remember(fill, stroke) { { Modifier.solidPanelSurface(DialogCornerRadius, fill, stroke) } }
    OverlayDialog(
        show = show,
        modifier = modifier.pointerInput(show) { if (!show) swallowAll() },
        onDismissRequest = guardedDismiss,
        outsideMargin = DialogOutsideMargin,
        insideMargin = PanelInsideMargin,
        cornerRadius = DialogCornerRadius,
        dimColor = MiuixTheme.colorScheme.windowDimming,
        surface = surface,
    ) {
        CompositionLocalProvider(
            LocalInFloatingBar provides false,
            LocalPanelButtonCorner provides ZetaCorner.Card,
        ) {
            Column(
                Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(DialogBlockGap),
            ) {
                if (title != null) {
                    val styles = MiuixTheme.textStyles
                    Text(
                        text = title,
                        modifier =
                            Modifier.fillMaxWidth()
                                .padding(
                                    start = DialogContentPadding,
                                    end = DialogContentPadding,
                                    top = ZetaSpacing.Xs,
                                )
                                .semantics { heading() },
                        color = DialogDefaults.titleColor(),
                        fontSize = styles.title4.fontSize,
                        fontWeight = ZetaFontWeight.DialogTitle,
                        textAlign = TextAlign.Center,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        style = styles.main.copy(lineBreak = LineBreak.Heading),
                    )
                }
                if (summary != null || customContent != null) {
                    val parentBringSpec = LocalBringIntoViewSpec.current
                    val scroll = rememberScrollState()
                    ProvideScrollEdgeBringIntoView(
                        scrollState = scroll,
                        topClearance = OverflowFadeMaxLength,
                        bottomClearance = PanelBringIntoViewBottomClearance,
                    ) {
                        Column(
                            Modifier.weight(1f, fill = false)
                                .fillMaxWidth()
                                .overflowFade(scroll)
                                .verticalScroll(scroll)
                                .padding(bottom = ZetaSpacing.Xs),
                            verticalArrangement = Arrangement.spacedBy(DialogBlockGap),
                        ) {
                            CompositionLocalProvider(
                                LocalBringIntoViewSpec provides parentBringSpec,
                            ) {
                                if (summary != null)
                                    DialogSummaryText(
                                        summary,
                                        Modifier.padding(horizontal = DialogContentPadding),
                                    )
                                if (customContent != null) InPanelSurface(customContent)
                            }
                        }
                    }
                }
                Column(Modifier.fillMaxWidth().padding(horizontal = DialogContentPadding)) {
                    InPanelSurface(content)
                }
            }
        }
    }
}

/** 对话框说明文案：1–2 行居中，超过两行左对齐，排版前一次量准不跳动。 */
@Composable
fun DialogSummaryText(text: String, modifier: Modifier = Modifier) {
    val styles = MiuixTheme.textStyles
    val style =
        styles.main.copy(fontSize = styles.body1.fontSize, color = DialogDefaults.summaryColor())
    val measurer = rememberTextMeasurer(cacheSize = 4)
    val laidOut = remember { mutableStateOf<TextLayoutResult?>(null) }
    val policy =
        remember(text, style, measurer) { SummaryMeasurePolicy(text, style, measurer, laidOut) }
    Layout(
        modifier =
            modifier
                .fillMaxWidth()
                .semantics {
                    this.text = AnnotatedString(text)
                    getTextLayoutResult { results ->
                        laidOut.value?.let {
                            results += it
                            true
                        } ?: false
                    }
                }
                .drawBehind { laidOut.value?.let { drawText(it) } },
        measurePolicy = policy,
    )
}

private class SummaryMeasurePolicy(
    private val text: String,
    private val style: TextStyle,
    private val measurer: TextMeasurer,
    private val laidOut: MutableState<TextLayoutResult?>,
) : MeasurePolicy {
    private fun Density.layoutAt(
        maxWidth: Int,
        dir: LayoutDirection,
        align: TextAlign,
    ): TextLayoutResult =
        measurer.measure(
            text,
            style.copy(textAlign = align),
            constraints =
                if (maxWidth == Constraints.Infinity) Constraints()
                else Constraints.fixedWidth(maxWidth),
            layoutDirection = dir,
            density = this,
        )

    private fun Density.aligned(maxWidth: Int, dir: LayoutDirection): TextLayoutResult =
        layoutAt(maxWidth, dir, TextAlign.Center).let {
            if (it.lineCount > 2) layoutAt(maxWidth, dir, TextAlign.Start) else it
        }

    override fun MeasureScope.measure(
        measurables: List<Measurable>,
        constraints: Constraints,
    ): MeasureResult {
        val result = aligned(constraints.maxWidth, layoutDirection).also { laidOut.value = it }
        val w = if (constraints.hasBoundedWidth) constraints.maxWidth else result.size.width
        return layout(
            constraints.constrainWidth(w),
            constraints.constrainHeight(result.size.height),
        ) {}
    }

    override fun IntrinsicMeasureScope.minIntrinsicWidth(
        measurables: List<IntrinsicMeasurable>,
        height: Int,
    ) =
        ceil(
                layoutAt(Constraints.Infinity, layoutDirection, TextAlign.Start)
                    .multiParagraph
                    .intrinsics
                    .minIntrinsicWidth,
            )
            .toInt()

    override fun IntrinsicMeasureScope.maxIntrinsicWidth(
        measurables: List<IntrinsicMeasurable>,
        height: Int,
    ) =
        ceil(
                layoutAt(Constraints.Infinity, layoutDirection, TextAlign.Start)
                    .multiParagraph
                    .intrinsics
                    .maxIntrinsicWidth,
            )
            .toInt()

    override fun IntrinsicMeasureScope.minIntrinsicHeight(
        measurables: List<IntrinsicMeasurable>,
        width: Int,
    ) = aligned(width, layoutDirection).size.height

    override fun IntrinsicMeasureScope.maxIntrinsicHeight(
        measurables: List<IntrinsicMeasurable>,
        width: Int,
    ) = aligned(width, layoutDirection).size.height
}

@Composable
fun ConfirmDialog(
    show: Boolean,
    title: String?,
    summary: String?,
    confirmText: String,
    onConfirm: () -> Unit,
    onDismissRequest: () -> Unit,
    modifier: Modifier = Modifier,
    cancelText: String = Strings.commonCancel(),
    secondaryText: String? = null,
    onSecondary: (() -> Unit)? = null,
    secondaryEnabled: Boolean = true,
    confirmEnabled: Boolean = true,
    destructive: Boolean = false,
    options: (@Composable () -> Unit)? = null,
    content: (@Composable () -> Unit)? = null,
) {
    val latestShow by rememberUpdatedState(show)
    val latestConfirm by rememberUpdatedState(onConfirm)
    val latestDismiss by rememberUpdatedState(onDismissRequest)
    val latestSecondary by rememberUpdatedState(onSecondary)
    val guardedConfirm: () -> Unit = remember { { if (latestShow) latestConfirm() } }
    val guardedDismiss: () -> Unit = remember { { if (latestShow) latestDismiss() } }
    val hasSecondary = onSecondary != null
    val guardedSecondary: (() -> Unit)? =
        remember(hasSecondary) {
            if (hasSecondary) {
                { if (latestShow) latestSecondary?.invoke() }
            } else {
                null
            }
        }
    PageDialog(
        show,
        guardedDismiss,
        modifier,
        title,
        summary,
        rememberDialogExtras(options, content),
    ) {
        ConfirmButtonBar(
            confirmText,
            guardedConfirm,
            guardedDismiss,
            cancelText,
            secondaryText,
            guardedSecondary,
            secondaryEnabled,
            confirmEnabled,
            destructive = destructive,
        )
    }
}

@Composable
internal fun ConfirmButtonBar(
    confirmText: String,
    onConfirm: () -> Unit,
    onDismissRequest: () -> Unit,
    cancelText: String = Strings.commonCancel(),
    secondaryText: String? = null,
    onSecondary: (() -> Unit)? = null,
    secondaryEnabled: Boolean = true,
    confirmEnabled: Boolean = true,
    cancelEnabled: Boolean = true,
    destructive: Boolean = false,
) {
    ButtonBar(
        ButtonBarAction(cancelText, enabled = cancelEnabled, onClick = onDismissRequest),
        if (secondaryText != null && onSecondary != null)
            ButtonBarAction(secondaryText, enabled = secondaryEnabled, onClick = onSecondary)
        else null,
        ButtonBarAction(
            confirmText,
            enabled = confirmEnabled,
            role = if (destructive) ButtonRole.Destructive else ButtonRole.Primary,
            onClick = onConfirm,
        ),
    )
}

@Composable
fun NoticeDialog(
    show: Boolean,
    title: String?,
    summary: String?,
    onDismissRequest: () -> Unit,
    modifier: Modifier = Modifier,
    closeText: String = Strings.commonClose(),
    content: (@Composable () -> Unit)? = null,
) {
    val latestShow by rememberUpdatedState(show)
    val latestDismiss by rememberUpdatedState(onDismissRequest)
    val guardedDismiss: () -> Unit = remember { { if (latestShow) latestDismiss() } }
    PageDialog(
        show,
        guardedDismiss,
        modifier,
        title,
        summary,
        rememberDialogExtras(null, content),
    ) {
        ButtonBar(ButtonBarAction(closeText, role = ButtonRole.Primary, onClick = guardedDismiss))
    }
}

@Composable
private fun rememberDialogExtras(
    options: (@Composable () -> Unit)?,
    content: (@Composable () -> Unit)?,
): (@Composable () -> Unit)? =
    remember(options, content) {
        if (options == null && content == null) null
        else
            ({
                Column(Modifier.fillMaxWidth()) {
                    options?.invoke()
                    if (content != null)
                        Column(Modifier.fillMaxWidth().padding(horizontal = DialogContentPadding)) {
                            content()
                        }
                }
            })
    }

private const val InputDialogMaxLines = 5

@Composable
fun TextInputDialog(
    show: Boolean,
    title: String?,
    state: TextFieldState,
    confirmText: String,
    onConfirm: () -> Unit,
    onDismissRequest: () -> Unit,
    modifier: Modifier = Modifier,
    summary: String? = null,
    label: String = "",
    confirmEnabled: Boolean = true,
    inputTransformation: InputTransformation? = null,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
) {
    ConfirmDialog(
        show,
        title,
        summary,
        confirmText,
        onConfirm,
        onDismissRequest,
        modifier,
        confirmEnabled = confirmEnabled,
    ) {
        val focus = rememberFocusOnOpen(show)
        TextField(
            state = state,
            modifier = Modifier.fillMaxWidth().focusRequester(focus),
            label = label,
            showClearButton = true,
            inputTransformation = inputTransformation,
            keyboardOptions = keyboardOptions,
            lineLimits = TextFieldLineLimits.MultiLine(maxHeightInLines = InputDialogMaxLines),
        )
    }
}

@Composable
fun TextInputDialog(
    show: Boolean,
    title: String?,
    value: String,
    onValueChange: (String) -> Unit,
    confirmText: String,
    onConfirm: () -> Unit,
    onDismissRequest: () -> Unit,
    modifier: Modifier = Modifier,
    summary: String? = null,
    label: String = "",
    confirmEnabled: Boolean = true,
    inputTransformation: InputTransformation? = null,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
) {
    ConfirmDialog(
        show,
        title,
        summary,
        confirmText,
        onConfirm,
        onDismissRequest,
        modifier,
        confirmEnabled = confirmEnabled,
    ) {
        val focus = rememberFocusOnOpen(show)
        TextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth().focusRequester(focus),
            label = label,
            showClearButton = true,
            inputTransformation = inputTransformation,
            keyboardOptions = keyboardOptions,
            maxLines = InputDialogMaxLines,
        )
    }
}

@Composable
private fun rememberFocusOnOpen(show: Boolean): FocusRequester {
    val focus = remember { FocusRequester() }
    LaunchedEffect(show) {
        if (show && !runCatching { focus.requestFocus() }.getOrDefault(false)) {
            withFrameNanos {}
            runCatching { focus.requestFocus() }
        }
    }
    return focus
}

@Composable
fun DialogTextField(
    state: TextFieldState,
    modifier: Modifier = Modifier,
    title: String? = null,
    hint: String? = null,
    enabled: Boolean = true,
    singleLine: Boolean = true,
    minLines: Int = 1,
    maxLines: Int = if (singleLine) 1 else Int.MAX_VALUE,
    showClearButton: Boolean = false,
    password: Boolean = false,
    inputTransformation: InputTransformation? = null,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    onKeyboardAction: KeyboardActionHandler? = null,
) {
    Column(modifier.fillMaxWidth()) {
        if (title != null) FieldLabel(title, Modifier.padding(bottom = ZetaSpacing.Xs))
        TextField(
            state = state,
            modifier = Modifier.fillMaxWidth(),
            label = hint.orEmpty(),
            enabled = enabled,
            password = password,
            showClearButton = showClearButton,
            inputTransformation = inputTransformation,
            keyboardOptions = keyboardOptions,
            onKeyboardAction = onKeyboardAction,
            lineLimits =
                if (singleLine) TextFieldLineLimits.SingleLine
                else TextFieldLineLimits.MultiLine(minLines, maxLines),
        )
    }
}

@Composable
fun DialogTextField(
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    title: String? = null,
    hint: String? = null,
    enabled: Boolean = true,
    singleLine: Boolean = true,
    minLines: Int = 1,
    maxLines: Int = if (singleLine) 1 else Int.MAX_VALUE,
    showClearButton: Boolean = false,
    password: Boolean = false,
    inputTransformation: InputTransformation? = null,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
) {
    Column(modifier.fillMaxWidth()) {
        if (title != null) FieldLabel(title, Modifier.padding(bottom = ZetaSpacing.Xs))
        TextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth(),
            label = hint.orEmpty(),
            enabled = enabled,
            password = password,
            showClearButton = showClearButton,
            inputTransformation = inputTransformation,
            keyboardOptions = keyboardOptions,
            keyboardActions = keyboardActions,
            singleLine = singleLine,
            maxLines = maxLines,
            minLines = minLines,
        )
    }
}

@Composable
fun DiscardChangesDialog(show: Boolean, onDiscard: () -> Unit, onDismiss: () -> Unit) {
    ConfirmDialog(
        show = show,
        title = Strings.setupHarnessDiscardTitle(),
        summary = null,
        confirmText = Strings.setupHarnessDiscard(),
        destructive = true,
        onConfirm = onDiscard,
        onDismissRequest = onDismiss,
    )
}
