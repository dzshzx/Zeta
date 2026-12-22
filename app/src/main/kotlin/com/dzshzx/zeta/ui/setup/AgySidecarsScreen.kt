package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.harness.AgySidecar
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference

@Composable
internal fun AgySidecarsScreen(
    backend: String,
    harness: String,
    onBack: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
) {
    val file = Harnesses.desc(harness).sidecarsFile
    val client = rememberAgyConfigClient(backend, harness)
    val state = rememberConfigState<List<AgySidecar>>()

    LaunchedEffect(backend, harness) {
        state.load(Strings.setupAgySidecarsLoadFailed()) { client.sidecars() }
    }

    MiuixPage(
        title = Strings.setupAgySidecarsTitle(),
        onBack = onBack,
        dialogs = { ConfigNoticeDialog(state.notice) { state.notice = null } },
    ) {
        val current = state.value
        item(key = "sidecars") {
            PreferenceGroup(
                title = Strings.setupAgySidecarsTitle(),
                footer = file.ifEmpty { null }?.let(Strings::setupAgySidecarsFooter),
            ) {
                when {
                    current == null ->
                        loadPendingItem(
                            state.loadError,
                            Strings.setupAgySidecarsLoadFailed(),
                            state::reload,
                            onOpenSetup,
                        )
                    current.isEmpty() -> item { EmptyRow(Strings.setupAgySidecarsEmpty()) }
                    else ->
                        current.forEach { sc ->
                            item(key = sc.id) {
                                val busy = state.isBusy(sc.id)
                                SwitchLoadingPreference(
                                    checked = sc.enabled,
                                    onCheckedChange = { on ->
                                        state.change(key = sc.id) {
                                            client.setSidecarEnabled(sc.id, on)
                                        }
                                    },
                                    title = sc.displayName,
                                    summary = sc.description.ifBlank { sc.id },
                                    isLoading = busy,
                                    enabled = !busy,
                                )
                            }
                        }
                }
            }
        }
    }
}
