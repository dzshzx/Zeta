package com.dzshzx.zeta.core

import android.content.Context
import android.net.Uri
import androidx.core.content.FileProvider
import java.io.File
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

/**
 * 附件菜单「拍照」的照片文件：系统相机把照片写进缓存里的 [DIR]，经本包的 FileProvider（authority 是 `<包名>.images`，
 * `res/xml/zeta_shared_images.xml` 开放这个目录）拿到能写的地址。拍好的和选的图片一样当 [UriFile] 交给输入栏。都在主线程调用。
 */
object CameraPhotos {
    const val DIR = "camera"

    /** 这个进程里拍的照片的文件名：草稿在输入栏点开看原图时还读它们。 */
    private val current = mutableSetOf<String>()

    /** 给下一张照片起好文件名，返回交给相机写的地址。先删掉以前的进程留下的照片：草稿不随进程留着对它们的引用，没人再读。 */
    fun newTarget(context: Context, now: LocalDateTime = LocalDateTime.now()): Uri {
        val dir = File(context.cacheDir, DIR).apply { mkdirs() }
        dir.listFiles()?.filterNot { it.name in current }?.forEach { it.delete() }
        val name = "IMG_${now.format(DateTimeFormatter.ofPattern("yyyyMMdd_HHmmss"))}.jpg"
        current += name
        return FileProvider.getUriForFile(
            context,
            AppVariant.current.authority("images"),
            File(dir, name),
        )
    }

    /** 相机把照片写进了 [target]：记下它在用。拍照时进程被系统收走、回来才收到结果的，文件是上一个进程起的名，靠这里记上。 */
    fun keep(target: Uri) {
        target.lastPathSegment?.let { current += it }
    }

    /** 没拍成（取消了、没有相机应用）：删掉 [target] 那个文件。 */
    fun discard(context: Context, target: Uri) {
        val name = target.lastPathSegment ?: return
        current -= name
        File(File(context.cacheDir, DIR), name).delete()
    }
}
