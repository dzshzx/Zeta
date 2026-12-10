package com.dzshzx.zeta.core

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import java.io.ByteArrayOutputStream
import java.util.Base64

/** 生成一张纯色带文字标签的 PNG data URL，供图片解码、画廊与缩放测试使用。 */
internal fun testPicture(width: Int, height: Int, color: Int, label: String = ""): String {
    val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
    try {
        Canvas(bitmap).apply {
            drawColor(color)
            if (label.isNotEmpty()) {
                val paint =
                    Paint().apply {
                        this.color = Color.WHITE
                        textSize = minOf(width, height) / 3f
                        textAlign = Paint.Align.CENTER
                        isAntiAlias = true
                    }
                drawText(label, width / 2f, height / 2f + paint.textSize / 3, paint)
            }
        }
        val out = ByteArrayOutputStream()
        bitmap.compress(Bitmap.CompressFormat.PNG, 100, out)
        return "data:image/png;base64," + Base64.getEncoder().encodeToString(out.toByteArray())
    } finally {
        bitmap.recycle()
    }
}
