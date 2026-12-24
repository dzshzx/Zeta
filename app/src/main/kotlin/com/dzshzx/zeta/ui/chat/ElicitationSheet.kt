package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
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
import com.dzshzx.zeta.core.ElicitField
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.FieldLabel
import com.dzshzx.zeta.ui.components.miuix.SheetSectionCard
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.TextTag

/**
 * 回应一个 MCP 表单：请求、action（accept、decline、cancel）、各项输入框里的字（网址模式和拒绝时为 null），
 * 核心说填得不对的各项交给最后的回调（表单留着改了再交）。
 */
typealias ElicitAnswer =
    (ElicitationRequest, String, Map<String, List<String>>?, (Map<String, String>) -> Unit) -> Unit

@Composable
fun ElicitationSheet(
    visible: Boolean,
    request: ElicitationRequest,
    onElicit: ElicitAnswer,
    onMinimize: (() -> Unit)? = null,
    allowEnabled: Boolean = true,
    queueIndex: Int = 0,
    queueCount: Int = 1,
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
        queueIndex = queueIndex,
        queueCount = queueCount,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.chatDecline(),
                    onClick = { onElicit(request, "decline", null) {} },
                ),
                ButtonBarAction(
                    if (url != null) Strings.chatOpenWebPage() else Strings.chatSubmit(),
                    enabled = canSubmit && allowEnabled,
                    role = ButtonRole.Primary,
                    onClick = {
                        if (url != null)
                            openUrl(uris, url).also { onElicit(request, "accept", null) {} }
                        else onElicit(request, "accept", values.toMap()) { errors = it }
                    },
                ),
            )
        },
    ) { target ->
        val interactive = target.requestId == request.requestId
        target.message.ifBlank { null }?.let { DialogSummaryText(it) }
        target.url?.let { UrlLine(it) }
        if (interactive) {
            target.fields.forEach { field ->
                ElicitInput(field, values[field.key].orEmpty(), errors[field.key]) {
                    values[field.key] = it
                    errors = errors - field.key
                }
            }
        }
    }
}

private fun isElicitFieldFilled(field: ElicitField, value: List<String>): Boolean =
    field.kind == ElicitField.Kind.Toggle || value.any { it.isNotBlank() }

@Composable
private fun UrlLine(url: String) {
    SmallNote(url)
}

internal fun openUrl(uris: UriHandler, url: String) {
    runCatching { uris.openUri(url) }
}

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
            SheetSectionCard {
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
            Column(
                Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                ) {
                    FieldLabel(title)
                    if (multi) TextTag(Strings.composerQuestionMultiHint())
                }
                if (summary != null) SmallNote(summary, error = error != null)
                SheetSectionCard { ChoiceRows(field, value, onChange) }
            }
        }
        else ->
            Column(
                Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
            ) {
                DialogTextField(
                    value = value.firstOrNull().orEmpty(),
                    onValueChange = { onChange(listOf(it)) },
                    title = title,
                    hint = field.description.ifBlank { null },
                    keyboardOptions = KeyboardOptions(keyboardType = keyboardFor(field)),
                )
                if (error != null) SmallNote(error, error = true)
            }
    }
}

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
