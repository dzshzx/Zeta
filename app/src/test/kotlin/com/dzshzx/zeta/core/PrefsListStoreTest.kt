package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
class PrefsListStoreTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private data class Item(val id: String, val label: String)

    private class TestStore :
        PrefsListStore<Item>(
            key = "testPrefsList",
            decode = { raw ->
                instance.decodeCount++
                decodeItems(raw)
            },
            encode = ::encodeItems,
            onChanged = { _, list -> instance.changedCalls += list },
        ) {
        var decodeCount = 0
        val changedCalls = mutableListOf<List<Item>>()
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

        companion object {
            lateinit var instance: TestStore

            fun decodeItems(raw: String?): List<Item> {
                if (raw.isNullOrBlank()) return emptyList()
                return Json.parseToJsonElement(raw).jsonArray.mapNotNull { elem ->
                    val obj = elem.jsonObject
                    val id = (obj["id"] as? JsonPrimitive)?.content ?: return@mapNotNull null
                    val label = (obj["label"] as? JsonPrimitive)?.content.orEmpty()
                    Item(id, label)
                }
            }

            fun encodeItems(items: List<Item>): String = buildJsonArray {
                for (item in items) {
                    add(
                        buildJsonObject {
                            put("id", item.id)
                            put("label", item.label)
                        },
                    )
                }
            }
                .toString()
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
    fun loadCachesResultAndReplaceWritesDiskAndCallsOnChanged() {
        val store = TestStore()
        val first = listOf(Item("a1", "一"))
        val second = listOf(Item("a2", "二"))
        writeRaw(store.key, TestStore.encodeItems(first))

        assertEquals(first, store.load(app))
        assertEquals(1, store.decodeCount)
        assertTrue(store.observed.isEmpty())
        store.drainMain()
        assertEquals(first, store.observed)

        assertEquals(first, store.load(app))
        assertEquals("命中缓存不应重复解析", 1, store.decodeCount)

        assertEquals(second, store.replace(app, TestStore.encodeItems(second)))
        assertEquals(listOf(second), store.changedCalls)
        assertEquals(TestStore.encodeItems(second), readRaw(store.key))
        store.drainMain()
        assertEquals(second, store.observed)
    }

    @Test
    fun staleQueuedPublishIsIgnoredAfterReloadOrNewerMutation() {
        val store = TestStore()
        val oldList = listOf(Item("a-old", "旧"))
        val newList = listOf(Item("a-new", "新"))
        writeRaw(store.key, TestStore.encodeItems(oldList))

        store.load(app)
        val staleLoad = store.posted.removeFirst()

        writeRaw(store.key, TestStore.encodeItems(newList))
        store.reload(app)
        val freshReload = store.posted.removeFirst()

        staleLoad.invoke()
        assertTrue("reload 后旧 load 回调不得覆写 observed", store.observed.isEmpty())
        freshReload.invoke()
        assertEquals(newList, store.observed)

        val v1 = listOf(Item("a-1", "一"))
        val v2 = listOf(Item("a-2", "二"))
        store.update(app) { v1 }
        val staleUpdate = store.posted.removeFirst()
        store.update(app) { v2 }
        val freshUpdate = store.posted.removeFirst()

        staleUpdate.invoke()
        assertEquals("旧 update 回调应被版本号拦截", newList, store.observed)
        freshUpdate.invoke()
        assertEquals("最新 update 回调应生效", v2, store.observed)
    }
}
