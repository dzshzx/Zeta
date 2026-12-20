package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
class ArchivedPrefsListStoreTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private data class ActiveItem(val id: String, val label: String)

    private data class ArchivedItem(val id: String, val label: String)

    private class TestStore :
        ArchivedPrefsListStore<ActiveItem, ArchivedItem>(
            key = "testArchivedList",
            decodePartitioned = { raw ->
                instance.decodeCount++
                decodePair(raw)
            },
            encodePartitioned = ::encodePair,
            archivedId = ArchivedItem::id,
            onChanged = { _, list -> instance.changedCalls += list },
        ) {
        var decodeCount = 0
        val changedCalls = mutableListOf<List<ActiveItem>>()
        val posted = ArrayDeque<() -> Unit>()

        init {
            instance = this
        }

        override fun postMain(block: () -> Unit) {
            posted.addLast(block)
        }

        fun drainMain() {
            while (posted.isNotEmpty()) {
                posted.removeFirst().invoke()
            }
        }

        fun archived(context: Context): List<ArchivedItem> = archivedItems(context)

        fun removeArchived(context: Context, id: String): Boolean = deleteArchived(context, id)

        companion object {
            lateinit var instance: TestStore

            private fun decodePair(raw: String?): Pair<List<ActiveItem>, List<ArchivedItem>> {
                if (raw.isNullOrBlank()) return emptyList<ActiveItem>() to emptyList()
                val arr = Json.parseToJsonElement(raw).jsonArray
                val active = mutableListOf<ActiveItem>()
                val archived = mutableListOf<ArchivedItem>()
                for (elem in arr) {
                    val obj = elem.jsonObject
                    val id = obj["id"]?.let { (it as JsonPrimitive).content } ?: continue
                    val label = obj["label"]?.let { (it as JsonPrimitive).content }.orEmpty()
                    val isArchived = obj["archived"]?.let { (it as JsonPrimitive).boolean } == true
                    if (isArchived) archived += ArchivedItem(id, label)
                    else active += ActiveItem(id, label)
                }
                return active to archived
            }

            private fun encodePair(
                active: List<ActiveItem>,
                archived: List<ArchivedItem>,
            ): String = buildJsonArray {
                for (item in active) {
                    add(
                        buildJsonObject {
                            put("id", item.id)
                            put("label", item.label)
                            put("archived", false)
                        },
                    )
                }
                for (item in archived) {
                    add(
                        buildJsonObject {
                            put("id", item.id)
                            put("label", item.label)
                            put("archived", true)
                        },
                    )
                }
            }
                .toString()

            fun encode(active: List<ActiveItem>, archived: List<ArchivedItem>): String =
                encodePair(active, archived)
        }
    }

    private fun writeRaw(key: String, value: String) {
        app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)
            .edit()
            .putString(key, value)
            .commit()
    }

    private fun readRaw(key: String): String? =
        app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE).getString(key, null)

    @Before
    fun setUp() {
        app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE).edit().clear().commit()
    }

    @Test
    fun loadParsesOnceAndPublishesBothInSingleCallback() {
        val store = TestStore()
        val active = listOf(ActiveItem("a1", "活跃一"))
        val archived = listOf(ArchivedItem("r1", "归档一"))
        writeRaw(store.key, TestStore.encode(active, archived))

        assertEquals(active, store.load(app))
        assertEquals(1, store.decodeCount)
        assertEquals("load 应只投递一次合并主线程回调", 1, store.posted.size)
        assertTrue(store.observed.isEmpty())
        assertTrue(store.archivedObserved.isEmpty())

        store.drainMain()
        assertEquals(active, store.observed)
        assertEquals(archived, store.archivedObserved)

        assertEquals(active, store.load(app))
        assertEquals("命中缓存不应重复解析", 1, store.decodeCount)
        assertEquals(0, store.posted.size)
    }

    @Test
    fun replaceArchivedOnlyWritesDiskAndSkipsOnChanged() {
        val store = TestStore()
        val active = listOf(ActiveItem("a1", "活跃一"))
        val archived1 = listOf(ArchivedItem("r1", "归档一"))
        val archived2 = listOf(ArchivedItem("r1", "归档一"), ArchivedItem("r2", "归档二"))
        writeRaw(store.key, TestStore.encode(active, archived1))
        store.load(app)
        store.drainMain()

        val result = store.replace(app, TestStore.encode(active, archived2))
        assertEquals(active, result)
        assertTrue("仅归档变化不得触发 onChanged", store.changedCalls.isEmpty())
        assertEquals(1, store.posted.size)
        assertEquals(TestStore.encode(active, archived2), readRaw(store.key))

        store.drainMain()
        assertEquals(active, store.observed)
        assertEquals(archived2, store.archivedObserved)
    }

    @Test
    fun replaceActiveAndArchivedParsesOncePublishesOnceAndCallsOnChanged() {
        val store = TestStore()
        val active1 = listOf(ActiveItem("a1", "旧活跃"))
        val active2 = listOf(ActiveItem("a2", "新活跃"))
        val archived1 = listOf(ArchivedItem("r1", "旧归档"))
        val archived2 = listOf(ArchivedItem("r2", "新归档"))
        writeRaw(store.key, TestStore.encode(active1, archived1))
        store.load(app)
        store.drainMain()
        store.decodeCount = 0

        val result = store.replace(app, TestStore.encode(active2, archived2))
        assertEquals(active2, result)
        assertEquals("replace 仅解析一次", 1, store.decodeCount)
        assertEquals("replace 仅投递一次合并回调", 1, store.posted.size)
        assertEquals(listOf(active2), store.changedCalls)

        store.drainMain()
        assertEquals(active2, store.observed)
        assertEquals(archived2, store.archivedObserved)
    }

    @Test
    fun deleteArchivedSkipsOnChangedAndWritesDisk() {
        val store = TestStore()
        val active = listOf(ActiveItem("a1", "活跃"))
        val archived = listOf(ArchivedItem("r1", "归档一"), ArchivedItem("r2", "归档二"))
        writeRaw(store.key, TestStore.encode(active, archived))
        store.load(app)
        store.drainMain()

        assertFalse(store.removeArchived(app, "missing"))
        assertEquals(0, store.posted.size)
        assertTrue(store.changedCalls.isEmpty())

        assertTrue(store.removeArchived(app, "r1"))
        assertTrue("deleteArchived 不得触发 onChanged", store.changedCalls.isEmpty())
        assertEquals(1, store.posted.size)
        assertEquals(listOf(ArchivedItem("r2", "归档二")), store.archived(app))
        assertEquals(
            TestStore.encode(active, listOf(ArchivedItem("r2", "归档二"))),
            readRaw(store.key),
        )

        store.drainMain()
        assertEquals(listOf(ArchivedItem("r2", "归档二")), store.archivedObserved)
        assertEquals(active, store.observed)
    }

    @Test
    fun staleQueuedPublishIsIgnoredAfterInvalidateCacheOrNewerMutation() {
        val store = TestStore()
        val activeOld = listOf(ActiveItem("a-old", "旧"))
        val archivedOld = listOf(ArchivedItem("r-old", "旧归档"))
        writeRaw(store.key, TestStore.encode(activeOld, archivedOld))

        store.load(app)
        assertEquals(1, store.posted.size)
        val staleLoadCallback = store.posted.removeFirst()

        store.invalidateCache()
        staleLoadCallback.invoke()
        assertTrue("invalidateCache 后旧 load 回调不得覆写 observed", store.observed.isEmpty())
        assertTrue(
            "invalidateCache 后旧 load 回调不得覆写 archivedObserved",
            store.archivedObserved.isEmpty(),
        )

        val activeNew = listOf(ActiveItem("a-new", "新"))
        val archivedNew = listOf(ArchivedItem("r-new", "新归档"))
        writeRaw(store.key, TestStore.encode(activeNew, archivedNew))
        store.load(app)
        store.drainMain()
        assertEquals(activeNew, store.observed)
        assertEquals(archivedNew, store.archivedObserved)

        // 仅改归档的 replace 回调被 invalidateCache 推进版本后也不得回写旧归档快照
        val archivedMid = listOf(ArchivedItem("r-mid", "中间态"))
        store.replace(app, TestStore.encode(activeNew, archivedMid))
        val staleArchivedCallback = store.posted.removeFirst()
        store.invalidateCache()
        staleArchivedCallback.invoke()
        assertEquals(
            "invalidateCache 后旧归档回调不得覆写 archivedObserved",
            archivedNew,
            store.archivedObserved,
        )

        // 先重载以消费 invalidateCache 后的首次 load 回调，再测连续两次 update 的版本拦截
        store.load(app)
        store.drainMain()
        val afterReloadActive = store.observed

        val activeV1 = listOf(ActiveItem("a-1", "一"))
        val activeV2 = listOf(ActiveItem("a-2", "二"))
        store.update(app) { activeV1 }
        val staleUpdate = store.posted.removeFirst()
        store.update(app) { activeV2 }
        val freshUpdate = store.posted.removeFirst()

        staleUpdate.invoke()
        assertEquals("旧 update 回调应被版本号拦截", afterReloadActive, store.observed)
        freshUpdate.invoke()
        assertEquals("最新 update 回调应生效", activeV2, store.observed)

        // deleteArchived 回调被 invalidateCache 推进版本后也不得覆写 archivedObserved
        store.removeArchived(app, "r-mid")
        val staleDeleteCallback = store.posted.removeFirst()
        store.invalidateCache()
        staleDeleteCallback.invoke()
        assertEquals(
            "invalidateCache 后旧 deleteArchived 回调不得覆写 archivedObserved",
            archivedMid,
            store.archivedObserved,
        )
    }

    @Test
    fun archivedOnlyMutationBeforePendingLoadDrainStillUpdatesObserved() {
        // 场景一：首次 load 排队未消费前调用 deleteArchived，消费后 observed 与 archivedObserved 须同步更新
        val deleteStore = TestStore()
        val active1 = listOf(ActiveItem("a1", "活跃一"))
        val archived1 = listOf(ArchivedItem("r1", "归档一"), ArchivedItem("r2", "归档二"))
        writeRaw(deleteStore.key, TestStore.encode(active1, archived1))

        assertEquals(active1, deleteStore.load(app))
        assertTrue(deleteStore.observed.isEmpty())
        assertTrue(deleteStore.removeArchived(app, "r1"))
        assertTrue("deleteArchived 不得触发 onChanged", deleteStore.changedCalls.isEmpty())
        assertEquals(2, deleteStore.posted.size)

        deleteStore.drainMain()
        assertEquals("deleteArchived 不得丢弃活跃列表发布", active1, deleteStore.observed)
        assertEquals(listOf(ArchivedItem("r2", "归档二")), deleteStore.archivedObserved)

        // 场景二：invalidateCache 后新 load 排队未消费前仅改归档的 replace，消费后两者均须为最新值
        val active2 = listOf(ActiveItem("a2", "新活跃"))
        val archived2 = listOf(ArchivedItem("r2", "归档二"), ArchivedItem("r3", "归档三"))
        deleteStore.invalidateCache()
        writeRaw(deleteStore.key, TestStore.encode(active2, archived1))

        assertEquals(active2, deleteStore.load(app))
        assertEquals(active1, deleteStore.observed)
        assertEquals(active2, deleteStore.replace(app, TestStore.encode(active2, archived2)))
        assertTrue("仅改归档的 replace 不得触发 onChanged", deleteStore.changedCalls.isEmpty())
        assertEquals(2, deleteStore.posted.size)

        deleteStore.drainMain()
        assertEquals("仅改归档的 replace 不得丢弃新活跃列表发布", active2, deleteStore.observed)
        assertEquals(archived2, deleteStore.archivedObserved)
    }
}
