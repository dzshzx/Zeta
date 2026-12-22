package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import com.dzshzx.zeta.core.about.Component
import com.dzshzx.zeta.core.about.Licenses
import com.dzshzx.zeta.core.about.ThirdParty
import com.dzshzx.zeta.core.about.ZetaInfo
import com.dzshzx.zeta.core.update.AppUpdates
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.textBlock
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
internal fun AboutGroup(onOpenSubPage: (SettingsSubPage) -> Unit) {
    val updates = AppUpdates.get(LocalContext.current)
    PreferenceGroup(title = Strings.aboutTitle(), footer = Strings.aboutUnofficial()) {
        item { VersionRow(updates, onOpenUpdate = { onOpenSubPage(SettingsSubPage.Update) }) }
        if (updates.enabled) item { AutoUpdateSwitch() }
        item {
            val context = LocalContext.current
            ArrowPreference(
                title = Strings.aboutSource(),
                startAction = { SettingsIcon(ZetaIcons.Branch) },
                endActions = {
                    PreferenceValue(ZetaInfo.sourceRef(ZetaInfo.versionName) ?: "GitHub")
                },
                onClick = { openLink(context, ZetaInfo.sourceUrl(ZetaInfo.versionName)) },
            )
        }
        item {
            ArrowPreference(
                title = Strings.aboutLicense(),
                startAction = { SettingsIcon(MiuixSymbolIcons.Notes) },
                endActions = { PreferenceValue(ZetaInfo.LICENSE) },
                onClick = { onOpenSubPage(SettingsSubPage.License) },
            )
        }
        item {
            ArrowPreference(
                title = Strings.aboutOpenSource(),
                startAction = { SettingsIcon(MiuixSymbolIcons.Layers) },
                onClick = { onOpenSubPage(SettingsSubPage.OpenSource) },
            )
        }
        item {
            ArrowPreference(
                title = Strings.aboutCredits(),
                startAction = { SettingsIcon(MiuixSymbolIcons.Favorites) },
                onClick = { onOpenSubPage(SettingsSubPage.Credits) },
            )
        }
        item {
            ArrowPreference(
                title = Strings.aboutDiagnostics(),
                startAction = { SettingsIcon(ZetaIcons.Pulse) },
                onClick = { onOpenSubPage(SettingsSubPage.Diagnostics) },
            )
        }
    }
}

@Composable
internal fun LicenseScreen(onBack: () -> Unit) {
    val text = rememberAssetText(Licenses.asset(ZetaInfo.LICENSE))
    MiuixPage(title = Strings.aboutLicense(), onBack = onBack) {
        item(key = "zeta") {
            PreferenceGroup(footer = Strings.aboutLegalNotice()) {
                item { BasicComponent(title = "Zeta", summary = ZetaInfo.COPYRIGHT) }
                item { ValueRow(Strings.aboutLicense(), ZetaInfo.LICENSE) }
            }
        }
        licenseText(ZetaInfo.LICENSE, text)
    }
}

@Composable
internal fun OpenSourceScreen(onBack: () -> Unit) {
    val context = LocalContext.current
    val maven by
        produceState<List<Component>?>(null) {
            value = withContext(Dispatchers.IO) { ThirdParty.loadMaven(context) }
        }
    var open by remember { mutableStateOf<Component?>(null) }
    Box(Modifier.fillMaxSize()) {
        MiuixPage(title = Strings.aboutOpenSource(), onBack = onBack) {
            item(key = "bundled") {
                PreferenceGroup(
                    title = Strings.aboutBundled(),
                    footer = Strings.aboutBundledFooter(),
                ) {
                    ThirdParty.BUNDLED.forEach { component ->
                        item { ComponentRow(component) { open = component } }
                    }
                }
            }
            val list = maven
            if (list == null) {
                item(key = "maven-loading") {
                    PreferenceGroup(title = Strings.aboutLibraries()) { item { LoadingRow() } }
                }
            } else {
                cardListGroup(
                    key = "maven",
                    title = Strings.aboutLibraries(),
                    footer = Strings.aboutLibrariesFooter(list.size),
                ) {
                    items(
                        list,
                        key = { _, c -> "m:${c.artifacts.first()}:${c.version}" },
                        contentType = { _, _ -> "license_component" },
                    ) { _, component ->
                        ComponentRow(component) { open = component }
                    }
                }
            }
        }
        SlideInPage(open, onBack = { open = null }) {
            ComponentScreen(it, onBack = { open = null })
        }
    }
}

