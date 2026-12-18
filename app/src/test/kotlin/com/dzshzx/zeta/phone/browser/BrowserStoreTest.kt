package com.dzshzx.zeta.phone.browser

import android.os.Bundle
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.SecretBox
import java.io.File
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@Category(RobolectricTests::class)
@RunWith(RobolectricTestRunner::class)
class BrowserStoreTest {
    @get:Rule val folder = TemporaryFolder()

    private var now = 1_000_000L
    private val file by lazy { File(folder.root, "page") }
    private val store by lazy { BrowserStore(file, Flipped, now = { now }) }

    private fun page() =
        SavedPage(
            Bundle().apply { putByteArray("history", "https://example.com/".toByteArray()) },
            BrowserLayout.Mobile,
        )

    @Test
    fun pageComesBackOnceWithItsLayout() {
        store.save(page())
        assertFalse("网址不该明着留在磁盘上", "example.com" in file.readText(Charsets.ISO_8859_1))

        val back = store.take()!!
        assertEquals(BrowserLayout.Mobile, back.layout)
        assertArrayEquals(
            "https://example.com/".toByteArray(),
            back.state.getByteArray("history"),
        )
        assertNull("取过就没有了", store.take())
    }

    @Test
    fun staleOrBrokenFilesAreDropped() {
        store.save(page())
        now += BrowserStore.MAX_AGE_MS + 1
        assertNull(store.take())

        file.writeText("junk")
        assertNull(store.take())
        assertFalse(file.exists())
    }

    private object Flipped : SecretBox {
        override fun seal(plain: ByteArray) =
            ByteArray(plain.size) { (plain[it].toInt() xor 0x5a).toByte() }

        override fun open(sealed: ByteArray) = seal(sealed)
    }
}
