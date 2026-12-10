package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.layout.IntrinsicMeasurable
import androidx.compose.ui.layout.IntrinsicMeasureScope
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.semantics.getTextLayoutResult
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.text
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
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
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.overflowFade
import kotlin.math.ceil
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassDialogDefaults
import top.yukonga.miuix.kmp.glass.glassDialogSurface
import top.yukonga.miuix.kmp.layout.DialogDefaults
import top.yukonga.miuix.kmp.layout.DialogMotion
import top.yukonga.miuix.kmp.layout.DialogSurfaceScope
import top.yukonga.miuix.kmp.material.isRuntimeShaderSupported
import top.yukonga.miuix.kmp.overlay.OverlayDialog
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 对话框外框圆角：与底部面板及聊天底栏统一为 32dp。 */
private val DialogCornerRadius = ZetaCorner.Sheet

/** 无毛玻璃或不支持着色器时的对话框架回退轮廓：使用连续曲率路径而非 `GlassShape` 默认的固定圆弧。 */
private val DialogFallbackShape = ContinuousRoundedShape(DialogCornerRadius)

/** 对话框外边距：左右 12dp、底距导航栏 8dp，与底部面板和输入浮岛同底对齐。 */
internal val DialogOutsideMargin = DpSize(CardGroupHorizontalPadding, BottomBarVerticalPadding)

/** 对话框内容左右与底部留白：16dp，与 32dp 外壳减 16dp 得到 16dp 按钮圆角严格同心，也与卡片行内边距一致。 */
val DialogContentPadding: Dp = CardRowHorizontalPadding

/** 标题、说明、按钮栏之间的竖向间距。 */
private val DialogBlockGap = 12.dp

/** 面板只留上下内边距，左右由各块自己缩进，这样自定义内容能铺满整宽、选项行按下时整行高亮。 */
private val PanelInsideMargin = DpSize(0.dp, DialogContentPadding)

/** 说明超过这么多行就左对齐：多行居中时每行起点参差，不好读。 */
private const val CenteredSummaryMaxLines = 2

/**
 * 玻璃对话框（基于 Miuix `OverlayDialog` + `glassDialogSurface`，模糊当前页面录下的背景
 * [LocalPageBackdrop]，无背景图或不支持着色器时退回 [ContinuousRoundedShape] 连续曲率实底），自上而下是：
 * - 标题 [title]：居中，最多两行，按标题方式断行（各行长度接近，末行不会只剩一两个字）。
 * - 可滚动区：说明 [summary]（见 [DialogSummaryText]）和自定义内容 [customContent]。面板放不下时只有这一块滚动，标题和按钮栏始终露着；
 *   自定义内容铺满面板整宽，里面的纵向懒加载列表必须自己限定最大高度。
 * - 按钮区 [content]：只放 [ButtonBar]，画成玻璃按钮。
 *
 * 点面板外或按返回调用 [onDismissRequest]，关不关由调用方改 [show] 决定。对话框要放在 Miuix `Scaffold` 之内才显示。
 */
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
    val backdrop = LocalPageBackdrop.current
    val fallbackColor = ClearGlass.panelFallbackColor()
    val material = ClearGlass.panelMaterial()
    val stroke = ClearGlass.stroke()
    val surface: @Composable DialogSurfaceScope.() -> Modifier =
        if (backdrop != null && isRuntimeShaderSupported()) {
            remember(backdrop, material, stroke, fallbackColor) {
                { glassDialogSurface(backdrop, material, stroke, fallbackColor).invoke(this) }
            }
        } else {
            remember(fallbackColor) {
                { Modifier.clip(DialogFallbackShape).background(fallbackColor) }
            }
        }
    OverlayDialog(
        show = show,
        modifier = modifier,
        backgroundColor = fallbackColor,
        onDismissRequest = onDismissRequest,
        outsideMargin = DialogOutsideMargin,
        insideMargin = PanelInsideMargin,
        cornerRadius = DialogCornerRadius,
        dimColor = GlassDialogDefaults.ScrimColor,
        motion = DialogMotion.Glass,
        surface = surface,
    ) {
        // 对话框里的内容不在顶/底栏里：清掉 LocalInGlassTopBar，不继承边栏的玻璃样式
        CompositionLocalProvider(
            LocalInGlassTopBar provides false,
            LocalPanelButtonCorner provides ZetaCorner.Card,
        ) {
            Column(
                Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(DialogBlockGap),
            ) {
                if (title != null) DialogTitle(title)
                if (summary != null || customContent != null) {
                    DialogScrollArea(summary, customContent)
                }
                Column(
                    Modifier.fillMaxWidth().padding(horizontal = DialogContentPadding),
                ) {
                    OnGlassPanel(content)
                }
            }
        }
    }
}

