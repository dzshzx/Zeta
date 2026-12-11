package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.LocalContentColor

/**
 * 输入栏底栏的模型按钮（在权限模式与思考强度之间）：按中枢给的图标键（[com.dzshzx.zeta.core.conv.ComposerModelMenu.iconKey]）画图标，
 * 点开是模型菜单（含切换工具），长按与读屏给出模型全名。不能切换时变灰、不隐藏。
 */
@Composable
internal fun ModelButton(conversation: Conversation) {
    val deviceSettings = LocalDeviceSettings.current
    val menu = conversation.composerModel
    val enabled = menu.canOpen || conversation.canSwitchHarness
    var expanded by remember(conversation) { mutableStateOf(false) }
    val show = expanded && enabled
    val entries = rememberAgentModelEntries(conversation, menu, show)
    Box {
        BarButton(
            description = Strings.composerModelDescription(conversation.shownModelName),
            onClick = {
                deviceSettings.ensureClaudeDefaults(conversation.backend, conversation.harness)
                expanded = true
            },
            enabled = enabled,
        ) {
            ModelIcon(menu.iconKey)
        }
        AnchoredMenu(show = show, entries = entries, onDismiss = { expanded = false })
    }
}

/** 模型图标里的元素符号字号（dp，不随系统字号缩放：底栏圆钮大小固定，跟着放大会撑出圆钮）。 */
internal object ModelGlyph {
    /** 单字母元素（H、C）。 */
    val Single: Dp = 15.5.dp

    /** 双字母元素（Ne、Ar）。 */
    val Double: Dp = 13.5.dp

    /** Orchestrator 外框中间的元素符号。 */
    val Orchestrator: Dp = 11.dp

    /** Orchestrator 外框比 20dp 图标位大，画满 36dp 圆钮里的 26dp。 */
    val Halo: Dp = 26.dp
}

private val agyElements = mapOf("neon" to "Ne", "hydrogen" to "H", "carbon" to "C", "argon" to "Ar")

/** 按图标键画模型图标；认不出的键（含空串、codex.gpt）一律画通用图标。 */
@Composable
internal fun ModelIcon(
    key: String,
    single: Dp = ModelGlyph.Single,
    double: Dp = ModelGlyph.Double,
    orchestrator: Dp = ModelGlyph.Orchestrator,
) {
    modelVector(key)?.let {
        Icon(it, contentDescription = null)
        return
    }
    val orch = key.removePrefix("agy.orch").takeIf { it != key }
    if (orch != null) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                ZetaIcons.ModelOrchestratorHalo,
                contentDescription = null,
                modifier = Modifier.requiredSize(ModelGlyph.Halo),
            )
            agyElements[orch.removePrefix(".")]?.let { ElementGlyph(it, orchestrator) }
        }
        return
    }
    val symbol = agyElements[key.removePrefix("agy.")]
    if (key.startsWith("agy.") && symbol != null) {
        ElementGlyph(symbol, if (symbol.length == 1) single else double)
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

/** 元素符号：固定 dp 字号，双字母稍收字距；按字号微调上移抵消行高里的降部留白，使字符视觉垂直居中。 */
@Composable
private fun ElementGlyph(symbol: String, size: Dp) {
    val fontSize = with(LocalDensity.current) { size.toSp() }
    Text(
        modifier = Modifier.offset(y = -(size * 0.032f)),
        text = symbol,
        color = LocalContentColor.current,
        style =
            TextStyle(
                fontSize = fontSize,
                fontWeight = FontWeight.SemiBold,
                lineHeight = fontSize,
                letterSpacing = if (symbol.length > 1) (-0.025).em else 0.em,
            ),
        maxLines = 1,
        softWrap = false,
    )
}
