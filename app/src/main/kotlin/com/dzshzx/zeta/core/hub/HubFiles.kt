package com.dzshzx.zeta.core.hub

import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.OutputStream
import java.nio.file.AtomicMoveNotSupportedException
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.util.UUID

/** 原子写入 [file]：确保父目录存在，由 [write] 写同目录临时文件并 `sync`，再原子替换为目标文件。 */
internal fun writeFileAtomic(file: File, write: (OutputStream) -> Unit) {
    val parent = file.parentFile ?: throw IOException("missing parent dir for ${file.path}")
    if (parent.exists() && !parent.isDirectory) {
        throw IOException("parent is not a directory: ${parent.path}")
    }
    if (!parent.exists() && !parent.mkdirs()) {
        throw IOException("cannot create directory: ${parent.path}")
    }
    val temp = File(parent, ".${file.name}.tmp.${UUID.randomUUID()}")
    try {
        FileOutputStream(temp).use { out ->
            write(out)
            out.fd.sync()
        }
        moveReplacing(temp, file)
    } finally {
        if (temp.exists()) temp.delete()
    }
}

/** 用 [bytes] 原子替换 [file]，做法同 [writeFileAtomic]。 */
internal fun writeFileAtomic(file: File, bytes: ByteArray) =
    writeFileAtomic(file) { it.write(bytes) }

private fun moveReplacing(source: File, target: File) {
    try {
        Files.move(
            source.toPath(),
            target.toPath(),
            StandardCopyOption.REPLACE_EXISTING,
            StandardCopyOption.ATOMIC_MOVE,
        )
    } catch (_: AtomicMoveNotSupportedException) {
        Files.move(source.toPath(), target.toPath(), StandardCopyOption.REPLACE_EXISTING)
    }
}
