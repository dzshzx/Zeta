package com.dzshzx.zeta.ui.setup

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.SkillImport
import com.dzshzx.zeta.core.claude.SkillInfo
import com.dzshzx.zeta.core.claude.SkillList
import com.dzshzx.zeta.core.claude.SyncedSkill
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference
import com.dzshzx.zeta.ui.components.rememberRetained
import java.io.IOException
import top.yukonga.miuix.kmp.basic.BasicComponent

private class PickedZip(val name: String, val bytes: ByteArray)

@Composable
internal fun ClaudeSkillsScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val client = rememberConfigClient(backend, harness)
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val state = rememberConfigState<SkillList>()
    var importing by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf<String?>(null) }
    var pending by remember { mutableStateOf<Pair<PickedZip, SkillImport.Exists>?>(null) }
    var deleting by remember { mutableStateOf<SkillInfo?>(null) }
    var describing by remember { mutableStateOf<Pair<String, String>?>(null) }
    val operating = importing || state.working

    LaunchedEffect(harness) { state.load(Strings.setupSkillsLoadFailed()) { client.skills() } }

    fun install(zip: PickedZip, replace: Boolean) {
        importing = true
        scope.runConfig({ client.importSkill(zip.name, zip.bytes, replace) }) { result ->
            importing = false
            result
                .onSuccess {
                    when (it) {
                        is SkillImport.Exists -> pending = zip to it
                        is SkillImport.Installed -> {
                            state.notice = installedNotice(it)
                            state.reload()
                        }
                    }
                }
                .onFailure {
                    state.notice = ConfigNotice(Strings.setupSkillsInstallFailed(), it.problem())
                }
        }
    }

    val picker =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri: Uri? ->
            if (uri == null) return@rememberLauncherForActivityResult
            importing = true
            scope.runConfig({ readPickedZip(context, uri) }) { result ->
                importing = false
                result
                    .onSuccess { install(it, replace = false) }
                    .onFailure {
                        state.notice =
                            ConfigNotice(Strings.setupSkillsInstallFailed(), it.problem())
                    }
            }
        }
    val pick = {
        picker.launch(
            arrayOf("application/zip", "application/x-zip-compressed", "application/octet-stream"),
        )
    }

    fun toggle(skill: SkillInfo, enabled: Boolean) {
        busy = skill.name
        val failTitle =
            if (enabled) Strings.setupSkillsEnableFailed() else Strings.setupSkillsDisableFailed()
        state.act(failTitle) { client.setSkillEnabled(skill, enabled) }
    }

    fun delete(skill: SkillInfo) {
        busy = skill.name
        state.act(Strings.setupClaudeDeleteFailed()) { client.deleteSkill(skill.name) }
    }

    val shownDescription = rememberRetained(describing)
    val shownPending = rememberRetained(pending)
    val shownDeleting = rememberRetained(deleting)
    MiuixPage(
        title = "Skills",
        onBack = onBack,
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            NoticeDialog(
                show = describing != null,
                title = shownDescription?.first,
                summary = shownDescription?.second,
                closeText = Strings.setupClaudeGotIt(),
                onDismissRequest = { describing = null },
            )
            ConfirmDialog(
                show = pending != null,
                title = Strings.setupSkillsReplaceTitle(),
                summary = shownPending?.let { Strings.setupSkillsReplaceSummary(it.second.name) },
                confirmText = Strings.setupSkillsReplace(),
                confirmEnabled = !operating,
                destructive = true,
                onConfirm = {
                    pending?.let { install(it.first, replace = true) }
                    pending = null
                },
                onDismissRequest = { pending = null },
            )
            ConfirmDialog(
                show = deleting != null,
                title = Strings.setupSkillsDeleteTitle(),
                summary = shownDeleting?.let { Strings.setupSkillsDeleteSummary(it.name) },
                confirmText = Strings.setupClaudeDelete(),
                confirmEnabled = !operating,
                destructive = true,
                onConfirm = {
                    deleting?.let(::delete)
                    deleting = null
                },
                onDismissRequest = { deleting = null },
            )
        },
    ) {
        val l = state.value
        if (l != null) {
            item(key = "install") { ImportGroup(importing, enabled = !operating, onPick = pick) }
        }
        val skills = l?.skills.orEmpty()
        item(key = "user") {
            UserSkillsGroup(
                loaded = l != null,
                loadError = state.loadError,
                onRetry = state::reload,
                skills = skills,
                desc = Harnesses.desc(harness),
                operating = operating,
                busy = busy.takeIf { state.working },
                onToggle = ::toggle,
                onDescribe = { describing = it.name to skillDescription(it) },
                onDelete = { deleting = it },
            )
        }
        val synced = l?.synced.orEmpty()
        if (synced.isNotEmpty()) {
            item(key = "synced") {
                SyncedSkillsGroup(
                    synced,
                    Harnesses.desc(harness),
                    onDescribe = {
                        describing =
                            it.name to it.description.ifBlank { Strings.setupSkillsNoDescription() }
                    },
                )
            }
        }
    }
}

private fun readPickedZip(context: Context, uri: Uri): PickedZip {
    val resolver = context.contentResolver
    val name =
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getString(0) else null
        } ?: "skill.zip"
    val bytes =
        resolver.openInputStream(uri)?.use { input ->
            val data = input.readNBytes(ClaudeConfigCore.MAX_SKILL_ZIP + 1)
            if (data.size > ClaudeConfigCore.MAX_SKILL_ZIP)
                throw IOException(
                    Strings.setupSkillsZipTooLarge(ClaudeConfigCore.MAX_SKILL_ZIP shr 20),
                )
            data
        } ?: throw IOException(Strings.setupSkillsZipUnreadable())
    return PickedZip(name, bytes)
}

