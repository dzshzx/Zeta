package com.dzshzx.zeta.ui.setup

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AccountStatus
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DiskImageStatus
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.EnvHealth
import com.dzshzx.zeta.core.EnvInstaller
import com.dzshzx.zeta.core.EnvStatus
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.InstallCli
import com.dzshzx.zeta.core.InstallStep
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.LoginState
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.SshStatus
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.optionalName
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.StepRow
import com.dzshzx.zeta.ui.components.miuix.StepState
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

private fun locationName(rootfs: String?): String =
    when (rootfs) {
        null -> Strings.setupLocationNone()
        LinuxEnv.OWN_ROOTFS -> Strings.setupLocationOwn()
        else -> Strings.setupLocationCustom()
    }

private enum class LinuxEdit {
    Rootfs,
    Cwd,
}

/** Linux 环境的管理页：用哪个环境、安装、体检与修复、Claude Code 的版本和账号。 */
@Composable
internal fun LinuxScreen(
    onBack: () -> Unit,
    onOpenInstall: () -> Unit,
    onOpenLogin: (String) -> Unit,
    onOpenSsh: () -> Unit,
    onOpenImage: () -> Unit,
) {
    val settings = LocalSettings.current
    val environment = LocalPlatform.current.environment
    val env = settings.env
    val ready = environment.setup == SetupState.Ready && env != null
    var editing by remember { mutableStateOf<LinuxEdit?>(null) }
    var lastEditing by remember { mutableStateOf(LinuxEdit.Rootfs) }
    var draft by remember { mutableStateOf("") }
    var confirmLogout by remember { mutableStateOf<String?>(null) }
    var lastLogout by remember { mutableStateOf(Harnesses.DEFAULT) }
    confirmLogout?.let { lastLogout = it }
    var removing by remember { mutableStateOf<String?>(null) }
    var lastRemoving by remember { mutableStateOf("go") }
    removing?.let { lastRemoving = it }
    var filesPage by rememberSaveable { mutableStateOf<LinuxFilesPage?>(null) }
    val own = environment.ownStatus
    val maintenance = environment.maintenance
    val current = env?.rootfs ?: environment.rootfsHint
    LaunchedEffect(ready, env?.rootfs) { if (ready) loadMissingStatus(environment) }
    val edit: (LinuxEdit, String) -> Unit = { kind, value ->
        draft = value
        lastEditing = kind
        editing = kind
    }

    MiuixPage(
        title = Strings.setupLinuxTitle(),
        onBack = onBack,
        dialogs = {
            LinuxEditDialog(
                show = editing != null,
                kind = lastEditing,
                draft = draft,
                onDraftChange = { draft = it },
                home = env?.home,
                onConfirm = {
                    val value = draft.trim()
                    when (editing) {
                        LinuxEdit.Rootfs -> environment.redetect(value)
                        LinuxEdit.Cwd -> environment.setDefaultCwd(value)
                        null -> Unit
                    }
                    editing = null
                },
                onDismiss = { editing = null },
            )
            ConfirmDialog(
                show = removing != null,
                title = Strings.setupRemoveOptionalTitle(optionalName(lastRemoving)),
                summary = Strings.setupRemoveOptionalSummary(removeOptionalSummary(lastRemoving)),
                confirmText = Strings.setupUninstall(),
                destructive = true,
                onConfirm = {
                    removing?.let(environment::removeOptional)
                    removing = null
                },
                onDismissRequest = { removing = null },
            )
            ConfirmDialog(
                show = confirmLogout != null,
                title = Strings.setupLogout(),
                summary = Strings.setupLogoutSummary(Harnesses.cliName(lastLogout)),
                confirmText = Strings.setupLogoutConfirm(),
                destructive = true,
                onConfirm = {
                    confirmLogout?.let(environment::logout)
                    confirmLogout = null
                },
                onDismissRequest = { confirmLogout = null },
            )
        },
    ) {
        // Zeta 经 root 进入这个 Debian 环境，以其中的普通用户（运行用户）身份运行 Claude Code
        item(key = "env") { EnvGroup(env, current, onEdit = edit) }

        if (own?.complete != true) {
            // 装在 LinuxEnv.OWN_BASE，不在任何应用的数据目录里，卸载 Zeta 或别的应用都不会把它删掉
            item(key = "install") {
                InstallGroup(environment.installer.running, own, onOpenInstall)
            }
        }

        if (ready) {
            readyItems(
                environment = environment,
                ownRootfs = env.rootfs == LinuxEnv.OWN_ROOTFS,
                maintenanceRunning = maintenance?.running == true,
                onRemove = { removing = it },
                onOpenFiles = { filesPage = it },
                onOpenSsh = onOpenSsh,
                onOpenImage = onOpenImage,
                onOpenLogin = onOpenLogin,
                onLogout = { confirmLogout = it },
            )
        }

        if (maintenance != null) {
            item(key = "maintenance") {
                MaintenanceGroup(maintenance, onDismiss = environment::dismissMaintenance)
            }
        }
    }
    LinuxFilesPages(page = filesPage.takeIf { ready }, onClose = { filesPage = null })
}

