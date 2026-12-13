package com.dzshzx.zeta.ui.components

import android.content.Context
import android.graphics.Typeface
import android.graphics.fonts.Font as PlatformFont
import android.graphics.fonts.FontFamily as PlatformFontFamily
import android.graphics.fonts.FontStyle as PlatformFontStyle
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.AndroidFont
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontLoadingStrategy
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp
import java.io.File
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.channels.FileChannel
import java.util.concurrent.ConcurrentHashMap

/** 跨端统一的五档字重，由内置可变字体集合 `ZetaSC-VF.ttc` 的连续 `wght` 轴渲染，确保中英文每档粗细一致。 */
object ZetaFontWeight {
    val Regular: FontWeight = FontWeight.Normal // 400：正文、副标题、未选中行、小标签
    val Medium: FontWeight = FontWeight.Medium // 500：按钮、底栏圆钮字形、表单标签、搜索命中
    val Emphasis: FontWeight = FontWeight(550) // 550：卡片与列表项主名、额度百分比
    val SemiBold: FontWeight = FontWeight.SemiBold // 600：选中态、标题栏/弹窗标题、Markdown H2–H6
    val Bold: FontWeight = FontWeight.Bold // 700：Markdown 粗体、H1、品牌名
}

/** 居中行高且不裁切首尾留白的排版行高样式，供正文、Markdown、输入框与多行等宽视图共用。 */
val EditorialLineHeightStyle: LineHeightStyle =
    LineHeightStyle(alignment = LineHeightStyle.Alignment.Center, trim = LineHeightStyle.Trim.None)

/**
 * 随包内置的正文比例可变字体 Zeta Sans SC（Inter + Noto Sans SC，位于 `assets/fonts/ZetaSC-VF.ttc` 第 0 槽位）。
 * 除五档默认字重外同时登记 800/900，使开启系统粗体字（`fontWeightAdjustment`）后各档仍保持层次；斜体交由系统合成，中英文一致倾斜。
 */
val ZetaSansFont: FontFamily by lazy { buildZetaFamily(SANS_TTC_INDEX) }

/**
 * 随包内置的等宽可变字体 Zeta Mono SC（Maple Mono Normal NL + Noto Sans SC，严格 2:1 宽比，位于
 * `assets/fonts/ZetaSC-VF.ttc` 第 1 槽位）。缺字（表情、生僻字等）由系统回退链补齐。
 */
val MonoFont: FontFamily by lazy { buildZetaFamily(MONO_TTC_INDEX) }

/** 将主题文字样式转为多行等宽样式，统一带上 [MonoFont]、行高与 [EditorialLineHeightStyle]。 */
fun TextStyle.mono(
    fontSize: TextUnit = this.fontSize,
    lineHeight: TextUnit = 18.sp,
): TextStyle =
    copy(
        fontFamily = MonoFont,
        fontSize = fontSize,
        lineHeight = lineHeight,
        lineHeightStyle = EditorialLineHeightStyle,
    )

/** 构造独立的多行等宽文字样式，供代码区与差异视图共用。 */
fun monoTextStyle(
    fontSize: TextUnit,
    lineHeight: TextUnit,
    color: Color = Color.Unspecified,
): TextStyle =
    TextStyle(
        fontFamily = MonoFont,
        fontSize = fontSize,
        lineHeight = lineHeight,
        lineHeightStyle = EditorialLineHeightStyle,
        color = color,
    )

private const val ASSET_PATH = "fonts/ZetaSC-VF.ttc"
private const val SANS_TTC_INDEX = 0
private const val MONO_TTC_INDEX = 1

private val RegisteredWeights =
    listOf(
        ZetaFontWeight.Regular,
        ZetaFontWeight.Medium,
        ZetaFontWeight.Emphasis,
        ZetaFontWeight.SemiBold,
        ZetaFontWeight.Bold,
        FontWeight.ExtraBold,
        FontWeight.Black,
    )

private fun buildZetaFamily(ttcIndex: Int): FontFamily =
    FontFamily(RegisteredWeights.map { weight -> ZetaTtcFont(ttcIndex, weight) })

internal class ZetaTtcFont(
    val ttcIndex: Int,
    override val weight: FontWeight,
) :
    AndroidFont(
        loadingStrategy = FontLoadingStrategy.Blocking,
        typefaceLoader = ZetaTtcTypefaceLoader,
        variationSettings = FontVariation.Settings(FontVariation.weight(weight.weight)),
    ) {
    override val style: FontStyle = FontStyle.Normal

    override fun equals(other: Any?): Boolean =
        other is ZetaTtcFont && ttcIndex == other.ttcIndex && weight == other.weight

    override fun hashCode(): Int = 31 * ttcIndex + weight.hashCode()
}

