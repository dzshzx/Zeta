package com.dzshzx.zeta.shots

import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.performTextReplacement
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.RemoteDirConfirmOutcome
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.hub.RemoteDirPickerStatus
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import com.dzshzx.zeta.core.hub.wire.DeviceWire
import com.dzshzx.zeta.core.hub.wire.DirEntryWire
import com.dzshzx.zeta.core.hub.wire.DirPickerSnapshotWire
import com.dzshzx.zeta.core.hub.wire.DirShortcutWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.setup.RemoteDirPickerScreen
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Test

/** 远程主机目录选择器四种状态：正常浏览、路径栏输入未提交、目录进不去、连不上设备（含默认目录「仍然保存」确认框）。 */
class RemoteDirPickerShots : ShotTest() {
    private val host =
        RemoteHost(
            id = "r-00000001",
            customName = "工作站",
            target = "dev-box",
            home = "/home/ubuntu",
            defaultCwd = "/home/ubuntu/workspace",
        )

    private val shortcuts =
        listOf(
            DirShortcutWire(RemoteDirShortcutKind.Default.key, "/home/ubuntu/workspace"),
            DirShortcutWire(RemoteDirShortcutKind.Home.key, "/home/ubuntu"),
            DirShortcutWire(RemoteDirShortcutKind.Root.key, "/"),
            DirShortcutWire(
                RemoteDirShortcutKind.Recent.key,
                "/home/ubuntu/workspace/Zeta",
                "Zeta",
            ),
            DirShortcutWire(
                RemoteDirShortcutKind.Recent.key,
                "/home/ubuntu/workspace/fleet-state",
                "fleet-state",
            ),
            DirShortcutWire(
                RemoteDirShortcutKind.Recent.key,
                "/home/ubuntu/workspace/toolbox",
                "toolbox",
            ),
        )

    private val workspaceEntries =
        listOf(
            DirEntryWire("Zeta"),
            DirEntryWire("dingtalk-automation"),
            DirEntryWire("dotfiles"),
            DirEntryWire("fleet-state"),
            DirEntryWire("home-repo"),
            DirEntryWire("notes", target = "/mnt/data/notes"),
            DirEntryWire("toolbox"),
            DirEntryWire("xiaomi-retail"),
        )

    private fun encode(snap: DirPickerSnapshotWire) =
        HubWireJson.encodeObject(DirPickerSnapshotWire.serializer(), snap)