/** 环境可用后，体检结果和 SSH 状态还没有的先查一次。 */
private fun loadMissingStatus(environment: EnvController) {
    if (environment.health == null) environment.checkHealth()
    if (environment.ssh == null) environment.refreshSsh()
}

/** 改 Debian 根目录或默认工作目录的输入框；[kind] 是最近一次打开的那种，关闭动画期间文案不变。 */
@Composable
private fun LinuxEditDialog(
    show: Boolean,
    kind: LinuxEdit,
    draft: String,
    onDraftChange: (String) -> Unit,
    home: String?,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val rootfs = kind == LinuxEdit.Rootfs
    TextInputDialog(
        show = show,
        title = if (rootfs) Strings.setupCustomPath() else Strings.setupDefaultCwd(),
        summary = if (rootfs) Strings.setupRootfsHint() else Strings.setupCwdHint(),
        value = draft,
        onValueChange = onDraftChange,
        label = if (rootfs) LinuxEnv.OWN_ROOTFS else home ?: "/workspace",
        confirmText = Strings.setupOk(),
        confirmEnabled = draft.trim().startsWith("/"),
        onConfirm = onConfirm,
        onDismissRequest = onDismiss,
    )
}

/** 卸载一样可选工具前说明会删掉什么、留下什么。 */
private fun removeOptionalSummary(name: String): String =
    when (name) {
        "go" -> Strings.setupRemoveGo()
        "node" -> Strings.setupRemoveNode()
        "apk" -> Strings.setupRemoveApk()
        else -> Strings.setupRemovePython()
    }

private fun setupStateText(state: SetupState): String =
    when (state) {
        SetupState.Checking -> Strings.setupStateChecking()
        SetupState.NoRoot -> Strings.setupStateNoRoot()
        SetupState.NoEnvironment -> Strings.setupStateNoEnv()
        SetupState.Ready -> Strings.setupStateReady()
    }

/** 自带环境还没装完时的入口。 */
@Composable
private fun InstallGroup(running: Boolean, own: EnvStatus?, onOpenInstall: () -> Unit) {
    PreferenceGroup(footer = Strings.setupInstallFooter()) {
        item {
            ArrowPreference(
                title =
                    when {
                        running -> Strings.setupInstallRunning()
                        own?.base == true -> Strings.setupInstallContinueDebian()
                        else -> Strings.setupInstallDebian()
                    },
                summary = Strings.setupInstallPitch(),
                onClick = onOpenInstall,
            )
        }
    }
}

