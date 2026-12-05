package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.AccountService
import com.dzshzx.zeta.core.ClaudeRelay
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.RelayModel
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.TextField
import top.yukonga.miuix.kmp.basic.BasicComponent

/** 中转编辑页上「获取模型列表」那一摊：拉取中、拉到的列表（弹出来挑）、没成的原因。 */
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

private val RelayDraftSaver =
    listSaver<RelayDraft, String>(
        save = { listOf(it.name, it.baseUrl, it.key, it.model) },
        restore = { RelayDraft(it[0], it[1], it[2], it[3]) },
    )

/** 编辑页的状态：草稿、保存中、没做成的原因、删除确认框、拉模型列表。 */
private class RelayEditor(
    val service: AccountService,
    val original: ClaudeRelay?,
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
    var confirmLeave by mutableStateOf(false)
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

    /** 页面底下的红字：草稿哪里不对（动过以后才说），或保存、删除没成的原因。 */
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
        // 密钥框禁用时不带密钥：核心那边改不了它，带了反而被拒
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

/**
 * 添加（[original] 为 null）或修改一个中转：编辑的内容放在草稿（[RelayDraft]）里，点保存才交给那台的核心（accounts.relay_save），
 * 之前账号页的列表不变。默认模型可以手填，也可以用填好的地址、密钥拉一次模型列表挑一个。修改时名字只读，密钥留空表示不改； 中转的密钥不是从文件读的（用户自己放的）时密钥框禁用。
 */
@Composable
internal fun RelayScreen(
    service: AccountService,
    original: ClaudeRelay?,
    onBack: () -> Unit,
) {
    val initialDraft = remember(original?.name) { original?.let(RelayDraft::of) ?: RelayDraft() }
    val draftState =
        rememberSaveable(original?.name, stateSaver = RelayDraftSaver) {
            mutableStateOf(initialDraft)
        }
    val editor =
        remember(service, original?.name, draftState) { RelayEditor(service, original, draftState) }
    val draft = editor.draft
    val leave = { if (editor.dirty) editor.confirmLeave = true else onBack() }
    BackHandler(enabled = editor.dirty && !editor.confirmLeave) { editor.confirmLeave = true }
    MiuixPage(
        title = if (editor.create) Strings.settingsRelaysAdd() else Strings.relayEditTitle(),
        onBack = leave,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Ok,
                contentDescription = Strings.commonSave(),
                enabled = editor.canSave,
                busy = editor.saving,
                onClick = { editor.save(onBack) },
            )
        },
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

/** 编辑页的对话框：挑模型、删除确认。 */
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
    ConfirmDialog(
        show = editor.confirmLeave,
        title = Strings.setupClaudeDiscardTitle(),
        summary = null,
        confirmText = Strings.setupClaudeDiscard(),
        destructive = true,
        onConfirm = {
            editor.confirmLeave = false
            onBack()
        },
        onDismissRequest = { editor.confirmLeave = false },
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

/** 地址：要讲工具描述里的中转协议（Anthropic Messages、Gemini API）；描述说地址可以不填的，留空用官方地址。 */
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
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
    }
}

/** 删除：危险样式，点了弹确认框；在用的中转删不了，行下写明先换走。 */
@Composable
private fun DeleteGroup(relay: ClaudeRelay, enabled: Boolean, onClick: () -> Unit) {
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

/** 名称：添加时能填，修改时只读（claude-switch 的目标名，改名等于另建一个）。 */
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
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii),
        )
    }
}

/**
 * 密钥：默认遮着，框末尾的键切换显示。修改时留空表示不改。不是从文件读的密钥 Zeta 改不了：不放输入框（灰着的框和能填的框分不清，占位字又说能留空），
 * 和改不了的名称一样是一行只读的「已设置」，组下说明去哪里改。
 */
@Composable
private fun KeyField(
    draft: RelayDraft,
    original: ClaudeRelay?,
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
            singleLine = true,
            password = true,
        )
    }
}

/** 默认模型：手填，或「获取模型列表」拉到后挑一个。拉的时候用的是草稿里的地址和密钥；密钥留空时核心用这个中转已存的那份（[savedKey]：修改的是已存着密钥的中转）。 */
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
                BasicComponent(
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

/** 拉到的模型列表：第一项是「不设」（清空默认模型），其余显示名下面注 id。点一项就选它并关掉。 */
@Composable
private fun ModelPicker(
    models: List<RelayModel>?,
    current: String,
    onPick: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    PageDialog(
        show = models != null,
        onDismissRequest = onDismiss,
        title = Strings.relayPickModel(),
        customContent = {
            Column(Modifier.fillMaxWidth()) {
                DialogOptionRow(
                    title = Strings.relayModelHint(),
                    checked = current.isBlank(),
                    onCheckedChange = { onPick("") },
                )
                models.orEmpty().forEach { model ->
                    DialogOptionRow(
                        title = model.title,
                        summary = model.id.takeIf { it != model.title },
                        checked = model.id == current,
                        onCheckedChange = { onPick(model.id) },
                    )
                }
            }
        },
    ) {
        ButtonBar(
            ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
        )
    }
}
