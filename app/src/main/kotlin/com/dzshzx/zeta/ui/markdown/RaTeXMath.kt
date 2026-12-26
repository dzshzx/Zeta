package com.dzshzx.zeta.ui.markdown

import android.content.Context
import android.graphics.Canvas
import android.graphics.Typeface
import android.util.Log
import androidx.collection.LruCache
import androidx.compose.runtime.Immutable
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

internal object RaTeXMathEngine :
    MathEngine by NativeMathEngine(
        { latex, display ->
            RaTeXEngine.parseBlocking(latex, display, DEFAULT_INK)
        },
    )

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

    /** RaTeX 自带的加载清单里没有的字体。 */
    private val extraFontPaths = mapOf("Caligraphic-Bold" to "fonts/KaTeX_Caligraphic-Bold.ttf")

    private val started = AtomicBoolean(false)
    private val extra = ConcurrentHashMap<String, Typeface>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    var ready by mutableStateOf(false)
        private set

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
            for ((name, path) in extraFontPaths) {
                runCatching { Typeface.createFromAsset(app.assets, path) }
                    .onSuccess { extra[name] = it }
                    .onFailure { Log.w(TAG, "font $path: $it") }
            }
            if (loaded > 0) ready = true else failed = true
        }
    }

    fun typeface(name: String): Typeface =
        extra[name]
            ?: runCatching { RaTeXFontLoader.getTypeface(name) }.getOrNull()
            ?: Typeface.DEFAULT
}

private const val MATH_PAINTER_CACHE_MAX_ENTRIES = 128

private data class MathPainterKey(
    val layout: MathLayout,
    val fontPxBits: Int,
    val inkValue: ULong,
)

private val mathPainterCache = LruCache<MathPainterKey, MathPainter>(MATH_PAINTER_CACHE_MAX_ENTRIES)

/** 仅在 KaTeX 字体就绪（[MathFonts.ready]）时读写进程级 LRU 缓存，避免提前把系统默认字体永久缓存。 */
internal fun cachedMathPainter(layout: MathLayout, fontPx: Float, ink: Color): MathPainter {
    if (!MathFonts.ready) return MathPainter(layout, fontPx, ink)
    val key = MathPainterKey(layout, fontPx.toRawBits(), ink.value)
    mathPainterCache[key]?.let {
        return it
    }
    return MathPainter(layout, fontPx, ink).also { mathPainterCache.put(key, it) }
}

internal fun mathPainterCacheSizeForTest(): Int = mathPainterCache.size()

internal fun resetMathPainterCacheForTest() {
    mathPainterCache.evictAll()
}

/**
 * 按某个字号和颜色画一个排好的公式。尺寸以像素计：[ascent] 是基线以上、[descent] 是基线以下（各含 RaTeX 防裁切的 1px）， [width]
 * 是宽。没有显示列表（测试里的假引擎）时只占位不画。
 */
@Immutable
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