/** 「环境」一组：状态、位置、路径、运行用户、默认工作目录、重新检测。 */
@Composable
private fun EnvGroup(
    env: LinuxEnvConfig?,
    current: String,
    onEdit: (LinuxEdit, String) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val environment = LocalPlatform.current.environment
    PreferenceGroup(title = Strings.setupEnvGroup(), footer = Strings.setupEnvFooter()) {
        item {
            ValueRow(Strings.setupStatus(), setupStateText(environment.setup))
        }
        item {
            val choose: (String) -> Unit = { target ->
                if (target != env?.rootfs) environment.redetect(target)
            }
            DropdownPreference(
                title = Strings.setupLocation(),
                value = locationName(current),
                // 有对话正在进行时不能切换
                enabled = environment.canSwitchEnvironment,
                entries =
                    listOf(
                        MenuEntry(
                            items =
                                listOf(
                                    MenuItem(
                                        text = Strings.setupLocationOwn(),
                                        selected = current == LinuxEnv.OWN_ROOTFS,
                                        onClick = { choose(LinuxEnv.OWN_ROOTFS) },
                                    ),
                                    MenuItem(
                                        text = Strings.setupCustomPathMenu(),
                                        selected = current != LinuxEnv.OWN_ROOTFS,
                                        onClick = { onEdit(LinuxEdit.Rootfs, current) },
                                    ),
                                ),
                        ),
                    ),
            )
        }
        item { BasicComponent(title = Strings.setupPath(), summary = current) }
        if (env != null) {
            item {
                ValueRow(Strings.setupRunUser(), "${env.user} (${env.uid})")
            }
            item {
                val localCwd = deviceSettings.defaultCwd(Backends.LOCAL)
                BasicComponent(
                    title = Strings.setupDefaultCwd(),
                    summary = localCwd,
                    onClick = { onEdit(LinuxEdit.Cwd, localCwd) },
                )
            }
        }
        item {
            BasicComponent(
                title = Strings.setupRedetect(),
                summary = Strings.setupRedetectSummary(),
                onClick = { environment.redetect(current) },
            )
        }
    }
}

/** 环境可用时才有的几组：体检、可选工具、文件与远程访问、Claude Code。 */
private fun LazyListScope.readyItems(
    environment: EnvController,
    ownRootfs: Boolean,
    maintenanceRunning: Boolean,
    onRemove: (String) -> Unit,
    onOpenFiles: (LinuxFilesPage) -> Unit,
    onOpenSsh: () -> Unit,
    onOpenImage: () -> Unit,
    onOpenLogin: (String) -> Unit,
    onLogout: (String) -> Unit,
) {
    val health = environment.health
    item(key = "health") { HealthGroup(health, maintenanceRunning) }
    // 基础环境里已经有 git、ripgrep 这些常用工具，这里是按需再装的。环境里原来就有的（不是 Zeta 装的）只显示版本。
    // Go 顺带配好 ~/go/bin；Python 是 uv 管理的最新版，带 pip；Node.js 的全局包装在 ~/.npm-global；
    // APK 分析包括 jadx、apktool、smali/baksmali，环境里没有 Java 时一并装上 OpenJDK。
    item(key = "optional") {
        PreferenceGroup(
            title = Strings.setupOptionalTools(),
            footer = Strings.setupOptionalFooter(),
        ) {
            listOf(
                    "go" to Strings.setupPitchGo(),
                    "python" to Strings.setupPitchPython(),
                    "node" to Strings.setupPitchNode(),
                    "apk" to Strings.setupPitchApk(),
                )
                .forEach { (name, pitch) ->
                    item(key = name) {
                        OptionalToolRow(
                            name = name,
                            pitch = pitch,
                            health = health,
                            enabled = !maintenanceRunning && health != null,
                            onInstall = { environment.installOptional(name) },
                            onRemove = { onRemove(name) },
                        )
                    }
                }
        }
    }
    item(key = "files") {
        FilesGroup(
            ssh = environment.ssh,
            // 磁盘镜像只管 Zeta 自带的环境
            image = environment.image.status.takeIf { ownRootfs },
            onOpenFiles = onOpenFiles,
            onOpenSsh = onOpenSsh,
            onOpenImage = onOpenImage,
        )
    }
    item(key = "claude") {
        ClaudeGroup(health, maintenanceRunning, onOpenLogin = onOpenLogin, onLogout = onLogout)
    }
    item(key = "agy") {
        AgyGroup(health, maintenanceRunning, onOpenLogin = onOpenLogin, onLogout = onLogout)
    }
    item(key = "codex") {
        CodexGroup(health, maintenanceRunning, onOpenLogin = onOpenLogin, onLogout = onLogout)
    }
}

/** 「体检」一组：检查环境的结果和修复。 */
@Composable
private fun HealthGroup(health: EnvHealth?, maintenanceRunning: Boolean) {
    val environment = LocalPlatform.current.environment
    PreferenceGroup(title = Strings.setupHealth()) {
        item {
            BasicComponent(
                title = Strings.setupCheckEnv(),
                summary = healthSummary(environment.healthChecking, health),
                onClick = environment::checkHealth,
            )
        }
        item {
            BasicComponent(
                title = Strings.setupRepair(),
                summary = Strings.setupRepairSummary(),
                enabled = !maintenanceRunning,
                onClick = environment::repairEnvironment,
            )
        }
    }
}

