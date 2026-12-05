package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 按比例填色的两种进度件：行尾带进度的胶囊按钮（版本更新），整行宽的细用量条（上下文、订阅额度）。

/** 进度胶囊的样子：空闲（主题色淡底主题色字）、进行中（按进度从左往右填主题色）。 */
enum class CapsuleLook {
    Idle,
    Loading,
}

/**
 * 行尾的胶囊按钮（如版本更新一行）：两个字或百分比，进行中时从左往右按 [progress] 填主题色。字画两层：底下一层主题色，上面一层白字只露出填了色的那一截，
 * 填充边线压在字中间时，左右两半各自看得清。
 */
@Composable
fun ProgressCapsule(
    text: String,
    look: CapsuleLook,
    progress: Float,
    onClick: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val filled = if (look == CapsuleLook.Loading) progress else 0f
    val clickModifier =
        if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier
    Box(
        Modifier.widthIn(min = 72.dp)
            .height(32.dp)
            .clip(CircleShape)
            .background(colors.tertiaryContainer)
            .drawBehind {
                drawRect(colors.primary, size = size.copy(width = size.width * filled))
            }
            .then(clickModifier),
        contentAlignment = Alignment.Center,
    ) {
        CapsuleText(text, colors.primary)
        if (filled > 0f) {
            Box(
                Modifier.matchParentSize()
                    .clearAndSetSemantics {}
                    .drawWithContent {
                        clipRect(right = size.width * filled) {
                            this@drawWithContent.drawContent()
                        }
                    },
                contentAlignment = Alignment.Center,
            ) {
                CapsuleText(text, colors.onPrimary)
            }
        }
    }
}

@Composable
private fun CapsuleText(text: String, color: Color) {
    Text(
        text = text,
        modifier = Modifier.padding(horizontal = 14.dp),
        style = MiuixTheme.textStyles.button,
        color = color,
        maxLines = 1,
    )
}

/** 6dp 高的用量条：底槽上按 [fraction] 填一段 [color]，为 0 时只画空槽。上下文和订阅额度共用。 */
@Composable
fun UsageBar(fraction: Float, color: Color) {
    val ink = MiuixTheme.colorScheme.onBackground
    val dark = MiuixTheme.colorScheme.isDark
    val clamped = if (fraction.isFinite()) fraction.coerceIn(0f, 1f) else 0f
    Box(
        Modifier.fillMaxWidth()
            .height(6.dp)
            .clip(RoundedCornerShape(3.dp))
            .background(ink.copy(alpha = if (dark) 0.12f else 0.07f)),
    ) {
        if (clamped > 0f) {
            Box(
                Modifier.fillMaxWidth(clamped)
                    .height(6.dp)
                    .clip(RoundedCornerShape(3.dp))
                    .background(color),
            )
        }
    }
}
