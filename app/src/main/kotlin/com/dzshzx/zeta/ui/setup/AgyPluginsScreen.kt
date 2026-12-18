package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.claude.AgyConfigCore
import com.dzshzx.zeta.core.claude.AgyPlugin
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.rememberRetained

@Composable
internal fun AgyPluginsScreen(
    backend: String,
    harness: String = AgyConfigCore.DEFAULT_HARNESS,
    onBack: () -> Unit,
) {
    val client = rememberAgyConfigClient(backend, harness)
    val state = rememberConfigState<List<AgyPlugin>>()
    val list = state.value
    val installing = state.isBusy(InstallPluginKey)
    var showInstall by remember { mutableStateOf(false) }
    var target by remember { mutableStateOf("") }
    var removing by remember { mutableStateOf<AgyPlugin?>(null) }

    LaunchedEffect(backend, harness) {
        state.load(Strings.setupAgyPluginsLoadFailed()) { client.plugins() }
    }

    val shownRemoving = rememberRetained(removing)
    MiuixPage(
        title = Strings.setupAgyPluginsTitle(),
        onBack = onBack,
        actions = {
            if (list != null) {
                IconActionButton(
                    MiuixSymbolIcons.Add,
                    Strings.setupAgyPluginInstall(),
                    enabled = !installing,
                ) {
                    target = ""
                    showInstall = true
                }
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            TextInputDialog(
                show = showInstall,
                title = Strings.setupAgyPluginInstall(),
                value = target,
                onValueChange = { target = it },
                confirmText = Strings.setupAgyPluginInstall(),
                label = "plugin-name / path / URL",
                confirmEnabled = target.isNotBlank() && !installing,
                onConfirm = {
                    val t = target.trim()
                    showInstall = false
                    state.change(key = InstallPluginKey) { client.installPlugin(t) }
                },
                onDismissRequest = { showInstall = false },
            )
            ConfirmDialog(
                show = removing != null,
                title = Strings.setupAgyPluginUninstall(),
                summary = shownRemoving?.name,
                confirmText = Strings.setupClaudeDelete(),
                confirmEnabled = shownRemoving?.name?.let { !state.isBusy(it) } ?: true,
                destructive = true,
                onConfirm = {
                    val name = removing?.name
                    removing = null
                    if (name != null) {
                        state.change(key = name) { client.uninstallPlugin(name) }
                    }
                },
                onDismissRequest = { removing = null },
            )
        },
    ) {
        val current = list
        item(key = "plugins") {
            PreferenceGroup(
                title = Strings.setupAgyPluginsTitle(),
                footer = Strings.setupAgyPluginsFooter(),
            ) {
                when {
                    current == null ->
                        loadPendingItem(
                            state.loadError,
                            Strings.setupAgyPluginsLoadFailed(),
                            state::reload,
                        )
                    current.isEmpty() -> item { EmptyRow(Strings.setupAgyPluginsEmpty()) }
                    else ->
                        current.forEach { plugin ->
                            item(key = plugin.name) {
                                PluginRow(
                                    plugin = plugin,
                                    busy = state.isBusy(plugin.name),
                                    onToggle = { on ->
                                        state.change(key = plugin.name) {
                                            client.setPluginEnabled(plugin.name, on)
                                        }
                                    },
                                    onUpdate = {
                                        state.change(key = plugin.name) {
                                            client.updatePlugin(plugin.name)
                                        }
                                    },
                                    onUninstall = { removing = plugin },
                                )
                            }
                        }
                }
            }
        }
    }
}

private const val InstallPluginKey = "__install__"

@Composable
private fun PluginRow(
    plugin: AgyPlugin,
    busy: Boolean,
    onToggle: (Boolean) -> Unit,
    onUpdate: () -> Unit,
    onUninstall: () -> Unit,
) {
    val summary =
        listOf(plugin.version, plugin.description)
            .filter { it.isNotBlank() }
            .joinToString(" · ")
            .ifBlank { null }
    SwitchLoadingPreference(
        checked = plugin.enabled,
        onCheckedChange = onToggle,
        title = plugin.name,
        summary = summary,
        isLoading = busy,
        enabled = !busy,
        endActions = {
            RowMoreMenu(
                contentDescription = Strings.setupClaudeMoreFor(plugin.name),
                entries =
                    listOf(
                        MenuEntry(
                            items =
                                listOf(
                                    MenuItem(
                                        text = Strings.setupAgyPluginUpdate(),
                                        enabled = !busy,
                                        onClick = onUpdate,
                                    ),
                                    MenuItem(
                                        text = Strings.setupClaudeDelete(),
                                        enabled = !busy,
                                        onClick = onUninstall,
                                        alert = true,
                                    ),
                                ),
                        ),
                    ),
            )
        },
    )
}