private fun healthSummary(checking: Boolean, health: EnvHealth?): String =
    when {
        checking -> Strings.setupCheckingEllipsis()
        health == null -> Strings.setupHealthIdle()
        else -> healthFindings(health).joinToString(" · ")
    }

/** 体检结果的各条：先列问题（没有就是环境正常），再是 Debian 版本和剩余空间。 */
private fun healthFindings(health: EnvHealth): List<String> = buildList {
    if (health.missing.isNotEmpty())
        add(Strings.setupHealthMissing(health.missing.joinToString(Strings.setupListSeparator())))
    if (!health.workspaceWritable) add(Strings.setupHealthCwdNotWritable())
    if (!health.network) add(Strings.setupHealthNoNetwork())
    if (isEmpty()) add(Strings.setupHealthOk())
    if (health.debian.isNotBlank()) add("Debian ${health.debian}")
    add(Strings.setupHealthFree(formatBytes(health.freeBytes)))
}

/** 「文件与远程访问」一组：文件浏览、共享文件夹、SSH 服务。 */
@Composable
private fun FilesGroup(
    ssh: SshStatus?,
    image: DiskImageStatus?,
    onOpenFiles: (LinuxFilesPage) -> Unit,
    onOpenSsh: () -> Unit,
    onOpenImage: () -> Unit,
) {
    PreferenceGroup(title = Strings.setupFilesGroup()) {
        item {
            ArrowPreference(
                title = Strings.setupFileBrowser(),
                summary = Strings.setupFileBrowserSummary(),
                onClick = { onOpenFiles(LinuxFilesPage.Browser) },
            )
        }
        item {
            ArrowPreference(
                title = Strings.setupSharedFolders(),
                summary = Strings.setupSharedFoldersSummary(),
                onClick = { onOpenFiles(LinuxFilesPage.Shared) },
            )
        }
        item {
            ArrowPreference(
                title = Strings.setupSshTitle(),
                summary = sshSummary(ssh),
                onClick = onOpenSsh,
            )
        }
        if (image != null) {
            item {
                ArrowPreference(
                    title = Strings.setupImageTitle(),
                    summary = diskImageSummary(image),
                    onClick = onOpenImage,
                )
            }
        }
    }
}

private fun sshSummary(ssh: SshStatus?): String =
    when {
        ssh == null -> Strings.setupSshSummaryIdle()
        !ssh.installed -> Strings.setupNotInstalled()
        ssh.running ->
            Strings.setupSshRunningAt(ssh.listen.ifBlank { Strings.setupSshPort(ssh.port) })
        else -> Strings.setupSshNotRunning()
    }

/** 「Claude Code」一组：版本、更新、账号、退出登录（[onOpenLogin]、[onLogout] 带上工具名）。 */
@Composable
private fun ClaudeGroup(
    health: EnvHealth?,
    maintenanceRunning: Boolean,
    onOpenLogin: (String) -> Unit,
    onLogout: (String) -> Unit,
) {
    val environment = LocalPlatform.current.environment
    val harness = Harnesses.CLAUDE
    CliEnvGroup(
        title = Harnesses.cliName(harness),
        version = health?.claude,
        missing = health != null && health.claude.isBlank(),
        account = environment.account(harness),
        maintenanceRunning = maintenanceRunning,
        updateEnabled = !maintenanceRunning,
        onInstall = environment::installClaude,
        onUpdate = { environment.updateCli(harness, Strings.coreMaintainUpdateClaude()) },
        onOpenLogin = { onOpenLogin(harness) },
        onLogout = { onLogout(harness) },
    )
}

/** 正在做或刚做完的维护（修复、更新、装卸可选工具、SSH 的操作）：做完了点一下收起。 */
@Composable
internal fun MaintenanceGroup(maintenance: EnvController.Maintenance, onDismiss: () -> Unit) {
    PreferenceGroup(title = maintenance.title) {
        item {
            BasicComponent(
                title =
                    when {
                        maintenance.running -> Strings.setupMaintenanceRunning()
                        maintenance.ok -> Strings.setupMaintenanceDone()
                        else -> Strings.setupMaintenanceFailed()
                    },
                summary = maintenance.detail.ifBlank { null },
                onClick = if (maintenance.running) null else onDismiss,
            )
        }
    }
}