    private fun runtimeWith(transport: InMemoryHubTransport): ZetaRuntime {
        transport.setSnapshot(
            StateWire(
                seq = 1L,
                devices =
                    listOf(
                        DeviceWire(
                            id = host.id,
                            name = host.customName.orEmpty(),
                            customName = host.customName.orEmpty(),
                            target = host.target,
                            home = host.home,
                            defaultCwd = host.defaultCwd,
                        ),
                    ),
                backend = host.id,
            ),
        )
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                backendUpdated = true,
                backend = host.id,
            ),
        )
        return runtime
    }

    private fun openSnap(path: String, parent: String) =
        DirPickerSnapshotWire(
            pickerId = "dp-1",
            stateSeq = 1L,
            path = path,
            parent = parent,
            input = path,
            status = RemoteDirPickerStatus.Ready.key,
            loading = true,
            shortcuts = shortcuts,
            canConfirm = false,
        )

    private fun normalTransport(): InMemoryHubTransport =
        InMemoryHubTransport()
            .onCall("dirpicker.open") {
                encode(openSnap("/home/ubuntu/workspace", "/home/ubuntu"))
            }
            .onCall("dirpicker.go") { params ->
                val pickerId = (params["picker_id"] as? JsonPrimitive)?.content.orEmpty()
                val path = (params["path"] as? JsonPrimitive)?.content.orEmpty()
                val resolved = path.ifEmpty { "/home/ubuntu/workspace" }
                encode(
                    DirPickerSnapshotWire(
                        pickerId = pickerId,
                        stateSeq = 2L,
                        path = resolved,
                        parent = "/home/ubuntu",
                        input = resolved,
                        status = RemoteDirPickerStatus.Ready.key,
                        entries = workspaceEntries,
                        shortcuts = shortcuts,
                        canConfirm = true,
                    ),
                )
            }
            .onCall("dirpicker.set") { params ->
                // 中枢的 hub/dirpicker.State 收到改过的路径栏后报未提交、列表变淡、不能确认
                val pickerId = (params["picker_id"] as? JsonPrimitive)?.content.orEmpty()
                val input = (params["input"] as? JsonPrimitive)?.content.orEmpty()
                encode(
                    DirPickerSnapshotWire(
                        pickerId = pickerId,
                        stateSeq = 3L,
                        path = "/home/ubuntu/workspace",
                        parent = "/home/ubuntu",
                        input = input,
                        status = RemoteDirPickerStatus.Editing.key,
                        entries = workspaceEntries,
                        shortcuts = shortcuts,
                        dirty = true,
                        dimList = true,
                    ),
                )
            }

    /** ① 正常浏览：路径栏、快捷入口、上级目录、文件夹列表（含符号链接副标题）、底部可用蓝色按钮。 */
    @Test
    fun normal() {
        val runtime = runtimeWith(normalTransport())
        shoot("remote-dir-picker-normal") {
            ProvideAppModules(runtime) {
                RemoteDirPickerScreen(
                    backend = host.id,
                    mode = RemoteDirPickerMode.NewChat,
                    initialPath = "/home/ubuntu/workspace",
                    onSelected = {},
                    onBack = {},
                )
            }
        }
    }

    /** ② 手动输入路径（未提交）：路径栏高亮边框与「前往」，原列表变淡，底部按钮置灰。 */
    @Test
    fun editing() {
        val runtime = runtimeWith(normalTransport())
        shoot(
            "remote-dir-picker-editing",
            prepare = {
                onNode(hasSetTextAction()).performTextReplacement("/srv/projects/sto")
            },
        ) {
            ProvideAppModules(runtime) {
                RemoteDirPickerScreen(
                    backend = host.id,
                    mode = RemoteDirPickerMode.NewChat,
                    initialPath = "/home/ubuntu/workspace",
                    onSelected = {},
                    onBack = {},
                )
            }
        }
    }

    /** ③ 目录进不去：只留「上级目录」卡片与下方红字原因，底部按钮置灰。 */
    @Test
    fun problem() {
        val transport =
            InMemoryHubTransport()
                .onCall("dirpicker.open") {
                    encode(openSnap("/srv/projects/stocktake", "/srv/projects"))
                }
                .onCall("dirpicker.go") { params ->
                    val pickerId = (params["picker_id"] as? JsonPrimitive)?.content.orEmpty()
                    encode(
                        DirPickerSnapshotWire(
                            pickerId = pickerId,
                            stateSeq = 2L,
                            path = "/srv/projects/stocktake",
                            parent = "/srv/projects",
                            input = "/srv/projects/stocktake",
                            status = RemoteDirPickerStatus.Problem.key,
                            problemKind = "denied",
                            problem = "无权限访问「工作站」上的 /srv/projects/stocktake",
                            shortcuts = shortcuts,
                            canConfirm = false,
                        ),
                    )
                }
        val runtime = runtimeWith(transport)
        shoot("remote-dir-picker-problem") {
            ProvideAppModules(runtime) {
                RemoteDirPickerScreen(
                    backend = host.id,
                    mode = RemoteDirPickerMode.NewChat,
                    initialPath = "/srv/projects/stocktake",
                    onSelected = {},
                    onBack = {},
                )
            }
        }
    }

    /** ④ 连不上设备：原因、重试、提示文字；默认工作目录点「使用此目录」弹出「无法核对这个目录」确认框。 */
    @Test
    fun unreachable() {
        val reason = "「工作站」无响应（超时）"
        val targetPath = "/home/ubuntu/workspace/Zeta"
        val transport =
            InMemoryHubTransport()
                .onCall("dirpicker.open") {
                    encode(openSnap(targetPath, "/home/ubuntu/workspace"))
                }
                .onCall("dirpicker.go") { params ->
                    val pickerId = (params["picker_id"] as? JsonPrimitive)?.content.orEmpty()
                    encode(
                        DirPickerSnapshotWire(
                            pickerId = pickerId,
                            stateSeq = 2L,
                            path = targetPath,
                            parent = "/home/ubuntu/workspace",
                            input = targetPath,
                            status = RemoteDirPickerStatus.Unreachable.key,
                            unreachable = reason,
                            shortcuts = shortcuts,
                            canConfirm = true,
                        ),
                    )
                }
                .onCall("dirpicker.confirm") { params ->
                    val pickerId = (params["picker_id"] as? JsonPrimitive)?.content.orEmpty()
                    encode(
                        DirPickerSnapshotWire(
                            pickerId = pickerId,
                            stateSeq = 3L,
                            path = targetPath,
                            parent = "/home/ubuntu/workspace",
                            input = targetPath,
                            status = RemoteDirPickerStatus.Unreachable.key,
                            unreachable = reason,
                            shortcuts = shortcuts,
                            canConfirm = true,
                            confirmOutcome = RemoteDirConfirmOutcome.AskSave.key,
                            confirmPath = targetPath,
                            uncheckedReason = reason,
                        ),
                    )
                }
        val runtime = runtimeWith(transport)
        shoot(
            "remote-dir-picker-unreachable",
            prepare = { tap(Strings.dirPickerUseThisDir()) },
        ) {
            ProvideAppModules(runtime) {
                RemoteDirPickerScreen(
                    backend = host.id,
                    mode = RemoteDirPickerMode.DefaultCwd,
                    initialPath = targetPath,
                    onSelected = {},
                    onBack = {},
                )
            }
        }
    }
}
