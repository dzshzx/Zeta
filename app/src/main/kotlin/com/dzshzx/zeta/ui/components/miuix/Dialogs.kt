package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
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
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassDialog
import top.yukonga.miuix.kmp.layout.DialogDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 页面上的对话框：Miuix 的玻璃对话框（HyperOS 4），模糊的是当前页面录下的背景（见 MiuixBlur.kt）。
// 要放在 MiuixPage 的 dialogs 里，或 MiuixPageScaffold 内容里和列表并排；不放进列表项，否则列表项滚出屏幕时对话框跟着没了。
// 自己的内容放 customContent（在说明和按钮栏之间）：面板不够高时说明和它一起滚动，标题和按钮栏始终看得见。content 只放按钮栏（ButtonBar）。
// 所以内容里不再套 verticalScroll、不各自限高；内容里的 LazyColumn 放在这层滚动里必须给高度上限，否则 Compose 量不出高度会报错。
// 面板左右不留白，标题、说明、按钮栏和内容各自留 DialogContentPadding：内容里的行（确认弹层的选项）能铺满整宽、按下时整行高亮。

/** 对话框内容的左右留白，和标题、说明对齐（Miuix 对话框的内边距）。 */
val DialogContentPadding = DialogDefaults.insideMargin.width

/**
 * 带页面毛玻璃的对话框：[customContent] 是自己的内容，[content] 放按钮栏（ButtonBar）。标题照 Miuix 对话框的样子居中；说明一两行居中、更长时左对齐（见
 * [DialogSummaryText]），调用处不用为了左对齐把说明挪进 [customContent]。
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
        show = show,
        onDismissRequest = onDismissRequest,
        backdrop = LocalPageBackdrop.current,
        modifier = modifier,
        insideMargin = DpSize(0.dp, DialogDefaults.insideMargin.height),
    ) {
        Column(Modifier.fillMaxWidth()) {
            if (title != null) DialogTitle(title)
            if (summary != null || customContent != null) {
                val scroll = rememberScrollState()
                Column(
                    Modifier.weight(1f, fill = false)
                        .overflowFade(scroll, Orientation.Vertical)
                        .verticalScroll(scroll),
                ) {
                    if (summary != null) {
                        DialogSummaryText(
                            summary,
                            Modifier.padding(horizontal = DialogContentPadding)
                                .padding(bottom = 12.dp),
                        )
                    }
                    customContent?.let { OnGlassPanel(it) }
                }
            }
            Box(Modifier.padding(horizontal = DialogContentPadding).padding(top = 12.dp)) {
                OnGlassPanel(content)
            }
        }
    }
}

/** 对话框的标题：居中、title4 字号、中粗，照 Miuix 对话框自己画的样子。 */
@Composable
private fun DialogTitle(text: String) {
    Text(
        text = text,
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = DialogContentPadding)
                .padding(bottom = 12.dp),
        fontSize = MiuixTheme.textStyles.title4.fontSize,
        fontWeight = FontWeight.Medium,
        textAlign = TextAlign.Center,
        color = DialogDefaults.titleColor(),
        maxLines = 2,
        overflow = TextOverflow.Ellipsis,
        // 标题短，折行时各行排得一样长，不让最后一行只剩一两个字（「吗？」）
        style = MiuixTheme.textStyles.main.copy(lineBreak = LineBreak.Heading),
    )
}

/** 说明排出来不超过几行时居中（照 Miuix），再多就左对齐。 */
private const val CenteredSummaryMaxLines = 2

/**
 * 对话框里的一段说明：字号、颜色照 Miuix 对话框的说明（body1）。按普通段落断行；排出来一两行时居中，超过两行左对齐（居中的多行字每行起点不齐，难读）。 [PageDialog] 的
 * summary 就用它；customContent 里另起的一段说明（排在别的内容后面的）也用它，左右边距由 [modifier] 给。
 */