/** 安装向导：列出每一步的状态，失败了可以原地重试（接着没做完的那一步）。 */
@Composable
internal fun EnvInstallScreen(
    onBack: () -> Unit,
    onOpenLogin: (String) -> Unit,
) {
    val settings = LocalSettings.current
    val environment = LocalPlatform.current.environment
    val installer = environment.installer
    val own = environment.ownStatus
    var userName by rememberSaveable { mutableStateOf("zeta") }
    var cli by rememberSaveable { mutableStateOf(InstallCli.Claude) }
    var editingName by remember { mutableStateOf(false) }
    var nameDraft by remember { mutableStateOf("") }
    val existingUser = own?.user
    val nameValid = Regex("[a-z_][a-z0-9_-]{0,30}").matches(userName)
    val complete = installer.finished || own?.complete == true

    MiuixPage(
        title = Strings.setupInstallDebian(),
        onBack = onBack,
        dialogs = {
            TextInputDialog(
                show = editingName,
                title = Strings.setupUserName(),
                summary = Strings.setupUserNameHint(),
                value = nameDraft,
                onValueChange = { nameDraft = it },
                label = "zeta",
                confirmText = Strings.setupOk(),
                confirmEnabled = Regex("[a-z_][a-z0-9_-]{0,30}").matches(nameDraft.trim()),
                onConfirm = {
                    userName = nameDraft.trim()
                    editingName = false
                },
                onDismissRequest = { editingName = false },
            )
        },
    ) {
        item(key = "prepare") {
            InstallPrepareGroup(
                shownUser = existingUser ?: userName,
                installing = installer.running,
                installed = complete,
                canEditUser = existingUser == null && !installer.running && !complete,
                cli = cli,
                onEditUser = {
                    nameDraft = userName
                    editingName = true
                },
                onSelectCli = { cli = it },
            )
        }
        item(key = "steps") {
            PreferenceGroup(title = Strings.setupInstallSteps()) {
                for (step in cli.steps()) {
                    item(key = step) { InstallStepRow(step, installer, complete) }
                }
            }
        }
        installer.error?.let { message ->
            item(key = "error") { ListNotice(message, StatusTone.Error) }
        }
        if (
            complete &&
                !installer.running &&
                settings.env?.rootfs == LinuxEnv.OWN_ROOTFS &&
                cli == InstallCli.Both
        ) {
            item(key = "both-login") { InstallBothLoginGroup(onOpenLogin = onOpenLogin) }
        }
        item(key = "actions") {
            InstallActions(
                cli = cli,
                complete = complete,
                startEnabled = nameValid || existingUser != null,
                onStart = { installer.start(existingUser ?: userName, cli) },
                onOpenLogin = onOpenLogin,
                onBack = onBack,
            )
        }
    }
}

@Composable
private fun InstallPrepareGroup(
    shownUser: String,
    installing: Boolean,
    installed: Boolean,
    canEditUser: Boolean,
    cli: InstallCli,
    onEditUser: () -> Unit,
    onSelectCli: (InstallCli) -> Unit,
) {
    PreferenceGroup(
        title = Strings.setupInstallPrepare(),
        // 装在 LinuxEnv.OWN_BASE
        footer = Strings.setupInstallPrepareFooter(),
    ) {
        item {
            ValueRow(
                Strings.setupUserName(),
                shownUser,
                summary = Strings.setupUserNameSummary(),
                // 已有用户、正在装或装完时只读
                onClick = if (canEditUser) onEditUser else null,
            )
        }
        item {
            InstallCliRow(
                cli = cli,
                installing = installing,
                installed = installed,
                onSelect = onSelectCli,
            )
        }
    }
}

