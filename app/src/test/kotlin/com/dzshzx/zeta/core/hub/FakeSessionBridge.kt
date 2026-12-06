package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionSummary
import java.util.UUID

/** 轻量内存 [SessionHubBridge]，同步回推搜索结果，供不拉起真实 `zeta-hub` 的单测与截图测试使用。 */
internal open class FakeSessionBridge(
    private val sessionList: SessionList,
    private val source: () -> List<SessionSummary> = { sessionList.sessions },
) : SessionHubBridge {
    override fun refresh() = Unit

    override fun setAway(away: Boolean) = Unit

    override fun listOnly(backend: String) = Unit

    override fun listAll() = Unit

    override fun setSort(sort: SessionSort) = Unit

    override fun setSortSync(sort: SessionSort): Boolean = true

    override fun move(session: SessionRef, target: SessionRef, below: Boolean) = Unit

    override fun togglePin(backend: String, id: String) = Unit

    override fun listPins(): Set<String> = sessionList.pinnedKeys

    override fun importPins(pins: Collection<String>): Boolean {
        sessionList.replacePinnedKeys(pins.toSet())
        return true
    }

    override fun rename(backend: String, id: String, title: String) = Unit

    override fun archive(sessions: List<SessionRef>, archived: Boolean) = Unit

    override fun delete(sessions: List<SessionRef>) = Unit

    override fun end(sessions: List<SessionRef>) = Unit

    override fun search(query: String) {
        val needle = query.trim()
        val matched =
            source().filter {
                it.title.contains(needle, ignoreCase = true) ||
                    it.shownPreview.contains(needle, ignoreCase = true)
            }
        val pins = sessionList.pinnedKeys
        sessionList.applyHubPatch(
            HubSessionPatch(
                full = false,
                sideUpdated = true,
                searching = true,
                searchProgress = SessionSearchProgress.Done,
                sessions = matched,
                pinnedKeys = matched.filter { it.pinKey in pins }.mapTo(HashSet()) { it.pinKey },
                snippets = emptyMap(),
            ),
        )
    }

    override fun clearSearch() {
        sessionList.applyHubPatch(
            HubSessionPatch(
                full = false,
                sideUpdated = true,
                searching = false,
                searchProgress = SessionSearchProgress.Idle,
            ),
        )
    }

    override fun close() = Unit
}

/** 轻量内存 [DeviceHubBridge]，供不拉起真实 `zeta-hub` 的单测使用。 */
internal open class FakeDeviceBridge : DeviceHubBridge {
    override fun addProbed(token: String): Result<AddedHost> =
        Result.failure(UnsupportedOperationException("addProbed not stubbed"))

    override fun addDirect(
        target: String,
        via: RemoteHost.Via,
        home: String,
        hostname: String?,
        hostKey: String?,
        key: String?,
        claude: String,
        agy: String,
        codex: String,
        system: String,
    ): Result<AddedHost> =
        Result.success(
            AddedHost(
                RemoteHost(
                    id = "r-" + UUID.randomUUID().toString().take(8),
                    customName = null,
                    target = target,
                    home = home,
                    defaultCwd = home,
                    via = via,
                    hostKey = hostKey,
                    hostname = hostname,
                    key = key.takeIf { via == RemoteHost.Via.Direct },
                ),
            ),
        )

    override fun removeDevice(id: String) = Unit

    override fun setConnected(id: String, connected: Boolean, onDone: (() -> Unit)?) {
        onDone?.invoke()
    }

    override fun renameDevice(id: String, name: String) = Unit

    override fun setDeviceCwd(id: String, path: String) = Unit

    override fun setDeviceCwdSync(id: String, path: String): Boolean = true

    override fun selectBackend(backend: String) = Unit

    override fun setDeviceVia(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String?,
    ): Result<Unit> = Result.success(Unit)

    override fun trustHostKey(id: String, hostKey: String) = Unit

    override fun setDeviceKey(id: String, key: String?) = Unit

    override fun clearDeviceKey(keyId: String) = Unit

    override fun checkDevice(id: String): DeviceCheckResult = DeviceCheckResult.Ok(summary = "")

    override fun openDirPicker(
        id: String,
        mode: RemoteDirPickerMode,
        current: String,
    ): Result<RemoteDirPickerSnapshot> =
        Result.success(
            RemoteDirPickerSnapshot(
                pickerId = "dp-fake",
                stateSeq = 1L,
                path = current.ifEmpty { "/" },
                input = current.ifEmpty { "/" },
                loading = true,
            ),
        )

    override fun goDirPicker(
        pickerId: String,
        action: String,
        path: String,
        name: String,
        input: String?,
    ): Result<RemoteDirPickerSnapshot> =
        Result.success(
            RemoteDirPickerSnapshot(
                pickerId = pickerId,
                stateSeq = 2L,
                path = path.ifEmpty { "/" },
                input = path.ifEmpty { "/" },
                canConfirm = true,
            ),
        )

    override fun confirmDirPicker(
        pickerId: String,
        input: String?,
    ): Result<RemoteDirPickerSnapshot> =
        Result.success(
            RemoteDirPickerSnapshot(
                pickerId = pickerId,
                stateSeq = 3L,
                path = input.orEmpty().ifEmpty { "/" },
                canConfirm = true,
                confirmOutcome = RemoteDirConfirmOutcome.Accept,
                confirmPath = input.orEmpty().ifEmpty { "/" },
            ),
        )

    override fun closeDirPicker(pickerId: String) = Unit

    override fun checkDeviceCwd(id: String, path: String): Result<RemoteCwdCheck> =
        Result.success(RemoteCwdCheck(path = path))

    override fun configHosts(): Result<List<String>> = Result.success(emptyList())

    override fun ensureLocalHelper(): Result<String> =
        Result.failure(IllegalStateException("假桥接不装 zeta-helper"))

    override fun ensureSynced(): Boolean = true

    override fun close() = Unit
}
