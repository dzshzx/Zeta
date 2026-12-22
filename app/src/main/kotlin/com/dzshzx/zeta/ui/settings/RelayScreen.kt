package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.AccountService
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.HarnessRelay
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.RelayModel
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SheetSectionCard
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TrimInputTransformation
import com.dzshzx.zeta.ui.components.miuix.TrimLowercaseInputTransformation
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberJsonState
import com.dzshzx.zeta.ui.components.rememberRetained

private class ModelFetch {
    var fetching by mutableStateOf(false)
        private set

    var models by mutableStateOf<List<RelayModel>?>(null)

    var error by mutableStateOf<String?>(null)
        private set

    private var request: Any? = null

    fun load(service: AccountService, draft: RelayDraft) {
        val pending = Any()
        request = pending
        fetching = true
        error = null
        service.relayModels(draft) { result ->
            if (request !== pending) return@relayModels
            request = null
            fetching = false
            result
                .onSuccess {
                    if (it.isEmpty()) error = Strings.relayModelsEmpty() else models = it
                }
                .onFailure { error = it.message ?: it.javaClass.simpleName }
        }
    }

    fun invalidate() {
        request = null
        fetching = false
        models = null
        error = null
    }
}

private class RelayEditor(
    val service: AccountService,
    val original: HarnessRelay?,
    private val draftState: MutableState<RelayDraft>,
) {
    val create = original == null
    val keyEditable = original?.keyEditable ?: true
    val initial = original?.let(RelayDraft::of) ?: RelayDraft()
    var draft: RelayDraft
        get() = draftState.value
        private set(value) {
            draftState.value = value
        }

    var saving by mutableStateOf(false)
    var failure by mutableStateOf<String?>(null)
    var confirmDelete by mutableStateOf(false)
    val fetch = ModelFetch()

    val dirty: Boolean
        get() = draft != initial

    val problem: String?
        get() =
            draft.problem(
                create,
                service.state?.names.orEmpty(),
                keyEditable,
                service.harness,
            )

    val canSave: Boolean
        get() = problem == null && !saving && dirty

    val notice: String?
        get() = failure ?: problem?.takeIf { dirty }

    fun update(next: RelayDraft) {
        if (next.baseUrl != draft.baseUrl || next.key != draft.key) fetch.invalidate()
        draft = next
        failure = null
    }

    fun save(onDone: () -> Unit) {
        if (!canSave) return
        saving = true
        service.saveRelay(if (keyEditable) draft else draft.copy(key = ""), create) { why ->
            saving = false
            if (why == null) onDone() else failure = Strings.relaySaveFailed(why)
        }
    }

    fun delete(onDone: () -> Unit) {
        val relay = original ?: return
        confirmDelete = false
        service.removeRelay(relay) { why ->
            if (why == null) onDone() else failure = Strings.relayDeleteFailed(why)
        }
    }
}

@Composable
internal fun RelayScreen(
    service: AccountService,
    original: HarnessRelay?,
    onBack: () -> Unit,
) {
    val initialDraft = remember(original?.name) { original?.let(RelayDraft::of) ?: RelayDraft() }
    val draftState = rememberJsonState(original?.name) { initialDraft }
    val editor =
        remember(service, original?.name, draftState) { RelayEditor(service, original, draftState) }
    val draft = editor.draft
    EditorPage(
        title = if (editor.create) Strings.settingsRelaysAdd() else Strings.relayEditTitle(),
        dirty = editor.dirty,
        canSave = editor.canSave,
        saving = editor.saving,
        onSave = { editor.save(onBack) },
        onBack = onBack,
        dialogs = { RelayDialogs(editor, onBack) },
    ) {
        item(key = "name") { NameField(draft, editor.create, editor::update) }
        val desc = Harnesses.desc(service.harness)
        item(key = "url") { UrlField(draft, desc, editor::update) }
        item(key = "key") { KeyField(draft, original, desc, editor::update) }
        item(key = "model") {
            ModelGroup(
                service,
                draft,
                editor.original?.hasKey == true,
                editor.fetch,
                editor::update,
            )
        }
        editor.notice?.let { text ->
            item(key = "problem") {
                ListNotice(text, StatusTone.Error)
            }
        }
        original?.let { relay ->
            item(key = "delete") {
                DeleteGroup(relay, enabled = !editor.saving) { editor.confirmDelete = true }
            }
        }
    }
}

@Composable
private fun RelayDialogs(editor: RelayEditor, onBack: () -> Unit) {
    val fetch = editor.fetch
    ModelPicker(
        models = fetch.models,
        current = editor.draft.model,
        onPick = {
            editor.update(editor.draft.copy(model = it))
            fetch.models = null
        },
        onDismiss = { fetch.models = null },
    )
    val relay = editor.original ?: return
    ConfirmDialog(
        show = editor.confirmDelete,
        title = Strings.relayDeleteTitle(relay.name),
        summary = Strings.relayDeleteSummary(),
        confirmText = Strings.commonDelete(),
        destructive = true,
        onConfirm = { editor.delete(onBack) },
        onDismissRequest = { editor.confirmDelete = false },
    )
}

