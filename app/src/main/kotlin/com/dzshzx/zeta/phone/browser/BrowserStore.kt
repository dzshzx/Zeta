package com.dzshzx.zeta.phone.browser

import android.content.Context
import android.os.Bundle
import com.dzshzx.zeta.core.KeystoreBox
import com.dzshzx.zeta.core.SecretBox
import com.dzshzx.zeta.core.replaceWith
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.File

/** 收起来的网页：WebView 的浏览记录 [state]，和它是按哪种布局开的。 */
internal class SavedPage(val state: Bundle, val layout: BrowserLayout)

/**
 * 网页的浏览记录存一份在磁盘上：息屏以后进程可能被系统收掉，下次要用时还能恢复。记录里可能有提交过的表单，所以加密着放在不备份的目录里； 放了超过 [MAX_AGE_MS]
 * 的不再用。读写都可能要几十毫秒，不在主线程上做。
 */
internal class BrowserStore(
    private val file: File,
    private val box: SecretBox = KeystoreBox("zeta-browser-page"),
    private val now: () -> Long = System::currentTimeMillis,
) {
    constructor(context: Context) : this(File(context.noBackupFilesDir, "browser-page"))

    @Synchronized
    fun save(page: SavedPage) {
        runCatching { file.replaceWith(box.seal(encode(page, now()))) }.onFailure { clear() }
    }

    /** 取出来，取过就删：留着的话下次恢复的是更早的页面。读不出、太旧的当没有。 */
    @Synchronized
    fun take(): SavedPage? {
        if (!file.exists()) return null
        val page = runCatching { decode(box.open(file.readBytes()), now()) }.getOrNull()
        clear()
        return page
    }

    @Synchronized
    fun clear() {
        file.delete()
    }

    companion object {
        const val MAX_AGE_MS = 24 * 60 * 60_000L
        private const val VERSION = 1

        /** WebView 存进 Bundle 的都是字节串，自己写格式：Parcel 的格式不保证换了系统版本还读得出。 */
        fun encode(page: SavedPage, at: Long): ByteArray {
            val out = ByteArrayOutputStream()
            val parts =
                page.state.keySet().mapNotNull { key ->
                    page.state.getByteArray(key)?.let { key to it }
                }
            DataOutputStream(out).run {
                writeInt(VERSION)
                writeLong(at)
                writeUTF(page.layout.id)
                writeInt(parts.size)
                for ((key, bytes) in parts) {
                    writeUTF(key)
                    writeInt(bytes.size)
                    write(bytes)
                }
            }
            return out.toByteArray()
        }

        fun decode(bytes: ByteArray, now: Long): SavedPage? {
            val input = DataInputStream(ByteArrayInputStream(bytes))
            if (input.readInt() != VERSION) return null
            if (now - input.readLong() !in 0..MAX_AGE_MS) return null
            val layout = BrowserLayout.of(input.readUTF()) ?: return null
            val state = Bundle()
            repeat(input.readInt()) {
                val key = input.readUTF()
                state.putByteArray(key, ByteArray(input.readInt()).also(input::readFully))
            }
            return SavedPage(state, layout).takeUnless { state.isEmpty }
        }
    }
}
