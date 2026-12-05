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

/** 公式排版引擎：排不了（不认识的写法、引擎不可用）时返回 null。 */
internal fun interface MathEngine {
    fun layout(latex: String, display: Boolean): MathLayout?
}

/**
 * 进程级的公式排版入口：按（去掉首尾空白的 LaTeX，是否 display 模式）缓存结果，成功和失败都缓存，同一个公式只交给引擎排一次、
 * 每次拿到同一个结果对象（流式输出时前半句里已闭合的公式随尾部追加反复经过构建）。线程安全，解析线程直接调用。
 */
internal object MathTypesetter {
    private const val MAX_ENTRIES = 256
    private const val MAX_CACHED_LATEX = 4096

    private class Entry(val layout: MathLayout?)

    private data class Key(val latex: String, val display: Boolean)

    private val cache = LruCache<Key, Entry>(MAX_ENTRIES)

    /** 实际排版的引擎。测试换成假引擎时同时清空缓存，免得混进别的引擎排出的结果。 */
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

    /** 两个线程同时排同一个公式时，以先放进去的为准，保证拿到的是同一个对象。 */
    private fun LruCache<Key, Entry>.putIfAbsentCompat(key: Key, entry: Entry): Entry? =
        synchronized(this) {
            get(key)
                ?: run {
                    put(key, entry)
                    null
                }
        }
}
