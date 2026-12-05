package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.LineBreak
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassDialog
import top.yukonga.miuix.kmp.layout.DialogDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 对话框内容左右的留白：标题、说明、按钮栏都缩进这么多，铺满整宽的选项行在行内自己缩进同样的距离。 */
val DialogContentPadding: Dp = DialogDefaults.insideMargin.width

/** 标题、说明、按钮栏之间的竖向间距。 */
private val DialogBlockGap = 12.dp

/** 面板只留上下内边距，左右由各块自己缩进，这样自定义内容能铺满整宽、选项行按下时整行高亮。 */
private val PanelInsideMargin = DpSize(0.dp, DialogDefaults.insideMargin.height)

/** 说明超过这么多行就左对齐：多行居中时每行起点参差，不好读。 */
private const val CenteredSummaryMaxLines = 2

/**
 * 玻璃对话框（Miuix `GlassDialog`，模糊当前页面录下的背景 [LocalPageBackdrop]），自上而下是：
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
    GlassDialog(
        onDismissRequest = onDismissRequest,
        show = show,
        backdrop = LocalPageBackdrop.current,
        modifier = modifier,
        insideMargin = PanelInsideMargin,
    ) {
        Column(Modifier.fillMaxWidth()) {
            if (title != null) DialogTitle(title)
            if (summary != null || customContent != null) {
                DialogScrollArea(summary, customContent)
            }
            Column(
                Modifier.fillMaxWidth()
                    .padding(horizontal = DialogContentPadding)
                    .padding(top = DialogBlockGap),
            ) {
                OnGlassPanel(content)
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
                .padding(horizontal = DialogContentPadding)
                .padding(bottom = DialogBlockGap),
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
    ) {
        if (summary != null) {
            DialogSummaryText(
                summary,
                Modifier.padding(horizontal = DialogContentPadding)
                    .padding(bottom = DialogBlockGap),
            )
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
    val style = styles.main.copy(fontSize = styles.body1.fontSize)
    val color = DialogDefaults.summaryColor()
    val measurer = rememberTextMeasurer(cacheSize = 4)
    BoxWithConstraints(modifier.fillMaxWidth()) {
        val width = constraints.maxWidth
        val lines =
            remember(text, style, width, measurer) {
                measurer.measure(text, style, constraints = Constraints(maxWidth = width)).lineCount
            }
        Text(
            text = text,
            modifier = Modifier.fillMaxWidth(),
            color = color,
            textAlign = if (lines > CenteredSummaryMaxLines) TextAlign.Start else TextAlign.Center,
            style = style,
        )
    }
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
        customContent = dialogExtras(options, content),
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
        customContent = dialogExtras(null, content),
    ) {
        ButtonBar(ButtonBarAction(closeText, role = ButtonRole.Primary, onClick = onDismissRequest))
    }
}

/** 把铺满整宽的 [options] 和缩进的 [content] 拼成对话框的自定义内容；两者都没有时返回 null，对话框里就没有这一块。 */
private fun dialogExtras(
    options: (@Composable () -> Unit)?,
    content: (@Composable () -> Unit)?,
): (@Composable () -> Unit)? {
    if (options == null && content == null) return null
    return {
        Column(Modifier.fillMaxWidth()) {
            options?.invoke()
            if (content != null) {
                Column(Modifier.fillMaxWidth().padding(horizontal = DialogContentPadding)) {
                    content()
                }
            }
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
            modifier = Modifier.fillMaxWidth().padding(top = 8.dp).focusRequester(focus),
            label = label,
            showClearButton = true,
            keyboardOptions = keyboardOptions,
            maxLines = InputDialogMaxLines,
        )
        // 对话框内容此时已挂上；节点还没准备好接焦点时 requestFocus 会抛异常，这时不聚焦也不影响使用
        LaunchedEffect(show) { if (show) runCatching { focus.requestFocus() } }
    }
}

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
