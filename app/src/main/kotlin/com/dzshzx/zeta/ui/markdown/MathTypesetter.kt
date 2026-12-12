package com.dzshzx.zeta.ui.markdown

import androidx.collection.LruCache
import androidx.compose.runtime.Immutable
import io.ratex.DisplayList

/**
 * 一个排好的公式。尺寸以 em 计（乘上字号的像素数就是像素），只与 LaTeX 和是否 display 模式有关，颜色、字号在绘制时才定，
 * 所以同一个结果可以跨主题、跨语气、跨字号复用。[displayList] 是 RaTeX 的显示列表；测试里的假引擎给 null。
 */
@Immutable
class MathLayout(
    val widthEm: Float,
    val heightEm: Float,
    val depthEm: Float,
    internal val displayList: DisplayList? = null,
)

internal fun interface MathEngine {
    fun layout(latex: String, display: Boolean): MathLayout?
}

internal object MathTypesetter {
    private const val MAX_ENTRIES = 256
    private const val MAX_CACHED_LATEX = 4096

    private class Entry(val layout: MathLayout?)

    private data class Key(val latex: String, val display: Boolean)

    private val cache = LruCache<Key, Entry>(MAX_ENTRIES)

    @Volatile
    var engine: MathEngine = RaTeXMathEngine
        set(value) {
            field = value
            cache.evictAll()
        }

    fun layout(latex: String, display: Boolean): MathLayout? {
        val trimmed = latex.trim()
        if (trimmed.isEmpty() || '\u0000' in trimmed) return null
        if (trimmed.length > MAX_CACHED_LATEX) return engine.layout(trimmed, display)
        val key = Key(trimmed, display)
        cache[key]?.let {
            return it.layout
        }
        val entry = Entry(engine.layout(trimmed, display))
        return (cache.putIfAbsentCompat(key, entry) ?: entry).layout
    }

    private fun LruCache<Key, Entry>.putIfAbsentCompat(key: Key, entry: Entry): Entry? =
        synchronized(this) {
            get(key)
                ?: run {
                    put(key, entry)
                    null
                }
        }
}