@Composable
private fun ComponentRow(component: Component, onClick: () -> Unit) {
    ArrowPreference(
        title = component.name,
        summary = "${component.version} · ${component.license}",
        onClick = onClick,
    )
}

@Composable
internal fun ComponentScreen(component: Component, onBack: () -> Unit) {
    val context = LocalContext.current
    val ids = Licenses.ids(component.license)
    val texts = ids.map { rememberAssetText(Licenses.asset(it)) }
    MiuixPage(title = component.name, onBack = onBack) {
        item(key = "info") {
            PreferenceGroup(footer = component.note) {
                item { ValueRow(Strings.commonVersion(), component.version) }
                item { BasicComponent(title = Strings.aboutLicense(), summary = component.license) }
                component.url?.let { url ->
                    item {
                        ArrowPreference(
                            title = Strings.aboutUpstream(),
                            summary = url,
                            onClick = { openLink(context, url) },
                        )
                    }
                }
            }
        }
        if (component.copyright.isNotEmpty()) {
            textBlock(
                "copyright",
                component.copyright.joinToString("\n"),
                title = Strings.aboutCopyright(),
            )
        }
        if (component.parts.isNotEmpty()) {
            item(key = "parts") {
                PreferenceGroup(title = Strings.aboutIncludes()) {
                    component.parts.forEach { part ->
                        item {
                            BasicComponent(
                                title = part.name,
                                summary =
                                    listOfNotNull(
                                            "${part.version} · ${part.license}",
                                            part.copyright,
                                        )
                                        .joinToString("\n"),
                            )
                        }
                    }
                }
            }
        }
        if (component.files.isNotEmpty()) {
            textBlock(
                "files",
                component.files.joinToString("\n") { it.removePrefix(ThirdParty.APP_SOURCES) },
                title = Strings.aboutRepoFiles(),
            )
        }
        if (component.artifacts.isNotEmpty()) {
            textBlock(
                "artifacts",
                component.artifacts.joinToString("\n"),
                title = Strings.aboutArtifacts(),
            )
        }
        ids.forEachIndexed { index, id -> licenseText(id, texts[index]) }
    }
}

@Composable
internal fun CreditsScreen(onBack: () -> Unit) {
    val context = LocalContext.current
    MiuixPage(title = Strings.aboutCredits(), onBack = onBack) {
        item(key = "credits") {
            PreferenceGroup(footer = Strings.aboutUnofficial()) {
                CREDITS.forEach { credit ->
                    item {
                        ArrowPreference(
                            title = credit.name,
                            summary = credit.summary(),
                            onClick = { openLink(context, credit.url) },
                        )
                    }
                }
            }
        }
    }
}

private data class Credit(val name: String, val summary: () -> String, val url: String)

private val CREDITS =
    listOf(
        Credit("Miuix", Strings::aboutCreditMiuix, "https://github.com/compose-miuix-ui/miuix"),
        Credit(
            "Claude Code",
            Strings::aboutCreditClaudeCode,
            "https://github.com/anthropics/claude-code",
        ),
        Credit(
            "Antigravity CLI",
            Strings::aboutCreditAntigravity,
            "https://antigravity.google",
        ),
        Credit(
            "Codex CLI",
            Strings::aboutCreditCodex,
            "https://github.com/openai/codex",
        ),
    )

private fun LazyListScope.licenseText(id: String, text: String?) {
    item(key = "title:$id") {
        SmallTitle(text = Licenses.titles[id] ?: id, modifier = Modifier.semantics { heading() })
    }
    val paragraphs = text?.let { Licenses.paragraphs(it) }
    when {
        paragraphs == null ->
            item(key = "loading:$id") { PreferenceGroup { item { LoadingRow() } } }
        paragraphs.isEmpty() ->
            item(key = "missing:$id") {
                FooterHint(summary = Strings.aboutLicenseTextMissing(Licenses.asset(id)))
            }
        else -> textBlock("text:$id", paragraphs.joinToString("\n\n"), chunked = true)
    }
}

@Composable
private fun rememberAssetText(path: String): String? {
    val context = LocalContext.current
    val text by
        produceState<String?>(null, path) {
            value =
                withContext(Dispatchers.IO) {
                    runCatching { context.assets.open(path).bufferedReader().use { it.readText() } }
                        .getOrDefault("")
                }
        }
    return text
}

internal fun openLink(context: Context, url: String) {
    runCatching {
        context.startActivity(
            Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
}
