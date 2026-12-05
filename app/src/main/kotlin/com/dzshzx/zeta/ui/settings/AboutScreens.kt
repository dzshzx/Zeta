package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.about.Component
import com.dzshzx.zeta.core.about.Licenses
import com.dzshzx.zeta.core.about.ThirdParty
import com.dzshzx.zeta.core.about.ZetaInfo
import com.dzshzx.zeta.core.update.AppUpdates
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.CardListSegment
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.textBlock
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.preference.ArrowPreference

/**
 * 设置首页的「关于」一组：版本（正式版点它检查更新，见 UpdateScreens.kt）、自动检查更新、源码、许可证（版权、授权说明和许可证全文在那一页）、开源许可、鸣谢、诊断，
 * 组下一行非官方声明（按界面语言出字）。
 */
@Composable
internal fun AboutGroup(hub: ConversationHub, onOpenSubPage: (SettingsSubPage) -> Unit) {
    val updates = AppUpdates.get(LocalContext.current)
    PreferenceGroup(title = Strings.aboutTitle(), footer = Strings.aboutUnofficial()) {
        item { VersionRow(updates, onOpenUpdate = { onOpenSubPage(SettingsSubPage.Update) }) }
        if (updates.enabled) item { AutoUpdateSwitch(hub) }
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

/**
 * 「许可证」：Zeta 的版权和授权说明，下面是 Apache-2.0 全文（仓根 LICENSE）。组下的授权说明按界面语言出字，写按哪个许可证授权、不提供担保、全文在下面；版权行另在
 * [ZetaInfo.COPYRIGHT]。
 */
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

/** 「开源许可」：手写的条目在上，Maven 依赖（构建时生成的清单）在下；点一项看它的版权和许可证全文。 */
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
            item(key = "maven-title") { SmallTitle(text = Strings.aboutLibraries()) }
            val list = maven
            if (list == null) {
                item(key = "maven-loading") { PreferenceGroup { item { LoadingRow() } } }
            } else {
                itemsIndexed(list, key = { _, c -> "m:${c.artifacts.first()}:${c.version}" }) {
                    index,
                    component ->
                    CardListSegment(index, list.size, footerBelow = true) {
                        ComponentRow(component) { open = component }
                    }
                }
                item(key = "maven-footer") {
                    FooterHint(
                        summary = Strings.aboutLibrariesFooter(list.size),
                    )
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

/** 一个组件：版本、许可证、上游，版权行、包含的部分，再是用到的每种许可证的全文。 */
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
            // Kotlin 源码的路径去掉公共的前缀，手机上一行放得下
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

/** 「鸣谢」：Zeta 参照和依靠的几个项目，点一行打开它的主页。 */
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

/** 鸣谢的一项：介绍（[summary]）是我们自己写的，显示时按界面语言取字。 */
private data class Credit(val name: String, val summary: () -> String, val url: String)

private val CREDITS =
    listOf(
        Credit(
            "Eta",
            Strings::aboutCreditEta,
            "https://github.com/Mangi-11/Eta",
        ),
        Credit("Miuix", Strings::aboutCreditMiuix, "https://github.com/compose-miuix-ui/miuix"),
        Credit("COUI 2", Strings::aboutCreditCoui, "https://github.com/suqi8/coui"),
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

/** 一种许可证的全文：分类标题，下面一张卡片里分段排；还没读出来时转圈，读不出时说一声。 */
private fun LazyListScope.licenseText(id: String, text: String?) {
    item(key = "title:$id") { SmallTitle(text = Licenses.titles[id] ?: id) }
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

/** assets 里的一份文本，在后台读；读不出时是空字符串。 */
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

/** 用系统浏览器打开链接。 */
internal fun openLink(context: Context, url: String) {
    runCatching {
        context.startActivity(
            Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
}
