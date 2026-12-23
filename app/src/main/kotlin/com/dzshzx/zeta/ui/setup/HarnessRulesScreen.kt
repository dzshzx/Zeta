package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.core.harness.ConfigFile
import com.dzshzx.zeta.core.harness.RuleEntry
import com.dzshzx.zeta.core.harness.RulesOverview
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import top.yukonga.miuix.kmp.preference.ArrowPreference

private data class RuleTarget(
    val path: String,
    val title: String,
    val fileLabel: String,
    val placeholder: String,
    val entry: RuleEntry? = null,
)

private fun typeLabel(type: String): String =
    when (type) {
        "user" -> Strings.setupMemoryTypeUser()
        "feedback" -> Strings.setupMemoryTypeFeedback()
        "project" -> Strings.setupMemoryTypeProject()
        "reference" -> Strings.setupMemoryTypeReference()
        else -> type
    }

private fun shortPath(path: String, home: String?): String =
    if (home != null && home.length > 1 && (path == home || path.startsWith("$home/")))
        "~" + path.removePrefix(home)
    else path

@Composable
internal fun HarnessRulesScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
    onOpenSetup: (() -> Unit)? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val client = rememberConfigClient(backend, harness)
    val cwd = deviceSettings.defaultCwd(backend)
    val home = deviceSettings.home(backend)
    val state = rememberConfigState<RulesOverview>()
    var project by rememberSaveable { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf<RuleTarget?>(null) }

    LaunchedEffect(project, harness) {
        state.load(Strings.setupMemoryLoadFailed()) { client.rules(cwd, project) }
    }

    val o = state.value
    MiuixPage(
        title = Strings.settingsHostRules(),
        onBack = onBack,
        dialogs = { ConfigNoticeDialog(state.notice) { state.notice = null } },
    ) {
        item(key = "instructions") {
            InstructionsGroup(
                o,
                home,
                desc,
                state.loadError,
                state::reload,
                onOpenSetup = onOpenSetup,
                onOpen = { editing = it },
            )
        }
        if (o == null) return@MiuixPage

        if (o.projects.isNotEmpty() || o.index != null) {
            item(key = "workspace") {
                WorkspaceRulesGroup(
                    o = o,
                    home = home,
                    desc = desc,
                    onSelectProject = { project = it },
                    onOpen = { editing = it },
                )
            }
        }

        if (desc.rulesDir.isNotEmpty() || o.files.isNotEmpty()) {
            item(key = "files") { RuleFilesGroup(o.files, desc, onOpen = { editing = it }) }
        }
    }

    SlideInPage(editing, onBack = { editing = null }) { t ->
        ConfigDocumentEditor(
            client = client,
            path = t.path,
            title = t.title,
            fileLabel = t.fileLabel,
            placeholder = t.placeholder,
            onBack = { editing = null },
            onSaved = state::reload,
            deleteTitle = Strings.setupMemoryDeleteTitle(),
            deleteMessage = Strings.setupMemoryDeleteFile(t.fileLabel),
            onDelete =
                if (t.entry != null) {
                    {
                        state.act(Strings.setupHarnessDeleteFailed(), done = { editing = null }) {
                            client.deleteRule(t.path)
                        }
                    }
                } else {
                    null
                },
        )
    }
}

@Composable
private fun InstructionsGroup(
    o: RulesOverview?,
    home: String?,
    desc: HarnessDesc,
    loadError: String?,
    onRetry: () -> Unit,
    onOpenSetup: (() -> Unit)?,
    onOpen: (RuleTarget) -> Unit,
) {
    val path = o?.instructions?.path?.takeIf { it.isNotBlank() }
    val fileLabel = (path ?: desc.globalRulesFile).substringAfterLast('/')
    PreferenceGroup(
        title = Strings.setupMemoryInstructions(),
        footer =
            Strings.setupMemoryInstructionsFooter(
                path?.let { shortPath(it, home) } ?: desc.globalRulesFile,
                desc.short,
            ),
    ) {
        if (o == null) {
            loadPendingItem(loadError, Strings.setupMemoryLoadFailed(), onRetry, onOpenSetup)
            return@PreferenceGroup
        }
        item {
            ArrowPreference(
                title = fileLabel,
                summary =
                    if (o.instructions.exists) sizeText(o.instructions.size)
                    else Strings.setupMemoryInstructionsMissing(),
                onClick = {
                    onOpen(
                        RuleTarget(
                            o.instructions.path,
                            Strings.setupMemoryInstructions(),
                            fileLabel,
                            Strings.setupMemoryInstructionsHint(),
                        ),
                    )
                },
            )
        }
    }
}