/** 安装的一步：完成、进度（正在做的那步）、失败或空着。 */
@Composable
private fun InstallStepRow(step: InstallStep, installer: EnvInstaller, complete: Boolean) {
    val current = installer.running && installer.step == step
    // 建磁盘镜像这一步做得久：写清在做哪一小步、用了多久
    val imageOp = installer.imageOp?.takeIf { current && step == InstallStep.Image }
    val now = if (imageOp != null) nowSeconds() else 0L
    StepRow(
        title = step.title,
        state =
            when {
                step in installer.done || complete -> StepState.Done
                current -> StepState.Running
                installer.error != null && installer.step == step -> StepState.Failed
                else -> StepState.Pending
            },
        summary =
            when {
                imageOp != null -> installImageText(imageOp, now)
                current -> installer.detail.ifBlank { null }
                else -> null
            },
        fraction = installer.progress,
    )
}

/** 安装完成后还需登录的命令行工具（按安装选项顺序）；全部已登录时返回空。 */
internal fun pendingLoginHarnesses(
    cli: InstallCli,
    signedIn: (String) -> Boolean,
): List<String> = cli.harnesses().filterNot(signedIn)

/** 装完后底部「登录」按钮登录哪个工具：只装一种时是还没登录的那个；两种都装时上方的账号分组已逐个列出登录入口，底部不放（返回 null）。 */
internal fun bottomLoginHarness(cli: InstallCli, signedIn: (String) -> Boolean): String? =
    if (cli == InstallCli.Both) null else pendingLoginHarnesses(cli, signedIn).firstOrNull()

/** 同时安装两种工具完成后，在底部按钮上方列出两者的账号状态与快捷登录入口。 */
@Composable
private fun InstallBothLoginGroup(onOpenLogin: (String) -> Unit) {
    val environment = LocalPlatform.current.environment
    PreferenceGroup(title = Strings.setupAccount()) {
        for (harness in InstallCli.Both.harnesses()) {
            item(key = harness) {
                ArrowPreference(
                    title = Strings.chatSignIn(Harnesses.shortTitle(harness)),
                    summary = cliAccountSummary(environment.account(harness)),
                    onClick = { onOpenLogin(harness) },
                )
            }
        }
    }
}

/** 安装页底部的按钮：安装中是取消；装完是切换环境或登录（只装一种时），再加完成；其余是开始或继续安装。 */
@Composable
private fun InstallActions(
    cli: InstallCli,
    complete: Boolean,
    startEnabled: Boolean,
    onStart: () -> Unit,
    onOpenLogin: (String) -> Unit,
    onBack: () -> Unit,
) {
    val settings = LocalSettings.current
    val environment = LocalPlatform.current.environment
    val installer = environment.installer
    val nextHarness = bottomLoginHarness(cli) { environment.account(it)?.loggedIn == true }
    val modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp)
    when {
        installer.running ->
            ButtonBar(
                ButtonBarAction(Strings.setupCancel(), onClick = installer::cancel),
                modifier = modifier,
            )
        complete -> {
            val next =
                when {
                    settings.env?.rootfs != LinuxEnv.OWN_ROOTFS ->
                        ButtonBarAction(
                            Strings.setupSwitchToEnv(),
                            enabled = environment.canSwitchEnvironment,
                            role = ButtonRole.Primary,
                        ) {
                            environment.redetect(LinuxEnv.OWN_ROOTFS)
                        }
                    nextHarness != null ->
                        ButtonBarAction(
                            Strings.chatSignIn(Harnesses.shortTitle(nextHarness)),
                            role = ButtonRole.Primary,
                        ) {
                            onOpenLogin(nextHarness)
                        }
                    else -> null
                }
            ButtonBar(
                ButtonBarAction(
                    Strings.setupFinish(),
                    role = if (next == null) ButtonRole.Primary else ButtonRole.Normal,
                    onClick = onBack,
                ),
                next,
                modifier = modifier,
            )
        }
        else ->
            ButtonBar(
                ButtonBarAction(
                    if (installer.error != null || environment.ownStatus?.base == true)
                        Strings.setupContinueInstall()
                    else Strings.setupStartInstall(),
                    enabled = startEnabled,
                    role = ButtonRole.Primary,
                    onClick = onStart,
                ),
                modifier = modifier,
            )
    }
}