private fun installedNotice(installed: SkillImport.Installed): ConfigNotice =
    ConfigNotice(
        if (installed.replaced) Strings.setupSkillsReplaced() else Strings.setupSkillsInstalled(),
        if (installed.enabled) Strings.setupSkillsInstalledOn(installed.name)
        else Strings.setupSkillsInstalledOff(installed.name),
    )

private fun skillDescription(skill: SkillInfo): String =
    skill.description.ifBlank {
        if (skill.valid) Strings.setupSkillsNoDescription() else Strings.setupSkillsNotSkill()
    }

@Composable
private fun ImportGroup(importing: Boolean, enabled: Boolean, onPick: () -> Unit) {
    PreferenceGroup {
        item {
            ActionRow(
                title = Strings.setupSkillsImport(),
                summary =
                    if (importing) Strings.setupSkillsImporting()
                    else Strings.setupSkillsImportHint(),
                busy = importing,
                enabled = enabled,
                onClick = onPick,
            )
        }
    }
}

@Composable
private fun UserSkillsGroup(
    loaded: Boolean,
    loadError: String?,
    onRetry: () -> Unit,
    skills: List<SkillInfo>,
    desc: HarnessDesc,
    operating: Boolean,
    busy: String?,
    onToggle: (SkillInfo, Boolean) -> Unit,
    onDescribe: (SkillInfo) -> Unit,
    onDelete: (SkillInfo) -> Unit,
) {
    PreferenceGroup(
        title = groupTitle(Strings.setupSkillsUser(), skills.size.takeIf { loaded }),
        footer =
            Strings.setupSkillsUserFooter(
                desc.skillsDir,
                desc.short,
                if (desc.caps.skillToggle) "yes" else "no",
            ),
    ) {
        when {
            !loaded -> loadPendingItem(loadError, Strings.setupSkillsLoadFailed(), onRetry)
            skills.isEmpty() ->
                item {
                    EmptyRow(
                        Strings.setupSkillsNone(),
                        Strings.setupSkillsNoneSummary(desc.short),
                    )
                }
            else ->
                skills.forEach { skill ->
                    item(key = skill.name) {
                        SkillRow(
                            skill = skill,
                            toggle = desc.caps.skillToggle,
                            enabled = !operating,
                            working = busy == skill.name,
                            onToggle = { onToggle(skill, it) },
                            onDescribe = { onDescribe(skill) },
                            onDelete = { onDelete(skill) },
                        )
                    }
                }
        }
    }
}

@Composable
private fun SyncedSkillsGroup(
    synced: List<SyncedSkill>,
    desc: HarnessDesc,
    onDescribe: (SyncedSkill) -> Unit,
) {
    PreferenceGroup(
        title =
            if (desc.site.isNotEmpty()) Strings.setupSkillsSynced(synced.size)
            else Strings.setupSkillsReadonly(synced.size),
        footer =
            when {
                desc.site.isNotEmpty() -> Strings.setupManagedOnSite(desc.site)
                desc.readonlySkillDirs.isNotEmpty() ->
                    Strings.setupSkillsReadonlyFooter(
                        desc.readonlySkillDirs.joinToString(Strings.commonListSeparator()),
                    )
                else -> Strings.setupSkillsSyncedFooter()
            },
    ) {
        synced.forEach { skill ->
            item(key = skill.name) {
                BasicComponent(
                    title = skill.name,
                    summary = skill.description.clipLine(90).ifBlank { null },
                    endActions =
                        if (skill.enabled) null
                        else ({ PreferenceValue(Strings.setupClaudeDisabled()) }),
                    onClick = { onDescribe(skill) },
                )
            }
        }
    }
}

@Composable
private fun SkillRow(
    skill: SkillInfo,
    toggle: Boolean,
    enabled: Boolean,
    working: Boolean,
    onToggle: (Boolean) -> Unit,
    onDescribe: () -> Unit,
    onDelete: () -> Unit,
) {
    val canToggle = enabled && skill.valid
    val description =
        when {
            !skill.valid -> Strings.setupSkillsMissingFile()
            skill.description.isBlank() -> Strings.setupSkillsNoDescription()
            else -> skill.description.clipLine(90)
        }
    val title =
        skill.title
            .takeIf { it.isNotBlank() && it != skill.name }
            ?.let { Strings.setupSkillsTitleWithName(it, skill.name) } ?: skill.name
    val menu: @Composable () -> Unit = {
        RowMoreMenu(
            contentDescription = Strings.setupClaudeMoreFor(skill.name),
            entries =
                listOf(
                    MenuEntry(
                        items =
                            listOf(
                                MenuItem(
                                    text = Strings.setupSkillsShowDescription(),
                                    onClick = onDescribe,
                                ),
                            ),
                    ),
                    MenuEntry(
                        items =
                            listOf(
                                MenuItem(
                                    text = Strings.setupClaudeDelete(),
                                    enabled = enabled,
                                    onClick = { if (enabled) onDelete() },
                                    alert = true,
                                ),
                            ),
                    ),
                ),
        )
    }
    if (!toggle) {
        BasicComponent(
            title = title,
            summary = description,
            endActions = {
                if (working) LoadingSpinner()
                menu()
            },
            onClick = onDescribe,
        )
        return
    }
    SwitchLoadingPreference(
        checked = skill.enabled,
        onCheckedChange = onToggle,
        title = title,
        summary = description,
        isLoading = working,
        enabled = canToggle,
        endActions = { menu() },
    )
}