private fun projectFooter(desc: HarnessDesc): String? {
    val file =
        if (desc.instructionsAltFile.isEmpty()) desc.instructionsFile
        else Strings.setupMemoryFileOr(desc.instructionsFile, desc.instructionsAltFile)
    return desc.rulesDir.ifEmpty { null }?.let { Strings.setupMemoryRulesFooter(file, it) }
}

@Composable
private fun WorkspaceRulesGroup(
    o: RulesOverview,
    home: String?,
    desc: HarnessDesc,
    onSelectProject: (String) -> Unit,
    onOpen: (RuleTarget) -> Unit,
) {
    PreferenceGroup(
        title = Strings.settingsHostRules(),
        footer = projectFooter(desc),
    ) {
        projectSelectorRow(o, home, onSelectProject)
        workspaceInstructionsRow(o.index, desc, onOpen)
    }
}

private fun PreferenceGroupScope.projectSelectorRow(
    o: RulesOverview,
    home: String?,
    onSelectProject: (String) -> Unit,
) {
    if (o.projects.isEmpty()) return
    item {
        val current = o.projects.firstOrNull { it.key == o.selected }
        DropdownPreference(
            title = Strings.setupMemoryProject(),
            summary =
                current?.let {
                    shortPath(it.label, home).let { p ->
                        if (it.isDefault) Strings.setupMemoryProjectDefault(p) else p
                    }
                },
            value = current?.let { Strings.setupMemoryCount(it.count) },
            entries =
                listOf(
                    MenuEntry(
                        items =
                            o.projects.map {
                                MenuItem(
                                    text =
                                        shortPath(it.label, home).let { p ->
                                            if (it.isDefault)
                                                Strings.setupMemoryProjectItemDefault(p)
                                            else Strings.setupMemoryProjectItem(p, it.count)
                                        },
                                    selected = it.key == o.selected,
                                    onClick = { onSelectProject(it.key) },
                                )
                            },
                    ),
                ),
        )
    }
}

private fun PreferenceGroupScope.workspaceInstructionsRow(
    file: ConfigFile?,
    desc: HarnessDesc,
    onOpen: (RuleTarget) -> Unit,
) {
    if (file == null) return
    val fileLabel =
        file.path.substringAfterLast('/').takeIf { it.isNotBlank() } ?: desc.instructionsFile
    val summary =
        if (file.exists) Strings.setupMemoryWorkspaceInstructions()
        else Strings.setupMemoryWorkspaceInstructionsMissing()
    item {
        ArrowPreference(
            title = fileLabel,
            summary = summary,
            endActions = { if (file.exists) PreferenceValue(sizeText(file.size)) },
            onClick = {
                onOpen(
                    RuleTarget(
                        file.path,
                        fileLabel,
                        fileLabel,
                        Strings.setupMemoryInstructionsHint(),
                    ),
                )
            },
        )
    }
}

@Composable
private fun RuleFilesGroup(
    files: List<RuleEntry>,
    desc: HarnessDesc,
    onOpen: (RuleTarget) -> Unit,
) {
    PreferenceGroup(title = Strings.setupMemoryFiles(files.size)) {
        if (files.isEmpty()) {
            item {
                EmptyRow(
                    Strings.setupMemoryNone(),
                    Strings.setupMemoryNoneSummary(desc.short),
                )
            }
        }
        files.forEach { entry ->
            item(key = entry.file) {
                ArrowPreference(
                    title = entry.name.ifBlank { entry.fileName },
                    summary = entry.description.ifBlank { entry.fileName }.clipLine(90),
                    endActions = {
                        typeLabel(entry.type)
                            .takeIf { it.isNotBlank() }
                            ?.let { PreferenceValue(it) }
                    },
                    onClick = {
                        onOpen(
                            RuleTarget(
                                entry.file,
                                entry.name.ifBlank { entry.fileName },
                                entry.fileName,
                                "",
                                entry,
                            ),
                        )
                    },
                )
            }
        }
    }
}
