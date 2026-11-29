package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * 把归属中枢的设置（[HubMigration.HUB_SYNC_PREF_KEYS]：设备清单、界面设置、Claude 设置、置顶会话）推给 `zeta-hub`。
 *
 * `zeta-hub` 拉起时把 `hubDir/zeta.json` 读进内存，之后每次改动整份存盘，所以这个文件只由它写：这里只走 RPC（`devices.sync`、
 * `settings.sync`），不碰中枢的任何文件。[record] 在改动发生时按当时的值生成参数并并进待推的一份（同一参数后记的覆盖先记的），
 * 再到同步线程上推。中枢没拉起或还在初始化时，[ZetaHubClient.call] 会拉起它并等到就绪再发；推不成的参数留着， 中枢下一次就绪（[onStarted]）或再有改动时一起再推。
 */
internal class HubSettingsSync(private val client: () -> ZetaHubClient?) :
    ZetaHubClient.ChildObserver {
    private val lock = Any()
    private var pendingHosts: String? = null
    private val pendingParams = LinkedHashMap<String, JsonElement>()
    private val executor = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-sync").apply { isDaemon = true }
    }

    /** 记下 [settings] 中 [changedKeys] 的当前值并安排推送；与中枢无关的键忽略。任何线程上都能调用。 */
    fun record(settings: Settings, changedKeys: Set<String>) {
        val keys = changedKeys.intersect(HubMigration.HUB_SYNC_PREF_KEYS)
        if (keys.isEmpty()) return
        val hosts = if ("remoteHosts" in keys) RemoteHosts.encode(settings.remoteHosts) else null
        val params = settingsSyncParams(settings, keys)
        synchronized(lock) {
            hosts?.let { pendingHosts = it }
            pendingParams.putAll(params)
        }
        schedule()
    }

    /** 中枢（重新）就绪：把之前没推成的推上去。 */
    override fun onStarted(pid: Long) = schedule()

    /** 等已排队的推送做完（测试用）。 */
    fun flush(timeoutMs: Long) {
        runCatching { executor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
    }

    private fun schedule() {
        runCatching { executor.execute(::drain) }
    }

    private fun drain() {
        val (hosts, params) =
            synchronized(lock) {
                (pendingHosts to LinkedHashMap(pendingParams)).also {
                    pendingHosts = null
                    pendingParams.clear()
                }
            }
        if (hosts == null && params.isEmpty()) return
        val hub = client() ?: return requeue(hosts, params)
        // 设备清单先推：settings.sync 里的 backend 可能指向刚加的设备
        if (hosts != null && !push(hub, "devices.sync", buildJsonObject { put("hosts", hosts) })) {
            return requeue(hosts, params)
        }
        if (params.isNotEmpty() && !push(hub, "settings.sync", JsonObject(params))) {
            requeue(null, params)
        }
    }

    /** 没推成的放回去；排队期间又记下的更新值优先。 */
    private fun requeue(hosts: String?, params: Map<String, JsonElement>) {
        synchronized(lock) {
            if (hosts != null && pendingHosts == null) pendingHosts = hosts
            params.forEach { (key, value) -> pendingParams.putIfAbsent(key, value) }
        }
    }

    private fun push(hub: ZetaHubClient, method: String, params: JsonObject): Boolean =
        runCatching {
            hub.call(method, params)
        }
        .onFailure { err ->
            DiagLog.warn(
                DiagTopic.App,
                "同步设置到 zeta-hub 失败（$method），等它下次就绪再推：" + (err.message ?: err.javaClass.simpleName),
            )
        }
        .isSuccess

    companion object {
        private val CLAUDE_PREF_KEYS: Set<String> =
            setOf("remoteClaude", "autoCompact", "autoCompactPercent", "autoTitle")

        /** [settings] 中 [keys] 对应的 `settings.sync` 参数（`remoteHosts` 走 `devices.sync`，不在其中）。 */
        internal fun settingsSyncParams(settings: Settings, keys: Set<String>): JsonObject =
            buildJsonObject {
                putUiParams(settings, keys)
                putUpdateAndClaudeParams(settings, keys)
                if (HubMigration.KEY_PINNED_SESSIONS in keys) {
                    val pins = HubMigration.normalizePins(settings.pinnedSessions)
                    put(
                        "pinned_sessions",
                        buildJsonArray { pins.forEach { add(JsonPrimitive(it)) } },
                    )
                }
            }

        private fun JsonObjectBuilder.putUiParams(settings: Settings, keys: Set<String>) {
            if ("backend" in keys) put("backend", settings.backend)
            if ("paneAll" in keys) put("pane_all", settings.paneAll)
            if ("sessionSort" in keys) put("session_sort", settings.sessionSort.key)
            if ("dark" in keys) {
                put("dark_set", true)
                val dark = settings.darkTheme
                if (dark == null) put("dark", JsonNull) else put("dark", dark)
            }
            if ("autoLoadRemoteImages" in keys) {
                put("auto_load_remote_images", settings.autoLoadRemoteImages)
            }
        }

        private fun JsonObjectBuilder.putUpdateAndClaudeParams(
            settings: Settings,
            keys: Set<String>,
        ) {
            if ("autoUpdateCheck" in keys) put("auto_update_check", settings.autoUpdateCheck)
            if ("updateCheckedAt" in keys) put("update_checked_at", settings.updateCheckedAt)
            if ("updateNotified" in keys) put("update_notified", settings.updateNotified)
            if (keys.any { it in CLAUDE_PREF_KEYS }) {
                val items = remoteClaudeList(settings)
                put("remote_claude", buildJsonArray { items.forEach { add(JsonPrimitive(it)) } })
            }
        }

        /** 与当前 [Settings] 对齐的 `remoteClaude` 集合（含本机 `local/` 前缀项与各远程设备项，排序稳定）。 */
        private fun remoteClaudeList(settings: Settings): List<String> {
            val raw = settings.remoteClaude.map { "${it.key}=${it.value}" }
            val map = HubMigration.normalizeRemoteClaudePairs(raw)
            map["${Backends.LOCAL}/autoCompact"] = settings.autoCompact.toString()
            val pct = settings.autoCompactPercent
            if (pct != null && pct in 1..100) {
                map["${Backends.LOCAL}/autoCompactPercent"] = pct.toString()
            } else {
                map.remove("${Backends.LOCAL}/autoCompactPercent")
            }
            map["${Backends.LOCAL}/autoTitle"] = settings.autoTitle.toString()
            return map.entries.sortedBy { it.key }.map { "${it.key}=${it.value}" }
        }
    }
}