@Composable
fun DialogSummaryText(text: String, modifier: Modifier = Modifier) {
    val style =
        MiuixTheme.textStyles.main.copy(
            fontSize = MiuixTheme.textStyles.body1.fontSize,
            color = DialogDefaults.summaryColor(),
        )
    val measurer = rememberTextMeasurer()
    BoxWithConstraints(modifier.fillMaxWidth()) {
        val width = constraints.maxWidth
        // 行数和对齐无关，先按可用宽度量一遍再定对齐，不用画出来再改
        val lines =
            remember(text, style, width) {
                measurer.measure(text, style, constraints = Constraints(maxWidth = width)).lineCount
            }
        Text(
            text = text,
            modifier = Modifier.fillMaxWidth(),
            textAlign = if (lines <= CenteredSummaryMaxLines) TextAlign.Center else TextAlign.Start,
            style = style,
        )
    }
}

/**
 * 确认对话框：取消 + 确认。确认是主操作（主题色）；[destructive] 时确认画成红色。点取消和点外面、按返回一样走 [onDismissRequest]。 [content]
 * 是说明下面的额外内容（放进 customContent，已留好左右边距）。[options] 放对话框选项行（DialogOptionRow），在 [content]
 * 上面、铺满面板整宽：留了边距的容器会把伸出去的部分点不到，所以选项行不能放进 [content]。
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
        customContent = optionsThenPadded(options, content),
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

/** 只有一个关闭按钮的告知对话框。 */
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
        customContent = padded(content),
    ) {
        ButtonBar(
            ButtonBarAction(closeText, role = ButtonRole.Primary, onClick = onDismissRequest),
        )
    }
}

/** 说明下面的额外内容：左右留出 [DialogContentPadding]。 */
private fun padded(content: (@Composable () -> Unit)?): (@Composable () -> Unit)? = content?.let {
    { Box(Modifier.padding(horizontal = DialogContentPadding)) { it() } }
}

/** 先放铺满整宽的 [options]（选项行），再放留好左右边距的 [content]；两样都没有时是 null。 */
private fun optionsThenPadded(
    options: (@Composable () -> Unit)?,
    content: (@Composable () -> Unit)?,
): (@Composable () -> Unit)? =
    if (options == null) padded(content)
    else {
        {
            Column(Modifier.fillMaxWidth()) {
                options()
                padded(content)?.invoke()
            }
        }
    }

/** 单行输入对话框的输入框最多几行，再长就在框里滚动。 */
private const val TextInputMaxLines = 5

/**
 * 单行输入对话框：取消 + 确认，[label] 是输入框里的提示。打开时输入框自动聚焦、弹出键盘，光标在已有文字的末尾。搭在 [ConfirmDialog] 上， 输入框是光标由 Zeta 管的
 * [TextField]（带清除键，最多 [TextInputMaxLines] 行），上面离说明 8dp。
 */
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
        LaunchedEffect(show, focus) { if (show) runCatching { focus.requestFocus() } }
        TextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.padding(top = 8.dp).fillMaxWidth().focusRequester(focus),
            label = label,
            showClearButton = true,
            keyboardOptions = keyboardOptions,
            maxLines = TextInputMaxLines,
        )
    }
}

/**
 * 对话框里的一个输入框：[title] 在框上方说明填什么，对齐框的外缘；框里的占位字是 [hint]（举个例子、写格式；不给就不显示，不拿 [title] 再写一遍）， 默认单行。其余参数见
 * [TextField]。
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
    // 字段名和对话框里别的标签（选项组的小标题、开关和单选行的标题）同一条左缘，即框的外缘。
    // 不用 TextField 自己的 title：那个缩进到框里的字，是编辑页上为了和分组小标题对齐
    Column(modifier.fillMaxWidth()) {
        if (title != null) FieldLabel(title, Modifier.padding(bottom = 4.dp))
        TextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth(),
            label = hint.orEmpty(),
            enabled = enabled,
            singleLine = singleLine,
            minLines = minLines,
            maxLines = maxLines,
            showClearButton = showClearButton,
            password = password,
            keyboardOptions = keyboardOptions,
            keyboardActions = keyboardActions,
        )
    }
}
