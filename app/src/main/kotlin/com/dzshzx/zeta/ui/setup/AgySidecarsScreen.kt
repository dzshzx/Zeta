package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.claude.AgyConfigCore
import com.dzshzx.zeta.core.claude.AgySidecar
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference

@Composable
internal fun AgySidecarsScreen(hub: ConversationHub, backend: String, onBack: () -> Unit) {
    val client = remember(hub, backend) { AgyConfigCore.of(hub, backend) }
    val state = rememberConfigState<List<AgySidecar>>()

    LaunchedEffect(backend) {
        state.load(Strings.setupAgySidecarsLoadFailed()) { client.sidecars() }
    }

    MiuixPage(
        title = "Sidecars",
        onBack = onBack,
        dialogs = { ConfigNoticeDialog(state.notice) { state.notice = null } },
    ) {
        val current = state.value
        val working = state.working
        item(key = "sidecars") {
            PreferenceGroup(title = "Sidecars", footer = Strings.setupAgySidecarsFooter()) {
                when {
                    current == null -> item { ConfigLoadingRow() }
                    current.isEmpty() ->
                        item { ConfigEmptyRow(Strings.setupAgySidecarsEmpty(), "") }
                    else ->
                        current.forEach { sc ->
                            item(key = sc.id) {
                                SwitchLoadingPreference(
                                    checked = sc.enabled,
                                    onCheckedChange = { on ->
                                        state.change { client.setSidecarEnabled(sc.id, on) }
                                    },
                                    title = sc.displayName,
                                    summary = sc.description.ifBlank { sc.id },
                                    isLoading = working,
                                    enabled = !working,
                                )
                            }
                        }
                }
            }
        }
    }
}