private object ZetaTtcTypefaceLoader : AndroidFont.TypefaceLoader {
    private val cache = ConcurrentHashMap<Int, Typeface>()
    @Volatile private var sharedBuffer: ByteBuffer? = null

    override fun loadBlocking(context: Context, font: AndroidFont): Typeface {
        val ttc = font as ZetaTtcFont
        val key = (ttc.ttcIndex shl 12) or ttc.weight.weight
        return cache.computeIfAbsent(key) {
            buildTypeface(context, ttc.ttcIndex, ttc.weight.weight)
        }
    }

    override suspend fun awaitLoad(context: Context, font: AndroidFont): Typeface =
        loadBlocking(context, font)

    /**
     * 优先通过 `openFd` 把 APK 内未压缩的 `.ttc` 直接只读内存映射，所有子族与字重共享同一只读页映射（零堆拷贝、按页换入）； 若在压缩包或单测环境下无法
     * `openFd`，退化为流式写入临时文件后只读 mmap（再删文件项，避免 40 MB 堆外峰值），最后再回退共享直接缓冲区。
     */
    private fun ttcBuffer(context: Context): ByteBuffer? {
        sharedBuffer?.let {
            return it
        }
        synchronized(this) {
            sharedBuffer?.let {
                return it
            }
            val loaded =
                mapAssetDirect(context) ?: mapAssetViaTempFile(context) ?: readAssetDirect(context)
            if (loaded != null) sharedBuffer = loaded
            return loaded
        }
    }

    private fun mapAssetDirect(context: Context): ByteBuffer? =
        try {
            context.assets.openFd(ASSET_PATH).use { afd ->
                val start = afd.startOffset
                val length = afd.declaredLength
                afd.createInputStream().use { fis ->
                    fis.channel.map(FileChannel.MapMode.READ_ONLY, start, length).asReadOnlyBuffer()
                }
            }
        } catch (_: Throwable) {
            null
        }

    private fun mapAssetViaTempFile(context: Context): ByteBuffer? {
        val dir = context.cacheDir ?: return null
        val temp =
            try {
                File.createTempFile("zeta-font-", ".ttc", dir)
            } catch (_: Throwable) {
                return null
            }
        return try {
            context.assets.open(ASSET_PATH).use { input ->
                temp.outputStream().use { output -> input.copyTo(output, bufferSize = 1 shl 16) }
            }
            RandomAccessFile(temp, "r").use { raf ->
                raf.channel.map(FileChannel.MapMode.READ_ONLY, 0L, raf.length()).asReadOnlyBuffer()
            }
        } catch (_: Throwable) {
            null
        } finally {
            temp.delete()
        }
    }

    private fun readAssetDirect(context: Context): ByteBuffer? =
        try {
            val bytes = context.assets.open(ASSET_PATH).use { it.readBytes() }
            ByteBuffer.allocateDirect(bytes.size)
                .apply {
                    put(bytes)
                    flip()
                }
                .asReadOnlyBuffer()
        } catch (_: Throwable) {
            null
        }

    private fun buildTypeface(context: Context, ttcIndex: Int, weight: Int): Typeface {
        val fallbackName = if (ttcIndex == MONO_TTC_INDEX) "monospace" else "sans-serif"
        return try {
            val buffer = ttcBuffer(context) ?: error("missing $ASSET_PATH")
            val platformFont =
                PlatformFont.Builder(buffer.duplicate())
                    .setTtcIndex(ttcIndex)
                    .setWeight(weight)
                    .setSlant(PlatformFontStyle.FONT_SLANT_UPRIGHT)
                    .setFontVariationSettings("'wght' $weight")
                    .build()
            val family = PlatformFontFamily.Builder(platformFont).build()
            Typeface.CustomFallbackBuilder(family)
                .setStyle(platformFont.style)
                .setSystemFallback(fallbackName)
                .build()
        } catch (_: Throwable) {
            val base = if (ttcIndex == MONO_TTC_INDEX) Typeface.MONOSPACE else Typeface.DEFAULT
            try {
                Typeface.create(base, weight, false)
            } catch (_: Throwable) {
                base
            }
        }
    }
}
