package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.vector.toPath
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 身份取自子代理 ID，列表顺序和运行状态改变时仍用同一图案。 */
@Composable
internal fun AgentAvatar(id: String, size: Dp = 24.dp) {
    val shape = remember(id) { agentShapes[agentAvatarIndex(id)] }
    val dark = MiuixTheme.colorScheme.isDark
    val fill = agentAvatarColors[shape.color].copy(alpha = if (dark) 0.9f else 0.74f)
    val edge = if (dark) Color.Black.copy(alpha = 0.68f) else Color.White.copy(alpha = 0.82f)
    Canvas(Modifier.size(size)) {
        scale(this.size.minDimension / 24f, pivot = Offset.Zero) {
            shape.paths.forEachIndexed { i, path ->
                val copies = if (i == 0) shape.copies else 1
                repeat(copies) { j ->
                    rotate(360f * j / copies, pivot = Offset(12f, 12f)) {
                        drawPath(path, fill)
                        drawPath(path, edge, style = outline)
                    }
                }
            }
        }
    }
}

internal fun agentAvatarIndex(id: String): Int {
    val hash = id.fold(0L) { value, char -> (value * 31 + char.code) % Int.MAX_VALUE }
    return (hash % agentShapes.size).toInt()
}

private val outline = Stroke(width = 0.72f, join = StrokeJoin.Round)

private class AgentShape(val color: Int, val copies: Int, vararg data: String) {
    val paths by lazy { data.map { addPathNodes(it).toPath() } }
}