@Composable
private fun DialogTitle(title: String) {
    val styles = MiuixTheme.textStyles
    Text(
        text = title,
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = DialogContentPadding, end = DialogContentPadding, top = 4.dp),
        color = DialogDefaults.titleColor(),
        fontSize = styles.title4.fontSize,
        fontWeight = FontWeight.Medium,
        textAlign = TextAlign.Center,
        maxLines = 2,
        overflow = TextOverflow.Ellipsis,
        style = styles.main.copy(lineBreak = LineBreak.Heading),
    )
}

/** 说明和自定义内容：占剩下的高度但不撑满，超出时在这里纵向滚动，还有内容没露出来的一头渐隐。 */
@Composable
private fun ColumnScope.DialogScrollArea(
    summary: String?,
    customContent: (@Composable () -> Unit)?,
) {
    val scroll = rememberScrollState()
    Column(
        Modifier.weight(1f, fill = false)
            .fillMaxWidth()
            .overflowFade(scroll, Orientation.Vertical)
            .verticalScroll(scroll),
        verticalArrangement = Arrangement.spacedBy(DialogBlockGap),
    ) {
        if (summary != null) {
            DialogSummaryText(summary, Modifier.padding(horizontal = DialogContentPadding))
        }
        if (customContent != null) OnGlassPanel(customContent)
    }
}

/**
 * 对话框里的一段说明：body1 字号、说明色，宽度铺满（[modifier] 在外层，调用方用它给左右边距）。按普通段落断行；在可用宽度下排成一两行时居中，
 * 超过两行左对齐。对齐方式在排版前就按可用宽度量好，第一次画出来就是对的，不会先居中再跳到左边。
 */
@Composable
fun DialogSummaryText(text: String, modifier: Modifier = Modifier) {
    val styles = MiuixTheme.textStyles
    val style =
        styles.main.copy(fontSize = styles.body1.fontSize, color = DialogDefaults.summaryColor())
    val measurer = rememberTextMeasurer(cacheSize = 4)
    // 排版结果在测量时写入、绘制时读：换了文字或宽度只重画这一块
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
                        val result = laidOut.value ?: return@getTextLayoutResult false
                        results += result
                        true
                    }
                }
                .drawBehind { laidOut.value?.let { drawText(it) } },
        measurePolicy = policy,
    )
}

/** [DialogSummaryText] 的测量：在测量阶段按可用宽度排版，排出来不超过两行用居中，否则左对齐，所以第一帧的对齐就是对的；不用子组合，父布局问固有尺寸时也答得上来。 */
private class SummaryMeasurePolicy(
    private val text: String,
    private val style: TextStyle,
    private val measurer: TextMeasurer,
    private val laidOut: MutableState<TextLayoutResult?>,
) : MeasurePolicy {
    private fun Density.layoutAt(
        maxWidth: Int,
        direction: LayoutDirection,
        align: TextAlign,
    ): TextLayoutResult =
        measurer.measure(
            text,
            style.copy(textAlign = align),
            // 排版宽度固定为可用宽度：只给上限时一行字会按自身宽度排，居中就成了靠左
            constraints =
                if (maxWidth == Constraints.Infinity) Constraints()
                else Constraints.fixedWidth(maxWidth),
            layoutDirection = direction,
            density = this,
        )

    private fun Density.aligned(maxWidth: Int, direction: LayoutDirection): TextLayoutResult {
        val centered = layoutAt(maxWidth, direction, TextAlign.Center)
        return if (centered.lineCount > CenteredSummaryMaxLines) {
            layoutAt(maxWidth, direction, TextAlign.Start)
        } else {
            centered
        }
    }

    override fun MeasureScope.measure(
        measurables: List<Measurable>,
        constraints: Constraints,
    ): MeasureResult {
        val result = aligned(constraints.maxWidth, layoutDirection)
        laidOut.value = result
        val width = if (constraints.hasBoundedWidth) constraints.maxWidth else result.size.width
        return layout(
            constraints.constrainWidth(width),
            constraints.constrainHeight(result.size.height),
        ) {}
    }

    override fun IntrinsicMeasureScope.minIntrinsicWidth(
        measurables: List<IntrinsicMeasurable>,
        height: Int,
    ): Int =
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
    ): Int =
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
    ): Int = aligned(width, layoutDirection).size.height

    override fun IntrinsicMeasureScope.maxIntrinsicHeight(
        measurables: List<IntrinsicMeasurable>,
        width: Int,
    ): Int = aligned(width, layoutDirection).size.height
}

