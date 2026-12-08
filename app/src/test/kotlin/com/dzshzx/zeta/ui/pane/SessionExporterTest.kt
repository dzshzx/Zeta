package com.dzshzx.zeta.ui.pane

import android.app.Application
import android.content.ContentProvider
import android.content.ContentValues
import android.content.Intent
import android.content.pm.ProviderInfo
import android.database.Cursor
import android.net.Uri
import android.os.Bundle
import android.os.ParcelFileDescriptor
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.io.File
import java.io.FileNotFoundException
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowContentResolver
import org.robolectric.shadows.ShadowToast

/** 验证 [saveExport] 与 [shareExport] 的 Robolectric 行为：写入目标 `Uri`、空导出清理文档、分享 `Intent` 构造以及超限/失败提示。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionExporterTest {
    @get:Rule val tempDirRule = TestDir("session-exporter-test")

    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val authority = "com.dzshzx.zeta.test.export"

    private lateinit var provider: FakeExportProvider
    private lateinit var transport: InMemoryHubTransport
    private lateinit var bridge: HubBridge

    @Before
    fun setUp() {
        ShadowToast.reset()
        provider =
            FakeExportProvider(tempDirRule.file).apply {
                attachInfo(
                    app,
                    ProviderInfo().apply { authority = this@SessionExporterTest.authority },
                )
                ShadowContentResolver.registerProviderInternal(authority, this)
            }
        transport = InMemoryHubTransport()
        val settings = Settings.of(app)
        lateinit var createdBridge: HubBridge
        val deviceSettings = DeviceSettingsStore(settings, bridgeProvider = { createdBridge })
        createdBridge = HubBridge(deviceSettings = deviceSettings) { transport }
        bridge = createdBridge
    }

    @After
    fun tearDown() {
        ShadowToast.reset()
        runCatching { bridge.close() }
        runCatching { transport.shutdown() }
    }

    private fun docUri(name: String): Uri = Uri.parse("content://$authority/doc/$name")

    private fun session(id: String) =
        SessionSummary(
            id = id,
            file = "/w/$id.jsonl",
            cwd = "/w",
            title = "标题-$id",
            preview = "",
            updated = 0L,
            backend = Backends.LOCAL,
        )

    @Test
    fun saveExportWritesCombinedMarkdownToUriAndReportsCount() {
        transport.onCore("sessions.export") { params ->
            when (params.str("session")) {
                "s1" ->
                    buildJsonObject {
                        put("title", "一")
                        put("markdown", "# 一\n")
                        put("file_name", "Zeta-一.md")
                    }
                "s2" ->
                    buildJsonObject {
                        put("title", "二")
                        put("markdown", "# 二\n")
                        put("file_name", "Zeta-二.md")
                    }
                else -> throw HubException("session missing")
            }
        }

        val batchUri = docUri("batch.md")
        val savedBatch = saveExport(app, bridge, Backends.LOCAL, listOf("s1", "s2"), batchUri)
        assertEquals(2, savedBatch)
        assertEquals("# 一\n\n---\n\n# 二\n", File(tempDirRule.file, "batch.md").readText())
        assertTrue(provider.deletedUris.isEmpty())
        assertEquals(Strings.sidebarExportedMany(2), exportedMessage(savedBatch, 2))

        val partialUri = docUri("partial.md")
        val savedPartial =
            saveExport(app, bridge, Backends.LOCAL, listOf("s1", "s-missing"), partialUri)
        assertEquals(1, savedPartial)
        assertEquals("# 一\n", File(tempDirRule.file, "partial.md").readText())
        assertEquals(Strings.sidebarExportedSome(1, 1), exportedMessage(savedPartial, 2))
    }

    @Test
    fun saveExportDiscardsEmptyDocumentAndReportsFailureWhenWriteFails() {
        transport.onCore("sessions.export") { throw HubException("export failed") }
        val emptyUri = docUri("empty.md")
        val savedEmpty = saveExport(app, bridge, Backends.LOCAL, listOf("s1"), emptyUri)
        assertEquals(0, savedEmpty)
        assertEquals(listOf(emptyUri), provider.deletedUris.toList())
        assertEquals(Strings.sidebarExportFailed(), exportedMessage(savedEmpty, 1))

        assertEquals(0, saveExport(app, null, Backends.LOCAL, listOf("s1"), docUri("null.md")))

        transport.onCore("sessions.export") {
            buildJsonObject {
                put("title", "一")
                put("markdown", "# 一\n")
                put("file_name", "Zeta-一.md")
            }
        }
        provider.failOpen = true
        val failWriteUri = docUri("fail-write.md")
        val savedFailedWrite = saveExport(app, bridge, Backends.LOCAL, listOf("s1"), failWriteUri)
        assertEquals(0, savedFailedWrite)
        assertTrue(failWriteUri in provider.deletedUris)
        assertEquals(Strings.sidebarExportFailed(), exportedMessage(savedFailedWrite, 1))
    }

    @Test
    fun shareExportLaunchesChooserWithActionSendAndNewTaskFlag() {
        val exactLimitMarkdown = "a".repeat(MaxShareChars)
        transport.onCore("sessions.export") { params ->
            val body = if (params.str("session") == "s-limit") exactLimitMarkdown else "# 正文"
            buildJsonObject {
                put("title", "分享标题")
                put("markdown", body)
                put("file_name", "Zeta-分享标题.md")
            }
        }

        runBlocking { shareExport(app, bridge, session("s1")) }
        val chooser = shadowOf(app).nextStartedActivity
        assertNotNull("应调起系统分享面板", chooser)
        assertEquals(Intent.ACTION_CHOOSER, chooser!!.action)
        assertTrue(
            "非 Activity 上下文分享必须携带 FLAG_ACTIVITY_NEW_TASK",
            (chooser.flags and Intent.FLAG_ACTIVITY_NEW_TASK) != 0,
        )
        assertEquals(Strings.sidebarShareChooser(), chooser.getStringExtra(Intent.EXTRA_TITLE))

        val send = chooser.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
        assertNotNull(send)
        assertEquals(Intent.ACTION_SEND, send!!.action)
        assertEquals("text/plain", send.type)
        assertEquals("分享标题", send.getStringExtra(Intent.EXTRA_SUBJECT))
        assertEquals("# 正文", send.getStringExtra(Intent.EXTRA_TEXT))
        assertEquals(0, ShadowToast.shownToastCount())

        runBlocking { shareExport(app, bridge, session("s-limit")) }
        val boundaryChooser = shadowOf(app).nextStartedActivity
        assertNotNull("恰好等于 MaxShareChars 时仍允许分享", boundaryChooser)
        assertEquals(0, ShadowToast.shownToastCount())
    }

    @Test
    fun shareExportBlocksOverMaxShareCharsAndReportsFailureToast() {
        transport.onCore("sessions.export") { params ->
            if (params.str("session") == "s-too-long") {
                buildJsonObject {
                    put("title", "超长")
                    put("markdown", "x".repeat(MaxShareChars + 1))
                    put("file_name", "Zeta-超长.md")
                }
            } else {
                throw HubException("export error")
            }
        }

        runBlocking { shareExport(app, bridge, session("s-too-long")) }
        assertNull("超过 MaxShareChars 不得发起分享 Intent", shadowOf(app).nextStartedActivity)
        assertEquals(Strings.sidebarShareTooLong(), ShadowToast.getTextOfLatestToast())

        ShadowToast.reset()
        runBlocking { shareExport(app, bridge, session("s-fail")) }
        assertNull(shadowOf(app).nextStartedActivity)
        assertEquals(Strings.sidebarExportFailed(), ShadowToast.getTextOfLatestToast())
    }

    private class FakeExportProvider(private val root: File) : ContentProvider() {
        var failOpen: Boolean = false
        val deletedUris = CopyOnWriteArrayList<Uri>()

        override fun onCreate(): Boolean = true

        override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
            if (failOpen) throw FileNotFoundException("simulated open failure: $uri")
            val name = uri.lastPathSegment ?: throw FileNotFoundException("missing file name: $uri")
            val target = File(root, name)
            target.parentFile?.mkdirs()
            return ParcelFileDescriptor.open(
                target,
                ParcelFileDescriptor.MODE_CREATE or
                    ParcelFileDescriptor.MODE_WRITE_ONLY or
                    ParcelFileDescriptor.MODE_TRUNCATE,
            )
        }

        override fun call(method: String, arg: String?, extras: Bundle?): Bundle? {
            if (method == "android:deleteDocument") {
                val uri = extras?.getParcelable("uri", Uri::class.java)
                if (uri != null) {
                    deletedUris += uri
                    uri.lastPathSegment?.let { File(root, it).delete() }
                }
                return Bundle.EMPTY
            }
            return super.call(method, arg, extras)
        }

        override fun query(
            uri: Uri,
            projection: Array<out String>?,
            selection: String?,
            selectionArgs: Array<out String>?,
            sortOrder: String?,
        ): Cursor? = null

        override fun getType(uri: Uri): String? = "text/markdown"

        override fun insert(uri: Uri, values: ContentValues?): Uri? = null

        override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int =
            0

        override fun update(
            uri: Uri,
            values: ContentValues?,
            selection: String?,
            selectionArgs: Array<out String>?,
        ): Int = 0
    }
}
