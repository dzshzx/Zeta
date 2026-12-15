package com.dzshzx.zeta.core

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import com.dzshzx.zeta.RobolectricTests
import java.io.ByteArrayOutputStream
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class ImagesTest {
    @Test
    fun fitsWithinTheLongestEdgeRounding() {
        assertEquals(470 to 1024, Images.fitWithin(1220, 2656, 1024))
        assertEquals(800 to 600, Images.fitWithin(800, 600, 1024))
        assertEquals(1568 to 1176, Images.fitWithin(4000, 3000, 1568))
        assertEquals(100 to 67, Images.fitWithin(300, 200, 100))
        assertEquals(1 to 100, Images.fitWithin(2, 1000, 100))
    }

    @Test
    fun squareCropKeepsTheShortEdgeWithoutUpscalingOrExceedingTheLimit() {
        assertEquals(320 to 240, Images.fitWithin(1600, 1200, 2048, cropPx = 240))
        assertEquals(240 to 320, Images.fitWithin(1200, 1600, 2048, cropPx = 240))
        assertEquals(64 to 48, Images.fitWithin(64, 48, 2048, cropPx = 240))
        assertEquals(2048 to 128, Images.fitWithin(4096, 256, 2048, cropPx = 240))
    }

    @Test
    fun decodesStraightToTheTargetSize() {
        val decoded =
            Images.decodeWithin(
                png(
                    Bitmap.createBitmap(300, 200, Bitmap.Config.ARGB_8888).apply {
                        eraseColor(Color.RED)
                    },
                ),
                100,
            )
        assertEquals(300, decoded.sourceWidth)
        assertEquals(200, decoded.sourceHeight)
        assertEquals(100, decoded.bitmap.width)
        assertEquals(67, decoded.bitmap.height)
        val small =
            Images.decodeWithin(png(Bitmap.createBitmap(40, 30, Bitmap.Config.ARGB_8888)), 100)
        assertEquals(40 to 30, small.bitmap.width to small.bitmap.height)
    }

    @Test
    fun scalesOnlyWhenTooLarge() {
        val small = Bitmap.createBitmap(40, 30, Bitmap.Config.ARGB_8888)
        assertSame(small, Images.scaleWithin(small, 100))
        val scaled = Images.scaleWithin(Bitmap.createBitmap(300, 200, Bitmap.Config.ARGB_8888), 100)
        assertEquals(100 to 67, scaled.width to scaled.height)
    }

    @Test
    fun transparentPixelsBecomeWhiteInJpeg() {
        val clear =
            Bitmap.createBitmap(8, 8, Bitmap.Config.ARGB_8888).apply {
                eraseColor(Color.TRANSPARENT)
            }
        assertTrue(clear.hasAlpha())
        val pixel = jpegPixel(Images.jpeg(clear, 80))
        assertTrue(
            "0x" + Integer.toHexString(pixel),
            Color.red(pixel) > 240 && Color.green(pixel) > 240 && Color.blue(pixel) > 240,
        )
    }

    @Test
    fun opaqueImagesKeepTheirColours() {
        val blue =
            Bitmap.createBitmap(8, 8, Bitmap.Config.ARGB_8888).apply {
                eraseColor(Color.BLUE)
                setHasAlpha(false)
            }
        assertFalse(blue.hasAlpha())
        val pixel = jpegPixel(Images.jpeg(blue, 90))
        assertTrue(
            "0x" + Integer.toHexString(pixel),
            Color.blue(pixel) > 200 && Color.red(pixel) < 40 && Color.green(pixel) < 40,
        )
    }

    @Test
    fun imageTypesAreSniffed() {
        fun bytes(vararg values: Int) = ByteArray(values.size) { values[it].toByte() }
        assertEquals("image/jpeg", imageMediaType(bytes(0xFF, 0xD8, 0xFF, 0xE0)))
        assertEquals(
            "image/png",
            imageMediaType(bytes(0x89, 'P'.code, 'N'.code, 'G'.code, 0x0D, 0x0A)),
        )
        assertEquals("image/gif", imageMediaType("GIF89a".toByteArray()))
        assertEquals(
            "image/webp",
            imageMediaType("RIFF\u0000\u0000\u0000\u0000WEBPVP8 ".toByteArray()),
        )
        assertNull(imageMediaType("RIFF\u0000\u0000\u0000\u0000WAVE".toByteArray()))
        assertNull(imageMediaType(ByteArray(0)))
    }

    @Test
    fun detectsAndRasterizesSvgSafely() {
        val svg =
            """
            <?xml version="1.0" encoding="UTF-8"?>
                        <svg xmlns="http://www.w3.org/2000/svg" width="20" height="10" viewBox="0 0 20 10">
                          <rect x="0" y="0" width="20" height="10" fill="#112233"/>
                          <image href="https://evil.invalid/pixel.png" width="10" height="10"/>
                        </svg>
            """
                .trimIndent()
                .toByteArray()
        assertTrue(Images.isSvg(svg))
        assertFalse(Images.isSvg("<!DOCTYPE html><html><svg/></html>".toByteArray()))
        assertFalse(Images.isSvg(byteArrayOf('<'.code.toByte(), 's'.code.toByte(), 0)))

        val decoded = Images.decodeWithin(svg, 200)
        val thumb = Images.decodeWithin(svg, 200, cropPx = 10)
        assertEquals(20 to 10, thumb.bitmap.width to thumb.bitmap.height)
        assertFalse(thumb.fullSize)
        assertTrue(decoded.fullSize)
        assertEquals(20, decoded.sourceWidth)
        assertEquals(10, decoded.sourceHeight)
        assertEquals(200, decoded.bitmap.width)
        assertEquals(100, decoded.bitmap.height)
        val center = decoded.bitmap.getPixel(100, 50)
        assertEquals(0x11, Color.red(center))
        assertEquals(0x22, Color.green(center))
        assertEquals(0x33, Color.blue(center))
    }

    private fun png(bitmap: Bitmap): ByteArray =
        ByteArrayOutputStream()
            .also { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
            .toByteArray()

    private fun jpegPixel(jpeg: ByteArray): Int {
        assertEquals("image/jpeg", imageMediaType(jpeg))
        return BitmapFactory.decodeByteArray(jpeg, 0, jpeg.size).getPixel(4, 4)
    }
}