// 和桌面端 agent_avatar.go 使用相同的 24×24 图案。第一条路径绕圆心等分，后面的路径只画一次。
private val agentShapes =
    listOf(
        AgentShape(0, 8, "M6 6 11 1Q12 0 13 1L18 6 12 12Z"),
        AgentShape(1, 4, "M6.6 7a5.4 5.4 0 1 0 10.8 0a5.4 5.4 0 1 0 -10.8 0Z"),
        AgentShape(2, 4, "M12 12C15 8 14 4 11 2.5C16 -1 23 3 21 9Q19 16 12 12Z"),
        AgentShape(
            3,
            4,
            "M1.6 6.9a5.3 5.3 0 1 0 10.6 0a5.3 5.3 0 1 0 -10.6 0Z",
            "M6.8 6.8H17.2V17.2H6.8Z",
            "M4.4 6.9a2.5 2.5 0 1 0 5 0a2.5 2.5 0 1 0 -5 0Z M4.4 17.1a2.5 2.5 0 1 0 5 0a2.5 2.5 0 1 0 -5 0Z M14.6 6.9a2.5 2.5 0 1 0 5 0a2.5 2.5 0 1 0 -5 0Z M14.6 17.1a2.5 2.5 0 1 0 5 0a2.5 2.5 0 1 0 -5 0Z",
        ),
        AgentShape(
            4,
            2,
            "M12 1 A11 11 0 0 1 23 12 H12Z M4 12 A8 8 0 0 1 12 4V12Z",
            "M4.9 12a7.1 7.1 0 1 0 14.2 0a7.1 7.1 0 1 0 -14.2 0Z",
        ),
        AgentShape(
            5,
            1,
            "M2.4 12a9.6 9.6 0 1 0 19.2 0a9.6 9.6 0 1 0 -19.2 0Z",
            "M10 3a2 2 0 0 1 4 0v18a2 2 0 0 1-4 0Z",
            "M3 10h18a2 2 0 0 1 0 4H3a2 2 0 0 1 0-4Z",
        ),
        AgentShape(
            6,
            1,
            "M1 12a11 11 0 1 0 22 0a11 11 0 1 0 -22 0Z",
            "M4.3 15a7.7 7.7 0 1 0 15.4 0a7.7 7.7 0 1 0 -15.4 0Z",
            "M7.3 18a4.7 4.7 0 1 0 9.4 0a4.7 4.7 0 1 0 -9.4 0Z",
        ),
        AgentShape(7, 8, "M12 12V3Q12 0 13.8 1.6L18.3 6Z"),
        AgentShape(8, 8, "M12 10C5 10 6 1 12 1Q15 1 16 4C12 4 10 6 12 10Z"),
        AgentShape(
            9,
            2,
            "M12 12 6 5 0.8 12 6 19Z M9.3 4a2.7 2.7 0 1 0 5.4 0a2.7 2.7 0 1 0 -5.4 0Z",
            "M8.8 12a3.2 3.2 0 1 0 6.4 0a3.2 3.2 0 1 0 -6.4 0Z",
        ),
        AgentShape(8, 4, "M10 3a2 2 0 0 1 4 0v8H10Z M13 8l4-4a2 2 0 0 1 3 3l-5 4Z"),
        AgentShape(
            0,
            4,
            "M13 12 4 3Q15 0 17 10L13 12Z",
            "M9.5 12a2.5 2.5 0 1 0 5 0a2.5 2.5 0 1 0 -5 0Z",
        ),
        AgentShape(3, 4, "M6 6Q6 1 12 1T18 6V12Q18 18 12 18T6 12Z"),
        AgentShape(
            1,
            6,
            "M12 12C7 7 9 1 12 1C15 1 17 7 12 12Z",
            "M9.4 12a2.6 2.6 0 1 0 5.2 0a2.6 2.6 0 1 0 -5.2 0Z",
        ),
        AgentShape(
            9,
            4,
            "M12 1 18 7 12 13 6 7Z M3 5a2 2 0 1 0 4 0a2 2 0 1 0 -4 0Z",
            "M8.5 12a3.5 3.5 0 1 0 7 0a3.5 3.5 0 1 0 -7 0Z",
        ),
        AgentShape(
            2,
            1,
            "M1.6 12a10.4 10.4 0 1 0 20.8 0a10.4 10.4 0 1 0 -20.8 0Z",
            "M6.6 7.5a5.4 5.4 0 1 0 10.8 0a5.4 5.4 0 1 0 -10.8 0Z M6.6 16.5a5.4 5.4 0 1 0 10.8 0a5.4 5.4 0 1 0 -10.8 0Z",
            "M2.1 12a5.4 5.4 0 1 0 10.8 0a5.4 5.4 0 1 0 -10.8 0Z M11.1 12a5.4 5.4 0 1 0 10.8 0a5.4 5.4 0 1 0 -10.8 0Z",
        ),
        AgentShape(
            6,
            1,
            "M1.6 12a10.4 10.4 0 1 0 20.8 0a10.4 10.4 0 1 0 -20.8 0Z",
            "M3 12a6 6 0 1 0 12 0a6 6 0 1 0 -12 0Z M9 12a6 6 0 1 0 12 0a6 6 0 1 0 -12 0Z",
            "M6 9a6 6 0 1 0 12 0a6 6 0 1 0 -12 0Z M6 15a6 6 0 1 0 12 0a6 6 0 1 0 -12 0Z",
        ),
        AgentShape(4, 2, "M5 3H19Q21 3 20 5L13 18Q12 20 11 18L4 5Q3 3 5 3Z"),
        AgentShape(10, 4, "M4 6H20a2 2 0 0 1 0 4H4a2 2 0 0 1 0-4Z"),
        AgentShape(0, 8, "M12 0.8 15 8 12 12 9 8Z", "M9 12a3 3 0 1 0 6 0a3 3 0 1 0 -6 0Z"),
        AgentShape(
            3,
            4,
            "M12 12 7.5 6C4 1.8 9 -1 12 3C15 -1 20 1.8 16.5 6Z",
            "M12 8 16 12 12 16 8 12Z",
        ),
        AgentShape(
            1,
            4,
            "M12 12C4 15 -2 3 4 2Q11 1 12 12Z M10.3 2.5a1.7 1.7 0 1 0 3.4 0a1.7 1.7 0 1 0 -3.4 0Z",
        ),
        AgentShape(9, 4, "M12 1L18 7 12 13 6 7Z", "M12 8 16 12 12 16 8 12Z"),
        AgentShape(
            2,
            1,
            "M7 7a5 5 0 1 0 10 0a5 5 0 1 0 -10 0Z M7 17a5 5 0 1 0 10 0a5 5 0 1 0 -10 0Z",
            "M2 12a5 5 0 1 0 10 0a5 5 0 1 0 -10 0Z M12 12a5 5 0 1 0 10 0a5 5 0 1 0 -10 0Z",
        ),
        AgentShape(7, 8, "M12 12Q6 8 12 1Q17 6 12 12Z"),
        AgentShape(
            6,
            3,
            "M12 15Q4 10 12 1Q20 10 12 15Z",
            "M7.6 12a4.4 4.4 0 1 0 8.8 0a4.4 4.4 0 1 0 -8.8 0Z",
        ),
        AgentShape(4, 8, "M9 5a3 3 0 0 1 6 0L12 14Z", "M12 8 16 12 12 16 8 12Z"),
        AgentShape(10, 4, "M6 3H12V12H3V6Z", "M9 2H15V22H9Z"),
    )
