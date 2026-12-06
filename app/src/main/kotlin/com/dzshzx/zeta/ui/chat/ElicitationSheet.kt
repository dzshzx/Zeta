package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ElicitField
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.FieldLabel
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.TextTag
import top.yukonga.miuix.kmp.basic.TextFieldDefaults

/**
 * 回应一个 MCP 表单：请求、action（accept、decline、cancel）、各项输入框里的字（网址模式和拒绝时为 null），
 * 核心说填得不对的各项交给最后的回调（表单留着改了再交）。
 */
typealias ElicitAnswer =
    (ElicitationRequest, String, Map<String, List<String>>?, (Map<String, String>) -> Unit) -> Unit

/**
 * MCP 服务器的 elicitation，和终端版一样两种：表单（按 schema 逐项填，交给核心校验）和网址（去网页上做，点“打开网页”算同意）。
 * 表单内所有字段统一字段名样式，必填项未填满时「提交」置灰；“拒绝”交回 decline，停止这一轮时由核心交回 cancel。
 */
@Composable
fun ElicitationSheet(
    visible: Boolean,
    request: ElicitationRequest,
    onElicit: ElicitAnswer,
    onMinimize: (() -> Unit)? = null,
) {
    val uris = LocalUriHandler.current
    val values =
        remember(request.requestId) {
            mutableStateMapOf<String, List<String>>().apply {
                request.fields.forEach { put(it.key, it.default) }
            }
        }
    var errors by remember(request.requestId) { mutableStateOf<Map<String, String>>(emptyMap()) }
    val url = request.url
    val canSubmit =
        url != null ||
            request.fields.all { !it.required || isElicitFieldFilled(it, values[it.key].orEmpty()) }
    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.chatDecline(),
                    onClick = { onElicit(request, "decline", null) {} },
                ),
                ButtonBarAction(
                    if (url != null) Strings.chatOpenWebPage() else Strings.chatSubmit(),
                    enabled = canSubmit,
                    role = ButtonRole.Primary,
                    onClick = {
                        if (url != null)
                            openUrl(uris, url).also { onElicit(request, "accept", null) {} }
                        else onElicit(request, "accept", values.toMap()) { errors = it }
                    },
                ),
            )
        },
    ) {
        request.message.ifBlank { null }?.let { DialogSummaryText(it) }
        url?.let { UrlLine(it) }
        request.fields.forEach { field ->
            ElicitInput(field, values[field.key].orEmpty(), errors[field.key]) {
                values[field.key] = it
                errors = errors - field.key
            }
        }
    }
}

/** 必填项是否已填写：开关视为始终有值（默认 false）；其余至少有一个非空白值。 */
private fun isElicitFieldFilled(field: ElicitField, value: List<String>): Boolean =
    field.kind == ElicitField.Kind.Toggle || value.any { it.isNotBlank() }

/** 网址模式下要打开的网址，小字显示在说明下面。 */
@Composable
private fun UrlLine(url: String) {
    SmallNote(url)
}

/** 用浏览器打开 [url]（MCP 表单的网址、MCP 面板的登录页）；没有能打开的应用时不做什么，用户还能复制网址自己去开。 */
internal fun openUrl(uris: UriHandler, url: String) {
    runCatching { uris.openUri(url) }
}

/** 表单里的一项。[value] 是输入框里的字（多选是选中的值，开关是 "true"/"false"），[error] 是校验没过的说明。 */
@Composable
private fun ElicitInput(
    field: ElicitField,
    value: List<String>,
    error: String?,
    onChange: (List<String>) -> Unit,
) {
    val title = field.title + if (field.required) " *" else ""
    val summary =
        listOfNotNull(field.description.ifBlank { null }, error).joinToString("\n").ifBlank { null }
    when (field.kind) {
        ElicitField.Kind.Toggle ->
            GlassSectionCard {
                DialogOptionRow(
                    title = title,
                    summary = summary,
                    checked = value.firstOrNull() == "true",
                    onCheckedChange = { onChange(listOf(it.toString())) },
                    kind = DialogOptionKind.Switch,
                )
            }
        ElicitField.Kind.Single,
        ElicitField.Kind.Multi -> {
            val multi = field.kind == ElicitField.Kind.Multi
            Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                // 单选/多选字段与文本/数字字段共用 FieldLabel，保持同一张表单内字段标题风格完全一致
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    FieldLabel(title)
                    if (multi) TextTag(Strings.composerQuestionMultiHint())
                }
                if (summary != null) SmallNote(summary, error = error != null)
                GlassSectionCard { ChoiceRows(field, value, onChange) }
            }
        }
        else -> {
            DialogTextField(
                value = value.firstOrNull().orEmpty(),
                onValueChange = { onChange(listOf(it)) },
                title = title,
                hint = field.description.ifBlank { null },
                keyboardOptions = KeyboardOptions(keyboardType = keyboardFor(field)),
            )
            // 报错和上面的字段名一样对齐框里的字（框的内边距），不对齐框的外缘
            if (error != null)
                SmallNote(
                    error,
                    Modifier.padding(horizontal = TextFieldDefaults.InsideMargin.width),
                    error = true,
                )
        }
    }
}

/** 单选、多选项的各个选项：多选是复选行，点一下加上或去掉；单选是单选行，点一下就换成它。 */
@Composable
private fun ChoiceRows(field: ElicitField, value: List<String>, onChange: (List<String>) -> Unit) {
    val multi = field.kind == ElicitField.Kind.Multi
    field.choices.forEachIndexed { index, choice ->
        val picked = if (multi) choice.value in value else value.firstOrNull() == choice.value
        DialogOptionRow(
            title = choice.label,
            checked = picked,
            onCheckedChange = {
                onChange(
                    when {
                        !multi -> listOf(choice.value)
                        picked -> value - choice.value
                        else -> value + choice.value
                    },
                )
            },
            kind = if (multi) DialogOptionKind.Checkbox else DialogOptionKind.Radio,
            showDivider = index > 0,
        )
    }
}

private fun keyboardFor(field: ElicitField): KeyboardType =
    when {
        field.kind == ElicitField.Kind.Integer -> KeyboardType.Number
        field.kind == ElicitField.Kind.Number -> KeyboardType.Decimal
        field.format == "email" -> KeyboardType.Email
        field.format == "uri" -> KeyboardType.Uri
        else -> KeyboardType.Text
    }
