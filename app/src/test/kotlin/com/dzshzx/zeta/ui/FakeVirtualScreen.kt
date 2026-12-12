package com.dzshzx.zeta.ui

import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import com.dzshzx.zeta.phone.VirtualScreen
import java.io.InputStream
import java.io.OutputStream

internal fun newFakeScreen(reader: ImageReader, worker: HandlerThread): VirtualScreen {
    val process =
        object : Process() {
            override fun getOutputStream(): OutputStream = OutputStream.nullOutputStream()

            override fun getInputStream(): InputStream = InputStream.nullInputStream()

            override fun getErrorStream(): InputStream = InputStream.nullInputStream()

            override fun waitFor(): Int = 0

            override fun exitValue(): Int = 0

            override fun destroy() = Unit
        }
    val constructor =
        VirtualScreen::class.java.declaredConstructors.first { it.parameterCount == 7 }
    constructor.isAccessible = true
    return constructor.newInstance(
        7,
        320,
        640,
        reader,
        worker,
        Handler(worker.looper),
        process,
    ) as VirtualScreen
}
