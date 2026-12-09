package com.dzshzx.zeta.shots

import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubEffortRow
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.DeviceWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.DefaultEffortScreen
import com.dzshzx.zeta.ui.settings.HarnessSettingsScreen
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import com.dzshzx.zeta.ui.settings.SettingsBackupScreen
import com.dzshzx.zeta.ui.settings.SettingsScreen
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject
import org.junit.Test

class SettingsShots : ShotTest() {
    private val models = Fixtures.modelChoices
    private val workstation = Fixtures.workstation

    /** 假的核心答 `claudecfg.models` 用的清单（和 [models] 一样）：主机页打开时会重读清单，不答的话清单变空，模型就只剩完整 ID。 */
    private val modelsReply: JsonObject = buildJsonObject {
        put("source", models.source)
        putJsonArray("models") {
            models.models.forEach { m ->
                addJsonObject {
                    put("value", m.value)
                    put("label", m.label)
                    put("id", m.id)
                    put("idName", m.idName)
                    putJsonArray("effortLevels") { m.effortLevels.orEmpty().forEach { add(it) } }
                }
            }
        }
    }

    /** 手机和一台远程主机，各有各的默认模型和思考强度。 */
    private fun hostsRuntime(transport: InMemoryHubTransport? = null): ZetaRuntime {
        transport?.setSnapshot(
            StateWire(
                seq = 1L,
                devices =
                    listOf(
                        DeviceWire(
                            id = workstation.id,
                            name = workstation.customName.orEmpty(),
                            customName = workstation.customName.orEmpty(),
                            target = workstation.target,
                            home = workstation.home,
                            defaultCwd = workstation.defaultCwd,
                        ),
                    ),
            ),
        )
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.updateRemoteHosts(listOf(workstation))
        runtime.deviceSettings.updateModelChoices(Backends.LOCAL, models)
        runtime.deviceSettings.updateModelChoices(workstation.id, models)
        runtime.deviceSettings.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(
                model = "sonnet",
                permissionMode = "auto",
                efforts = mapOf("claude-sonnet-5-5" to "medium"),
                effort = null,
            ),
        )
        runtime.deviceSettings.updateClaudeDefaults(
            workstation.id,
            ClaudeDefaults(
                model = null,
                permissionMode = "auto",
                efforts = mapOf("claude-opus-5-5" to "xhigh"),
                effort = null,
            ),
        )
        return runtime
    }

    /** 设置首页最上面：各台主机（右边是它的默认模型和思考强度）、添加远程主机，下面是 Claude 一组和手机与工具的开头。 */
    @Test
    fun settingsHome() {
        val runtime = hostsRuntime()
        // 定时任务、通知触发的清单存在进程级的单例里，别的截图测试先跑会留下规则：清空，入口的说明才每次一样
        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
        shoot("settings") {
            ProvideAppModules(runtime) {
                SettingsScreen(onBack = {}, onOpenLinux = {}, onShowChat = {})
            }
        }
    }

    /** 手机上没装 Debian：手机那一行红字「未安装」，经 Debian 连的主机「Debian 未就绪」。 */
    @Test
    fun settingsWithoutDebian() {
        val runtime = Fixtures.bareRuntime(app)
        runtime.deviceSettings.updateRemoteHosts(listOf(workstation))
        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
        shoot("settings-bare") {
            ProvideAppModules(runtime) {
                SettingsScreen(onBack = {}, onOpenLinux = {}, onShowChat = {})
            }
        }
    }

    /** 设置 › 手机 › 自定义设备名：留空就用系统里的设备名。 */
    @Test
    fun deviceName() {
        val runtime = hostsRuntime()
        shoot(
            "settings-device-name",
            prepare = { scrollListTo(Strings.settingsRowsDeviceName()).performClick() },
        ) {
            ProvideAppModules(runtime) {
                HostSettingsScreen(
                    backend = Backends.LOCAL,
                    onBack = {},
                    onOpenLinux = {},
                    onShowChat = {},
                )
            }
        }
    }

    /**
     * 假的核心与中枢：各工具的版本（system.<工具名>，Claude Code、Antigravity 装了，Codex 没装）、闲置超时 30 分钟， 手机上 Claude Code
     * 登录着订阅账号、最要紧的额度窗口用了 12%（中枢的 accounts 应答，别的工具没登录）。
     */
    private fun versionsTransport(): InMemoryHubTransport =
        InMemoryHubTransport()
            .onCore("system.claude") { buildJsonObject { put("version", "2.1.330") } }
            .onCore("system.agy") { buildJsonObject { put("version", "1.5.20") } }
            .onCore("system.codex") { buildJsonObject { put("version", "") } }
            .onCore("system.idle") { buildJsonObject { put("minutes", 30) } }
            .onCall("claudecfg.models") { modelsReply }
            .onCall("accounts") { params ->
                val claude = (params["harness"] as? JsonPrimitive)?.content == Harnesses.CLAUDE
                if (claude) claudeAccountsReply else buildJsonObject { put("loaded", true) }
            }

    private val claudeAccountsReply: JsonObject = buildJsonObject {
        val window = buildJsonObject {
            put("label", "5 小时")
            put("percent", "12%")
            put("used", 0.12)
            put("severity", "normal")
            put("reset", "3 小时 20 分钟后重置")
        }
        val account = buildJsonObject {
            put("name", "claude")
            put("email", "shots@example.invalid")
            put("subscription", "max")
            put("current", true)
        }
        put("loaded", true)
        put("current_account", account)
        putJsonArray("accounts") { add(account) }
        putJsonObject("quota") {
            put("plan", "Max")
            putJsonArray("windows") { add(window) }
            put("headline", window)
        }
    }

    /** 设置 › 手机：新对话默认工具；编程工具（每个工具一行：版本、额度，默认的标「默认」）；这台设备；设备（自定义设备名、Linux 环境）。 */
    @Test
    fun phoneHost() {
        val runtime = hostsRuntime(versionsTransport())
        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
        shoot("settings-host-phone") {
            ProvideAppModules(runtime) {
                HostSettingsScreen(
                    backend = Backends.LOCAL,
                    onBack = {},
                    onOpenLinux = {},
                    onShowChat = {},
                )
            }
        }
    }

    /** 设置 › 手机 › Claude Code：新对话默认、账号与额度和自动压缩这些、Claude Code 自己的配置。 */
    @Test
    fun phoneHarness() {
        val runtime = hostsRuntime(versionsTransport())
        shoot("settings-host-phone-claude") {
            ProvideAppModules(runtime) {
                HarnessSettingsScreen(
                    backend = Backends.LOCAL,
                    harness = Harnesses.CLAUDE,
                    page = null,
                    onOpen = {},
                    onBack = {},
                )
            }
        }
    }

    /** 设置 › 手机 ›「闲置超时」：值从这台主机上的核心读（system.idle），这里是假的核心答 30 分钟。 */
    @Test
    fun idleEnd() {
        val transport =
            InMemoryHubTransport()
                .onCore("system.idle") { buildJsonObject { put("minutes", 30) } }
                .onCall("claudecfg.models") { modelsReply }
        val runtime = hostsRuntime(transport)
        shoot("settings-host-idle", prepare = { scrollListTo(Strings.settingsIdleTimeout()) }) {
            ProvideAppModules(runtime) {
                HostSettingsScreen(
                    backend = Backends.LOCAL,
                    onBack = {},
                    onOpenLinux = {},
                    onShowChat = {},
                )
            }
        }
    }

    /**
     * 设置 › 远程设备 › Claude Code 子页里的「Claude Code」一行：版本从那台主机上的核心读（system.claude），点按在那台上跑 claude
     * update。
     */
    @Test
    fun remoteClaudeCode() {
        val transport =
            InMemoryHubTransport()
                .onCore("system.claude") { buildJsonObject { put("version", "2.1.330") } }
                .onCall("claudecfg.models") { modelsReply }
        val runtime = hostsRuntime(transport)
        shoot("settings-host-remote-claude", prepare = { scrollListTo("Claude Code") }) {
            ProvideAppModules(runtime) {
                HarnessSettingsScreen(
                    backend = workstation.id,
                    harness = Harnesses.CLAUDE,
                    page = null,
                    onOpen = {},
                    onBack = {},
                )
            }
        }
    }

    /** 设置首页最下面：手机与工具、通用、关于。 */
    @Test
    fun settingsBottom() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "settings-bottom",
            prepare = { repeat(6) { onRoot().performTouchInput { swipeUp() } } },
        ) {
            ProvideAppModules(runtime) {
                SettingsScreen(onBack = {}, onOpenLinux = {}, onShowChat = {})
            }
        }
    }

    /** 设置首页「通用」一组最上面的「语言」：简体中文和英文界面各一张（英文时这一行和核心的字换成英文，别的字还没进文字表）。 */
    @Test fun languageChinese() = shootLanguage(UiLanguage.SOURCE)

    @Test fun languageEnglish() = shootLanguage(UiLanguage.ENGLISH)

    private fun shootLanguage(lang: String) {
        val runtime = Fixtures.readyRuntime(app)
        UiLanguage.current = lang
        shoot(
            "settings-language-$lang",
            prepare = { onNodeWithText(Strings.settingsLanguage()).scrollIntoView() },
        ) {
            ProvideAppModules(runtime) {
                SettingsScreen(onBack = {}, onOpenLinux = {}, onShowChat = {})
            }
        }
    }

    /** 设置 › 手机 › 默认思考强度：Claude Code 清单里的模型各一行，Opus 设过、Fable 没设（跟随），还有一个清单里没有的旧模型。 */
    @Test
    fun defaultEffort() {
        val runtime = Fixtures.readyRuntime(app)
        val levels = listOf("low", "medium", "high", "xhigh", "max")
        runtime.deviceSettings.updateModelChoices(Backends.LOCAL, models)
        runtime.deviceSettings.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(
                model = "opus",
                permissionMode = null,
                efforts = mapOf("claude-opus-5-5" to "xhigh", "claude-fable-5-1" to "high"),
                effort = null,
            ),
            effortConfig =
                HubEffortConfig(
                    mode = "fixed",
                    rows =
                        listOf(
                            HubEffortRow("claude-opus-5-5", "Opus 5.5", "xhigh", levels),
                            HubEffortRow("claude-fable-5-2", "Fable 5.2", "", levels),
                            HubEffortRow("claude-sonnet-5-5", "Sonnet 5.5", "", levels),
                            HubEffortRow("claude-haiku-5-5", "Haiku 5.5", "", levels),
                            HubEffortRow("claude-fable-5-1", "Fable 5.1", "high", levels),
                            HubEffortRow("", "", "", levels),
                        ),
                ),
        )
        shoot("settings-default-effort") {
            ProvideAppModules(runtime) {
                DefaultEffortScreen(
                    backend = Backends.LOCAL,
                    harness = Harnesses.CLAUDE,
                    onBack = {},
                )
            }
        }
    }

    /** 设置 › 备份与恢复。 */
    @Test
    fun backup() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("settings-backup") {
            ProvideAppModules(runtime) { SettingsBackupScreen(onBack = {}) }
        }
    }
}