/**
 * 确认对话框：按钮栏是「取消」（[cancelText]，调用 [onDismissRequest]）和「确认」（[confirmText]，调用
 * [onConfirm]；[destructive] 时红字，否则主题色底）。点确认不会自己关，由调用方在回调里把 [show] 置为 false。
 *
 * 说明下面先放 [options]（[DialogOptionRow] 这类铺满整宽的行，不加边距，否则伸出去的高亮部分点不到），再放 [content]（左右缩进
 * [DialogContentPadding]）。
 */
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
    confirmEnabled: Boolean = true,
    destructive: Boolean = false,
    options: (@Composable () -> Unit)? = null,
    content: (@Composable () -> Unit)? = null,
) {
    PageDialog(
        show = show,
        onDismissRequest = onDismissRequest,
        modifier = modifier,
        title = title,
        summary = summary,
        customContent = rememberDialogExtras(options, content),
    ) {
        ButtonBar(
            ButtonBarAction(cancelText, onClick = onDismissRequest),
            ButtonBarAction(
                confirmText,
                enabled = confirmEnabled,
                role = if (destructive) ButtonRole.Destructive else ButtonRole.Primary,
                onClick = onConfirm,
            ),
        )
    }
}

/**
 * 只有一个关闭按钮（[closeText]，调用 [onDismissRequest]）的告知对话框；[content] 放在说明下面，左右缩进 [DialogContentPadding]。
 */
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
    PageDialog(
        show = show,
        onDismissRequest = onDismissRequest,
        modifier = modifier,
        title = title,
        summary = summary,
        customContent = rememberDialogExtras(null, content),
    ) {
        ButtonBar(ButtonBarAction(closeText, role = ButtonRole.Primary, onClick = onDismissRequest))
    }
}

/**
 * 把铺满整宽的 [options] 和缩进的 [content] 拼成对话框的自定义内容；两者都没有时返回 null，对话框里就没有这一块；按两者记住：调用方的 lambda
 * 没变时交出去的还是同一个，对话框外层重组时这块内容跳过重组。
 */
@Composable
private fun rememberDialogExtras(
    options: (@Composable () -> Unit)?,
    content: (@Composable () -> Unit)?,
): (@Composable () -> Unit)? =
    remember(options, content) {
        if (options == null && content == null) {
            null
        } else {
            { DialogExtras(options, content) }
        }
    }

@Composable
private fun DialogExtras(options: (@Composable () -> Unit)?, content: (@Composable () -> Unit)?) {
    Column(Modifier.fillMaxWidth()) {
        options?.invoke()
        if (content != null) {
            Column(Modifier.fillMaxWidth().padding(horizontal = DialogContentPadding)) { content() }
        }
    }
}

/** 输入框最多显示几行，再长就在框里滚动。 */
private const val InputDialogMaxLines = 5

/** 只填一项文字的确认对话框：说明下面一个带清除键的输入框（[label] 是框里的占位字），最多显示五行。每次打开都自动聚焦、弹出键盘，光标在已有文字末尾。 */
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
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
) {
    ConfirmDialog(
        show = show,
        title = title,
        summary = summary,
        confirmText = confirmText,
        onConfirm = onConfirm,
        onDismissRequest = onDismissRequest,
        modifier = modifier,
        confirmEnabled = confirmEnabled,
    ) {
        val focus = remember { FocusRequester() }
        TextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth().focusRequester(focus),
            label = label,
            showClearButton = true,
            keyboardOptions = keyboardOptions,
            maxLines = InputDialogMaxLines,
        )
        // 对话框内容刚挂上时输入框可能还接不了焦点（requestFocus 返回 false 或抛异常）：等一帧再试一次，还不行就不聚焦，不影响使用
        LaunchedEffect(show) {
            if (show && !tryFocus(focus)) {
                withFrameNanos {}
                tryFocus(focus)
            }
        }
    }
}

private fun tryFocus(focus: FocusRequester): Boolean = runCatching {
    focus.requestFocus()
}
    .getOrDefault(false)

/**
 * 对话框里带字段名的输入框：[title] 在框上方，左缘对齐框的外缘（和选项组小标题、[DialogOptionRow] 的标题同一条线）；框里的占位字只在给了 [hint]
 * 时有，不拿字段名顶替。其余参数原样交给 [TextField]。
 */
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
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
) {
    Column(modifier.fillMaxWidth()) {
        if (title != null) FieldLabel(title, Modifier.padding(bottom = 4.dp))
        TextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth(),
            label = hint.orEmpty(),
            enabled = enabled,
            password = password,
            showClearButton = showClearButton,
            keyboardOptions = keyboardOptions,
            keyboardActions = keyboardActions,
            singleLine = singleLine,
            maxLines = maxLines,
            minLines = minLines,
        )
    }
}

/** 放弃未保存改动的统一确认对话框：用于编辑页拦截返回时让用户确认是否丢弃修改。 */
@Composable
fun DiscardChangesDialog(show: Boolean, onDiscard: () -> Unit, onDismiss: () -> Unit) {
    ConfirmDialog(
        show = show,
        title = Strings.setupClaudeDiscardTitle(),
        summary = null,
        confirmText = Strings.setupClaudeDiscard(),
        destructive = true,
        onConfirm = onDiscard,
        onDismissRequest = onDismiss,
    )
}
