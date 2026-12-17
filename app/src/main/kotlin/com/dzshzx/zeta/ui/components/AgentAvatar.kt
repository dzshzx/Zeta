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
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.float
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 身份取自子代理 ID，列表顺序和运行状态改变时仍用同一图案。 */
@Composable
internal fun AgentAvatar(id: String, size: Dp = AgentRowAvatarSize) {
    val catalog = agentAvatarCatalog
    val shape = remember(id) { catalog.shapes[agentAvatarIndex(id)] }
    val dark = MiuixTheme.colorScheme.isDark
    val render = catalog.render
    val fill =
        catalog.colors[shape.color].copy(
            alpha = if (dark) render.darkFillAlpha else render.lightFillAlpha,
        )
    val edge =
        if (dark) {
            Color.Black.copy(alpha = render.darkStrokeAlpha)
        } else {
            Color.White.copy(alpha = render.lightStrokeAlpha)
        }
    val viewBox = render.viewBox.toFloat()
    val center = viewBox / 2f
    Canvas(Modifier.size(size)) {
        scale(this.size.minDimension / viewBox, pivot = Offset.Zero) {
            shape.paths.forEachIndexed { i, path ->
                val copies = if (i == 0) shape.copies else 1
                repeat(copies) { j ->
                    rotate(360f * j / copies, pivot = Offset(center, center)) {
                        drawPath(path, fill)
                        drawPath(path, edge, style = catalog.outline)
                    }
                }
            }
        }
    }
}

internal fun agentAvatarIndex(id: String): Int {
    val hash = id.fold(0L) { value, char -> (value * 31 + char.code) % Int.MAX_VALUE }
    return (hash % agentAvatarCatalog.shapes.size).toInt()
}

internal data class AgentAvatarRender(
    val viewBox: Int,
    val strokeWidth: Float,
    val lightFillAlpha: Float,
    val darkFillAlpha: Float,
    val lightStrokeAlpha: Float,
    val darkStrokeAlpha: Float,
)

internal class AgentShape(val color: Int, val copies: Int, val pathData: List<String>) {
    val paths by lazy { pathData.map { addPathNodes(it).toPath() } }
}

internal class AgentAvatarCatalog(
    val render: AgentAvatarRender,
    val colors: List<Color>,
    val shapes: List<AgentShape>,
) {
    val outline: Stroke = Stroke(width = render.strokeWidth, join = StrokeJoin.Round)

    companion object {
        private const val RESOURCE = "agent_avatars.json"

        fun loadBundled(): AgentAvatarCatalog {
            val raw =
                AgentAvatarCatalog::class.java.classLoader?.getResourceAsStream(RESOURCE)?.use {
                    it.readBytes().decodeToString()
                }
                    ?: error(
                        "包里没有子代理头像定义 $RESOURCE（app/build.gradle.kts 的 catalogResources 放进去）",
                    )
            return parse(Json.parseToJsonElement(raw).jsonObject)
        }

        private fun parse(root: JsonObject): AgentAvatarCatalog {
            val renderObj = root.getValue("render").jsonObject
            val render =
                AgentAvatarRender(
                    viewBox = renderObj.getValue("view_box").jsonPrimitive.int,
                    strokeWidth = renderObj.getValue("stroke_width").jsonPrimitive.float,
                    lightFillAlpha = renderObj.getValue("light_fill_alpha").jsonPrimitive.float,
                    darkFillAlpha = renderObj.getValue("dark_fill_alpha").jsonPrimitive.float,
                    lightStrokeAlpha = renderObj.getValue("light_stroke_alpha").jsonPrimitive.float,
                    darkStrokeAlpha = renderObj.getValue("dark_stroke_alpha").jsonPrimitive.float,
                )
            require(render.viewBox > 0) { "agent_avatars.json 的 view_box 非法：${render.viewBox}" }
            require(render.strokeWidth > 0f) {
                "agent_avatars.json 的 stroke_width 非法：${render.strokeWidth}"
            }
            val colors =
                root.getValue("colors").jsonArray.map { parseHexColor(it.jsonPrimitive.content) }
            require(colors.isNotEmpty()) { "agent_avatars.json 的 colors 为空" }
            val shapes =
                root.getValue("shapes").jsonArray.map { entry ->
                    val obj = entry.jsonObject
                    val color = obj.getValue("color").jsonPrimitive.int
                    val copies = obj.getValue("copies").jsonPrimitive.int
                    val paths = obj.getValue("paths").jsonArray.map { it.jsonPrimitive.content }
                    require(color in colors.indices) { "agent_avatars.json 的 color 越界：$color" }
                    require(copies > 0) { "agent_avatars.json 的 copies 非法：$copies" }
                    require(paths.isNotEmpty() && paths.all { it.isNotBlank() }) {
                        "agent_avatars.json 的 paths 非法"
                    }
                    AgentShape(color = color, copies = copies, pathData = paths)
                }
            require(shapes.isNotEmpty()) { "agent_avatars.json 的 shapes 为空" }
            return AgentAvatarCatalog(render = render, colors = colors, shapes = shapes)
        }

        private fun parseHexColor(hex: String): Color {
            require(hex.length == 6) { "agent_avatars.json 的色值必须是 6 位十六进制 RGB：$hex" }
            val rgb = hex.toInt(16)
            return Color(
                red = (rgb shr 16) and 255,
                green = (rgb shr 8) and 255,
                blue = rgb and 255,
            )
        }
    }
}

// 从打包进资源的 helper/agentavatar/agent_avatars.json 同步载入，和桌面端共享同一份配色、图案与渲染常量。
internal val agentAvatarCatalog: AgentAvatarCatalog by lazy { AgentAvatarCatalog.loadBundled() }