/** 主机 [backend] 上登录账号：打开授权页，把页面给的授权码或回调网址贴回来。登录命令由那台的核心跑（[com.dzshzx.zeta.core.LoginFlow]）。 */
@Composable
internal fun LoginScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val context = LocalContext.current
    val deviceSettings = LocalDeviceSettings.current
    val accounts = LocalAccounts.current
    val desc = Harnesses.desc(harness)
    val flow = accounts.accounts(backend, harness).login
    val state = flow.state
    val account = loginAccount(backend, harness)
    var code by remember { mutableStateOf("") }
    val leave = {
        flow.cancel()
        onBack()
    }
    // 远程设备的名字放在「当前状态」上：标题再加设备名就放不下了
    val statusTitle =
        if (backend == Backends.LOCAL) Strings.setupLoginStatus()
        else Strings.setupLoginStatusOn(deviceSettings.backendName(backend))
    MiuixPage(
        title = Strings.chatSignIn(desc.short),
        onBack = leave,
    ) {
        item(key = "status") { LoginStatusGroup(account, statusTitle) }
        when (state) {
            LoginState.Idle,
            is LoginState.Failed -> {
                if (state is LoginState.Failed)
                    item(key = "failed") {
                        ListNotice(state.message, StatusTone.Error)
                    }
                item(key = "start") {
                    ListButtonBar(
                        ButtonBarAction(
                            if (account?.loggedIn == true) Strings.setupLoginAnother()
                            else Strings.setupLoginStart(),
                            role = ButtonRole.Primary,
                        ) {
                            code = ""
                            flow.start()
                        },
                    )
                }
            }
            LoginState.Starting ->
                item(key = "starting") { FooterHint(Strings.setupLoginPreparing()) }
            is LoginState.WaitingCode,
            LoginState.Verifying ->
                loginCodeItems(
                    state = state,
                    code = code,
                    takesUrl = desc.loginTakesUrl,
                    provider = desc.provider,
                    onCodeChange = {
                        code = it
                        flow.clearNotice()
                    },
                    onOpen = { openLoginPage(context, it) },
                    onCopy = { copyText(context, "login", it) },
                    onSubmit = { flow.submit(code) },
                )
            LoginState.Done -> {
                item(key = "done") { FooterHint(Strings.setupLoginSuccess()) }
                item(key = "finish") {
                    ListButtonBar(
                        ButtonBarAction(
                            Strings.setupFinish(),
                            role = ButtonRole.Primary,
                            onClick = leave,
                        ),
                    )
                }
            }
        }
    }
}

/** 登录页顶部「当前状态」读的账号：手机本机的先用环境检查时查到的，查不到的和远程主机的看那台的账号清单（没读过就读一次）。 */
@Composable
private fun loginAccount(
    backend: String,
    harness: String,
): AccountStatus? {
    val accounts = LocalAccounts.current
    if (backend == Backends.LOCAL) {
        LocalPlatform.current.environment.account(harness)?.let {
            return it
        }
    }
    val service = accounts.accounts(backend, harness)
    LaunchedEffect(backend, harness) { if (service.state == null) service.refresh() }
    return service.state?.let { listed ->
        listed.relay?.let { AccountStatus.relay(it.name, it.baseUrl) }
            ?: AccountStatus(
                loggedIn = listed.loggedIn,
                email = listed.current?.email?.ifBlank { null },
                plan = listed.current?.plan?.ifBlank { null },
            )
    }
}

/** 「当前状态」一组：是否已登录，登录了就带上邮箱和套餐；在用中转时写中转名和地址。 */
@Composable
private fun LoginStatusGroup(account: AccountStatus?, title: String) {
    PreferenceGroup(title = title) {
        item {
            BasicComponent(
                title =
                    when {
                        account == null -> Strings.commonReading()
                        account.relay != null -> Strings.settingsAccountsRelayEntry(account.relay)
                        account.loggedIn -> Strings.setupLoggedIn()
                        else -> Strings.setupNotLoggedIn()
                    },
                summary =
                    account
                        ?.takeIf { it.loggedIn }
                        ?.let {
                            listOfNotNull(it.email, it.plan, it.relayUrl)
                                .joinToString(" · ")
                                .ifBlank {
                                    null
                                }
                        },
            )
        }
    }
}

/**
 * 等授权码和验证中的两步：打开或复制登录页，贴回授权码（[takesUrl] 时也可以是跳转后的网址）后完成登录。用哪家的账号登录照工具描述的 [provider] 说，没有时说「要添加的账号」。
 */
