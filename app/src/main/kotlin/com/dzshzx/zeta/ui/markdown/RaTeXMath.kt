package com.dzshzx.zeta.ui.markdown

import android.content.Context
import android.graphics.Canvas
import android.graphics.Typeface
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import io.ratex.DisplayItem
import io.ratex.DisplayList
import io.ratex.RaTeXColor
import io.ratex.RaTeXEngine
import io.ratex.RaTeXException
import io.ratex.RaTeXFontLoader
import io.ratex.RaTeXRenderer
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.abs
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

private const val TAG = "ZetaMath"

/**
 * 排版时交给 RaTeX 的「没写颜色」记号色。RaTeX 把颜色烤进显示列表；用一个几乎不会有人写的颜色排版， 绘制时凡是这个颜色的部分换成正文色，写明了 `\color`
 * 的部分保留原色。这样排版结果和主题无关，可以跨主题复用。
 */
private const val DEFAULT_INK = 0xFF010203.toInt()

/** RaTeX 排版引擎（[MathTypesetter] 的默认引擎），用法见 [NativeMathEngine]。 */
internal object RaTeXMathEngine :
    MathEngine by NativeMathEngine(
        { latex, display ->
            RaTeXEngine.parseBlocking(latex, display, DEFAULT_INK)
        },
    )

/** 调原生排版库排公式。解析报错、参数非法以及原生层抛出的其他运行时异常（结果解码失败等）都只算这一个公式失败； 原生库加载失败时记一条警告，本进程之后全部按失败处理。 */
internal class NativeMathEngine(private val parse: (String, Boolean) -> DisplayList) : MathEngine {
    private val unavailable = AtomicBoolean(false)

    override fun layout(latex: String, display: Boolean): MathLayout? {
        if (unavailable.get() || latex.isBlank() || '\u0000' in latex) return null
        return try {
            val list = parse(latex, display)
            MathLayout(
                widthEm = list.width.toFloat(),
                heightEm = list.height.toFloat(),
                depthEm = list.depth.toFloat(),
                displayList = list,
            )
        } catch (_: RaTeXException) {
            null
        } catch (_: RuntimeException) {
            null
        } catch (e: LinkageError) {
            // 原生库没装上（UnsatisfiedLinkError，或静态初始化失败后的 NoClassDefFoundError）：之后的公式不再试
            if (unavailable.compareAndSet(false, true)) Log.w(TAG, "RaTeX unavailable: $e")
            null
        }
    }
}

/**
 * RaTeX 画公式用的 KaTeX 字体。第一次要画公式时在 IO 线程加载，进程内只加载一次；就绪前公式照常占位但不画。 一个 KaTeX
 * 字体都没加载上时算加载失败：这时按系统默认字体画出来的是乱码， 公式改为显示原文（[failed]）。
 */
internal object MathFonts {
    private const val ASSET_DIR = "fonts"

    /** RaTeX 自带的加载清单里没有的字体：资源路径到字体名。 */
    private val Extra = mapOf("Caligraphic-Bold" to "fonts/KaTeX_Caligraphic-Bold.ttf")

    private val started = AtomicBoolean(false)
    private val extra = ConcurrentHashMap<String, Typeface>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /** 字体是否就绪。快照状态：绘制时读，就绪后自动重画。 */
    var ready by mutableStateOf(false)
        private set

    /** 字体加载失败，公式一律显示原文。快照状态：组合时读，失败时自动换成原文。 */
    var failed by mutableStateOf(false)
        private set

    fun ensureLoaded(context: Context) {
        if (!started.compareAndSet(false, true)) return
        val app = context.applicationContext
        scope.launch {
            val loaded = runCatching {
                RaTeXFontLoader.loadFromAssets(app, ASSET_DIR)
            }
                .onFailure { Log.w(TAG, "KaTeX fonts: $it") }
                .getOrDefault(0)
            for ((name, path) in Extra) {
                runCatching { Typeface.createFromAsset(app.assets, path) }
                    .onSuccess { extra[name] = it }
                    .onFailure { Log.w(TAG, "font $path: $it") }
            }
            if (loaded > 0) ready = true else failed = true
        }
    }

    /** 按字体名取字体；个别字体名找不到时用系统默认字体。 */
    fun typeface(name: String): Typeface =
        extra[name]
            ?: runCatching { RaTeXFontLoader.getTypeface(name) }.getOrNull()
            ?: Typeface.DEFAULT
}

/**
 * 按某个字号和颜色画一个排好的公式。尺寸以像素计：[ascent] 是基线以上、[descent] 是基线以下（各含 RaTeX 防裁切的 1px）， [width]
 * 是宽。没有显示列表（测试里的假引擎）时只占位不画。
 */
internal class MathPainter(layout: MathLayout, fontPx: Float, ink: Color) {
    private val list = layout.displayList
    private val bleed = if (list != null && list.items.isNotEmpty()) 1f else 0f
    private val layoutAscent = layout.heightEm * fontPx
    val width: Float = layout.widthEm * fontPx
    val ascent: Float = layoutAscent + bleed
    val descent: Float = layout.depthEm * fontPx + bleed
    private val renderer = list?.let {
        RaTeXRenderer(it.recolored(ink), fontPx) { name -> MathFonts.typeface(name) }
    }

    /** 把公式画到 [canvas]：左边在 [left]，基线在 [baseline]。 */
    fun draw(canvas: Canvas, left: Float, baseline: Float) {
        val renderer = renderer ?: return
        val save = canvas.save()
        canvas.translate(left, baseline - ascent)
        renderer.draw(canvas)
        canvas.restoreToCount(save)
    }
}

/** 没写颜色的部分换成 [ink]；写明的颜色保留，[ink] 不是完全不透明时一起乘上它的透明度。 */
private fun DisplayList.recolored(ink: Color): DisplayList {
    val inkColor = RaTeXColor(ink.red, ink.green, ink.blue, ink.alpha)
    val alpha = ink.alpha
    fun map(color: RaTeXColor): RaTeXColor =
        when {
            color.isDefaultInk() -> inkColor
            alpha >= 1f -> color
            else -> RaTeXColor(color.r, color.g, color.b, color.a * alpha)
        }
    val mapped = items.map { item ->
        when (item) {
            is DisplayItem.GlyphPath -> item.copy(color = map(item.color))
            is DisplayItem.Line -> item.copy(color = map(item.color))
            is DisplayItem.Rect -> item.copy(color = map(item.color))
            is DisplayItem.Path -> item.copy(color = map(item.color))
            else -> item
        }
    }
    return DisplayList(width, height, depth, mapped)
}

private fun RaTeXColor.isDefaultInk(): Boolean {
    fun near(channel: Float, shift: Int): Boolean =
        abs(channel * 255f - ((DEFAULT_INK shr shift) and 0xFF)) < 0.5f
    return a >= 0.999f && near(r, 16) && near(g, 8) && near(b, 0)
}
