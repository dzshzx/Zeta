package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.settings.choiceEntries
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun ModelButton(conversation: Conversation) {
    val deviceSettings = LocalDeviceSettings.current
    val menu = whileStarted { conversation.composerModel }
    val modelName = whileStarted { conversation.shownModelName }
    val enabled = menu.canOpen
    var expanded by remember(conversation) { mutableStateOf(false) }
    LaunchedEffect(enabled) { if (!enabled) expanded = false }
    val show = expanded && enabled
    val entries = rememberModelMenuEntries(conversation, menu, show)
    Box {
        BarButton(
            description = Strings.composerModelDescription(modelName),
            onClick = {
                deviceSettings.ensureHarnessDefaults(conversation.backend, conversation.harness)
                expanded = true
            },
            enabled = enabled,
        ) {
            ModelIcon(menu.iconKey, menu.iconSymbol)
        }
        AnchoredMenu(show = show, entries = entries, onDismiss = { expanded = false })
    }
}

@Composable
private fun rememberModelMenuEntries(
    conversation: Conversation,
    menu: ComposerModelMenu,
    show: Boolean,
): List<MenuEntry> {
    val opened = remember(conversation) { BooleanArray(1) }
    if (show) opened[0] = true
    if (!opened[0]) return emptyList()
    val lang = UiLanguage.current
    return remember(lang, menu, conversation) {
        buildModelMenuEntries(
            menu = menu,
            onSelectModel = conversation::chooseModel,
        )
    }
}

internal fun buildModelMenuEntries(
    menu: ComposerModelMenu,
    onSelectModel: (String?) -> Unit,
): List<MenuEntry> {
    if (!menu.canOpen) return emptyList()
    return choiceEntries(
        latest = menu.latest.map { it.value to it.name },
        older = menu.older.map { it.value to it.name },
        selected = menu.chosen,
        onPick = onSelectModel,
        orchestrators = menu.orchestrators.map { it.value to it.name },
    )
}

internal object ModelGlyph {
    val Single: Dp = 15.5.dp

    val Double: Dp = 13.5.dp

    val Orchestrator: Dp = 11.dp

    val Halo: Dp = 26.dp
}

@Composable
internal fun ModelIcon(
    key: String,
    symbol: String,
    single: Dp = ModelGlyph.Single,
    double: Dp = ModelGlyph.Double,
    orchestrator: Dp = ModelGlyph.Orchestrator,
) {
    modelVector(key)?.let {
        Icon(it, contentDescription = null)
        return
    }
    if (key == "agy.orch" || key.startsWith("agy.orch.")) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                ZetaIcons.ModelOrchestratorHalo,
                contentDescription = null,
                modifier = Modifier.requiredSize(ModelGlyph.Halo),
            )
            if (symbol.isNotEmpty()) ElementGlyph(symbol, orchestrator)
        }
        return
    }
    if (symbol.isNotEmpty()) {
        val multi = symbol.codePointCount(0, symbol.length) > 1
        ElementGlyph(symbol, if (multi) double else single)
    } else {
        Icon(ZetaIcons.ModelGeneric, contentDescription = null)
    }
}

private fun modelVector(key: String): ImageVector? =
    when (key) {
        "claude.fable" -> ZetaIcons.ModelClaudeFable
        "claude.opus" -> ZetaIcons.ModelClaudeOpus
        "claude.sonnet" -> ZetaIcons.ModelClaudeSonnet
        "claude.haiku" -> ZetaIcons.ModelClaudeHaiku
        "claude.mythos" -> ZetaIcons.ModelClaudeMythos
        "codex.astra" -> ZetaIcons.ModelCodexAstra
        "codex.sol" -> ZetaIcons.ModelCodexSol
        "codex.terra" -> ZetaIcons.ModelCodexTerra
        "codex.luna" -> ZetaIcons.ModelCodexLuna
        "default" -> ZetaIcons.ModelDefault
        else -> null
    }

@Composable
private fun ElementGlyph(symbol: String, size: Dp) {
    val fontSize = with(LocalDensity.current) { size.toSp() }
    Text(
        modifier = Modifier.offset(y = -(size * 0.032f)),
        text = symbol,
        color = LocalContentColor.current,
        style =
            MiuixTheme.textStyles.main.copy(
                fontSize = fontSize,
                fontWeight = ZetaFontWeight.Action,
                lineHeight = fontSize,
                letterSpacing =
                    if (symbol.codePointCount(0, symbol.length) > 1) (-0.025).em else 0.em,
            ),
        maxLines = 1,
        softWrap = false,
    )
}