private fun LazyListScope.loginCodeItems(
    state: LoginState,
    code: String,
    takesUrl: Boolean,
    provider: String,
    onCodeChange: (String) -> Unit,
    onOpen: (String) -> Unit,
    onCopy: (String) -> Unit,
    onSubmit: () -> Unit,
) {
    val url = (state as? LoginState.WaitingCode)?.url
    item(key = "step1") {
        PreferenceGroup(
            title = Strings.setupLoginStep1(),
            footer =
                Strings.setupLoginStep1Footer(
                    provider.ifEmpty { null }?.let(Strings::setupLoginAccountOf)
                        ?: Strings.setupLoginAccountToAdd(),
                    if (takesUrl) "url" else "code",
                ),
        ) {
            item {
                ArrowPreference(
                    title = Strings.setupLoginOpenPage(),
                    enabled = url != null,
                    onClick = { url?.let(onOpen) },
                )
            }
            item {
                BasicComponent(
                    title = Strings.setupLoginCopyLink(),
                    summary = Strings.setupLoginCopyLinkSummary(),
                    enabled = url != null,
                    onClick = { url?.let(onCopy) },
                )
            }
        }
    }
    item(key = "step2") {
        FieldGroup(title = Strings.setupLoginStep2()) {
            TextField(
                value = code,
                onValueChange = onCodeChange,
                label =
                    if (takesUrl) Strings.setupLoginCodeOrUrlHint()
                    else Strings.setupLoginCodeHint(),
                enabled = state is LoginState.WaitingCode,
                showClearButton = true,
                singleLine = true,
            )
        }
    }
    (state as? LoginState.WaitingCode)?.notice?.let {
        item(key = "notice") { ListNotice(it, StatusTone.Error) }
    }
    item(key = "submit") {
        ListButtonBar(
            ButtonBarAction(
                // 忙时字隐去、只念给读屏
                if (state is LoginState.Verifying) Strings.setupLoginVerifying()
                else Strings.setupLoginFinish(),
                enabled = code.isNotBlank(),
                role = ButtonRole.Primary,
                busy = state is LoginState.Verifying,
                onClick = onSubmit,
            ),
        )
    }
}

private fun openLoginPage(context: Context, url: String) {
    runCatching {
        context.startActivity(
            Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
}

/** 登录列表里的一行按钮，左右和列表的组对齐。 */
@Composable
private fun ListButtonBar(action: ButtonBarAction) {
    ButtonBar(action, modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp))
}

/** 一样可选工具的一行。没装：点一下安装。Zeta 装的：弹出菜单，可以更新或卸载。 别处装的（环境里原来就有，或者手动装的）：只显示版本，不提供任何操作。 */
@Composable
private fun OptionalToolRow(
    name: String,
    pitch: String,
    health: EnvHealth?,
    enabled: Boolean,
    onInstall: () -> Unit,
    onRemove: () -> Unit,
) {
    val title = optionalName(name)
    val version = health?.version(name).orEmpty()
    val label =
        when (name) {
            "python" -> "uv $version"
            "apk" -> version
            else -> "$title $version"
        }
    when {
        health == null -> ValueRow(title, Strings.commonReading(), summary = pitch)
        version.isBlank() ->
            ValueRow(
                title,
                Strings.setupOptionalInstall(),
                summary = pitch,
                enabled = enabled,
                onClick = onInstall,
            )
        name in health.zetaOwned ->
            DropdownPreference(
                title = title,
                summary = Strings.setupOptionalZetaOwned(label),
                value = Strings.setupOptionalManage(),
                enabled = enabled,
                entries =
                    listOf(
                        MenuEntry(
                            items =
                                listOf(
                                    MenuItem(
                                        text = Strings.setupUpdateLatest(),
                                        onClick = onInstall,
                                    ),
                                    MenuItem(
                                        text = Strings.setupUninstall(),
                                        onClick = onRemove,
                                        alert = true,
                                    ),
                                ),
                        ),
                    ),
            )
        else ->
            ValueRow(
                title,
                Strings.setupInstalled(),
                summary = Strings.setupOptionalPreinstalled(label),
            )
    }
}