@Composable
private fun UrlField(draft: RelayDraft, desc: HarnessDesc, update: (RelayDraft) -> Unit) {
    FieldGroup(
        title = Strings.relayBaseUrl(),
        footer =
            if (desc.relayUrlOptional) Strings.relayBaseUrlOptionalFooter(desc.relayProtocol)
            else Strings.relayBaseUrlFooter(desc.cli, desc.relayProtocol),
    ) {
        TextField(
            value = draft.baseUrl,
            onValueChange = { update(draft.copy(baseUrl = it.trim())) },
            label = if (desc.relayUrlOptional) Strings.relayBaseUrlOptionalHint() else "https://",
            showClearButton = true,
            inputTransformation = TrimInputTransformation,
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
    }
}

@Composable
private fun DeleteGroup(relay: HarnessRelay, enabled: Boolean, onClick: () -> Unit) {
    PreferenceGroup {
        item {
            DangerRow(
                Strings.relayDelete(),
                enabled = enabled && !relay.current,
                summary = if (relay.current) CoreStrings.errRelayInUse() else null,
                onClick = onClick,
            )
        }
    }
}

@Composable
private fun NameField(draft: RelayDraft, create: Boolean, update: (RelayDraft) -> Unit) {
    if (!create) {
        PreferenceGroup {
            item { ValueRow(Strings.relayName(), draft.name) }
        }
        return
    }
    FieldGroup(title = Strings.relayName(), footer = Strings.relayNameFooter()) {
        TextField(
            value = draft.name,
            onValueChange = { update(draft.copy(name = it.trim().lowercase())) },
            label = Strings.relayNameHint(),
            showClearButton = true,
            inputTransformation = TrimLowercaseInputTransformation,
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii),
        )
    }
}

@Composable
private fun KeyField(
    draft: RelayDraft,
    original: HarnessRelay?,
    desc: HarnessDesc,
    update: (RelayDraft) -> Unit,
) {
    if (original?.keyEditable == false) {
        PreferenceGroup(footer = CoreStrings.errRelayKeyReadOnly()) {
            item {
                ValueRow(
                    Strings.relayKey(),
                    if (original.hasKey) Strings.relayKeySet() else Strings.relayKeyUnset(),
                )
            }
        }
        return
    }
    FieldGroup(title = Strings.relayKey()) {
        TextField(
            value = draft.key,
            onValueChange = { update(draft.copy(key = it.trim())) },
            label =
                when {
                    original?.hasKey == true -> Strings.relayKeyKeep()
                    else -> desc.relayKeyHint
                },
            inputTransformation = TrimInputTransformation,
            singleLine = true,
            password = true,
        )
    }
}

@Composable
private fun ModelGroup(
    service: AccountService,
    draft: RelayDraft,
    savedKey: Boolean,
    fetch: ModelFetch,
    update: (RelayDraft) -> Unit,
) {
    Column {
        FieldGroup(title = Strings.relayModel()) {
            TextField(
                value = draft.model,
                onValueChange = { update(draft.copy(model = it.trim())) },
                label = Strings.relayModelHint(),
                showClearButton = true,
                inputTransformation = TrimInputTransformation,
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii),
            )
        }
        val urlReady =
            (Harnesses.desc(service.harness).relayUrlOptional && draft.baseUrl.isBlank()) ||
                RelayDraft.validBaseUrl(draft.baseUrl)
        val canFetch = !fetch.fetching && urlReady && (draft.key.isNotBlank() || savedKey)
        PreferenceGroup(footer = Strings.relayModelFooter()) {
            item {
                ActionRow(
                    title =
                        if (fetch.fetching) Strings.relayFetchingModels()
                        else Strings.relayFetchModels(),
                    enabled = canFetch,
                    onClick = { fetch.load(service, draft) },
                )
            }
        }
        fetch.error?.let { ListNotice(it, StatusTone.Error) }
    }
}

@Composable
private fun ModelPicker(
    models: List<RelayModel>?,
    current: String,
    onPick: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val shown = rememberRetained(models)
    PageBottomSheet(
        show = models != null,
        onDismissRequest = onDismiss,
        title = Strings.relayPickModel(),
    ) {
        SheetSectionCard {
            DialogOptionRow(
                title = Strings.relayModelHint(),
                checked = current.isBlank(),
                onCheckedChange = { onPick("") },
            )
            shown.orEmpty().forEach { model ->
                DialogOptionRow(
                    title = model.title,
                    summary = model.id.takeIf { it != model.title },
                    checked = model.id == current,
                    onCheckedChange = { onPick(model.id) },
                )
            }
        }
    }
}
