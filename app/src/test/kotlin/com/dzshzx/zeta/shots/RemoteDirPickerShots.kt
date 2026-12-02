package com.dzshzx.zeta.shots

import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.performTextReplacement
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.RemoteDirPickerMode
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.hub.FakeDeviceBridge
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.RemoteCwdCheck
import com.dzshzx.zeta.core.hub.RemoteDirEntry
import com.dzshzx.zeta.core.hub.RemoteDirListing
import com.dzshzx.zeta.core.hub.RemoteDirShortcut
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import com.dzshzx.zeta.core.hub.RemoteDirShortcuts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.setup.RemoteDirPickerScreen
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
            RemoteDirShortcut(RemoteDirShortcutKind.Default, "/home/ubuntu/workspace"),
            RemoteDirShortcut(RemoteDirShortcutKind.Home, "/home/ubuntu"),
            RemoteDirShortcut(RemoteDirShortcutKind.Root, "/"),
            RemoteDirShortcut(RemoteDirShortcutKind.Recent, "/home/ubuntu/workspace/Zeta", "Zeta"),
            RemoteDirShortcut(
                RemoteDirShortcutKind.Recent,
                "/home/ubuntu/workspace/fleet-state",
                "fleet-state",
            ),
            RemoteDirShortcut(
                RemoteDirShortcutKind.Recent,
                "/home/ubuntu/workspace/toolbox",
                "toolbox",
            ),
        )

    private val workspaceEntries =
        listOf(
            RemoteDirEntry("Zeta"),
            RemoteDirEntry("dingtalk-automation"),
            RemoteDirEntry("dotfiles"),
            RemoteDirEntry("fleet-state"),
            RemoteDirEntry("home-repo"),
            RemoteDirEntry("notes", target = "/mnt/data/notes"),
            RemoteDirEntry("toolbox"),
            RemoteDirEntry("xiaomi-retail"),
        )

    private fun hubWith(bridge: FakeDeviceBridge): ConversationHub {
        val hub = Fixtures.readyHub(app)
        hub.attachDeviceBridge(bridge)
        hub.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(host),
                backendUpdated = true,
                backend = host.id,
            ),
        )
        return hub
    }

    private fun normalBridge() =
        object : FakeDeviceBridge() {
            override fun dirShortcuts(id: String) =
                Result.success(
                    RemoteDirShortcuts(host.defaultCwd, host.home, shortcuts),
                )

            override fun listDirs(id: String, path: String) =
                Result.success(
                    RemoteDirListing(
                        path = path,
                        parent = "/home/ubuntu",
                        entries = workspaceEntries,
                        shortcuts = shortcuts,
                    ),
                )
        }

    /** ① 正常浏览：路径栏、快捷入口、上级目录、文件夹列表（含符号链接副标题）、底部可用蓝色按钮。 */
    @Test
    fun normal() {
        val hub = hubWith(normalBridge())
        shoot("remote-dir-picker-normal") {
            RemoteDirPickerScreen(
                hub = hub,
                backend = host.id,
                mode = RemoteDirPickerMode.NewChat,
                initialPath = "/home/ubuntu/workspace",
                onSelected = {},
                onBack = {},
            )
        }
    }

    /** ② 手动输入路径（未提交）：路径栏高亮边框与「前往」，原列表变淡，底部按钮置灰。 */
    @Test
    fun editing() {
        val hub = hubWith(normalBridge())
        shoot(
            "remote-dir-picker-editing",
            prepare = {
                onNode(hasSetTextAction()).performTextReplacement("/srv/projects/sto")
            },
        ) {
            RemoteDirPickerScreen(
                hub = hub,
                backend = host.id,
                mode = RemoteDirPickerMode.NewChat,
                initialPath = "/home/ubuntu/workspace",
                onSelected = {},
                onBack = {},
            )
        }
    }

    /** ③ 目录进不去：只留「上级目录」卡片与下方红字原因，底部按钮置灰。 */
    @Test
    fun problem() {
        val bridge =
            object : FakeDeviceBridge() {
                override fun dirShortcuts(id: String) =
                    Result.success(RemoteDirShortcuts(host.defaultCwd, host.home, shortcuts))

                override fun listDirs(id: String, path: String) =
                    Result.success(
                        RemoteDirListing(
                            path = path,
                            parent = "/srv/projects",
                            problemKind = "denied",
                            problem = "无权限访问「工作站」上的 /srv/projects/stocktake",
                            shortcuts = shortcuts,
                        ),
                    )
            }
        val hub = hubWith(bridge)
        shoot("remote-dir-picker-problem") {
            RemoteDirPickerScreen(
                hub = hub,
                backend = host.id,
                mode = RemoteDirPickerMode.NewChat,
                initialPath = "/srv/projects/stocktake",
                onSelected = {},
                onBack = {},
            )
        }
    }

    /** ④ 连不上设备：原因、重试、提示文字；默认工作目录点「使用此目录」弹出「无法核对这个目录」确认框。 */
    @Test
    fun unreachable() {
        val reason = "「工作站」无响应（超时）"
        val bridge =
            object : FakeDeviceBridge() {
                override fun dirShortcuts(id: String) =
                    Result.success(RemoteDirShortcuts(host.defaultCwd, host.home, shortcuts))

                override fun listDirs(id: String, path: String) =
                    Result.success(
                        RemoteDirListing(
                            path = path,
                            parent = "/home/ubuntu/workspace",
                            unreachable = reason,
                            shortcuts = shortcuts,
                        ),
                    )

                override fun checkDeviceCwd(id: String, path: String) =
                    Result.success(RemoteCwdCheck(path = path, unchecked = reason))
            }
        val hub = hubWith(bridge)
        shoot(
            "remote-dir-picker-unreachable",
            prepare = { tap(Strings.dirPickerUseThisDir()) },
        ) {
            RemoteDirPickerScreen(
                hub = hub,
                backend = host.id,
                mode = RemoteDirPickerMode.DefaultCwd,
                initialPath = "/home/ubuntu/workspace/Zeta",
                onSelected = {},
                onBack = {},
            )
        }
    }
}
