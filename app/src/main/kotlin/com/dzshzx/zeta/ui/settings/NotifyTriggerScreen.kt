package com.dzshzx.zeta.ui.settings

import android.app.Application
import android.content.Context
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.notify.NotifyRecords
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.notify.PostedNotification
import com.dzshzx.zeta.core.notify.RuleDraft
import com.dzshzx.zeta.core.notify.TimeWindow
import com.dzshzx.zeta.core.notify.ZetaNotificationListener
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduleRunner
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.InstalledApps
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.CardListSegment
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.SwitchWithDividerPreference
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.textBlock
import java.text.Collator
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.InputField
import top.yukonga.miuix.kmp.basic.SearchBar
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 列表页的说明。没写进去的：跑完的通知是规则名加回答的开头，点它打开那次的对话； 冷却、每天上限、不触发的通知在编辑页“防止失控”下面；上一次还没跑完时跳过这一次（编辑页的“跳过了 N
 * 次”会列出来）。
 */
/** 编辑页「发送给 Claude 的内容预览」里分隔符带的标记：平时每打开一次随机取一个；截图测试换成固定的。 */
internal var rulePreviewNonce: () -> String = NotifyRules::nonce

/**
 * 指令下面的说明。占位符填进去的内容会标成「通知内容（外部数据）」并用分隔符包住，提醒 Claude 只把它当数据
 * （[NotifyRules.render]，分隔符里的随机串每次运行都不一样，通知里的文字仿造不出来）。
 */
private fun promptFooter() = Strings.notifyPromptFooter("{title}", "{text}", "{app}")

/** 权限健康页上的“通知使用权”：有开着的规则时缺了算问题，没有规则时只是提示。 */
internal fun notificationListenerItem(
    snapshot: PermissionSnapshot?,
    root: Boolean?,
): PermissionItem {
    val id = PermissionId.NotificationListener
    val title = Strings.notifyListenerTitle()
    return when {
        snapshot == null ->
            PermissionItem(
                id,
                title,
                null,
                Strings.commonChecking(),
                PermissionStatus.Checking,
                false,
            )
        snapshot.notificationListener ->
            PermissionItem(
                id,
                title,
                Strings.notifyListenerReady(),
                Strings.commonAllowed(),
                PermissionStatus.Ready,
                false,
            )
        NotifyRuleStore.observed.any { it.enabled } ->
            PermissionItem(
                id,
                title,
                Strings.notifyListenerNeeded(),
                Strings.commonNotAllowed(),
                PermissionStatus.Missing,
                root == true,
            )
        else ->
            PermissionItem(
                id,
                title,
                Strings.notifyListenerIdle(),
                Strings.commonNotAllowed(),
                PermissionStatus.Idle,
                false,
            )
    }
}

/** 设备页上的入口：主机 [backend] 上的规则几条开着。 */
@Composable
internal fun NotifyTriggerEntry(backend: String, onOpen: () -> Unit) {
    val context = LocalContext.current
    LaunchedEffect(Unit) { withContext(Dispatchers.IO) { NotifyRuleStore.load(context) } }
    val rules = NotifyRuleStore.observed.filter { it.backend == backend }
    val enabled = rules.count { it.enabled }
    ArrowPreference(
        title = Strings.settingsTitleNotifyTriggers(),
        startAction = { SettingsIcon(ZetaIcons.Bell) },
        endActions = {
            if (rules.isNotEmpty())
                PreferenceValue(
                    if (enabled == 0) Strings.settingsScheduleAllOff()
                    else Strings.notifyOnCount(enabled),
                )
        },
        onClick = onOpen,
    )
}

/** 正在编辑哪条规则；[id] 为 null 是新建，[openId] 每次打开递增。 */
private data class RuleTarget(val openId: Int, val id: String?)

private val RuleTargetSaver =
    listSaver<RuleTarget?, Any?>(
        save = { if (it == null) emptyList() else listOf(it.openId, it.id) },
        restore = { if (it.isEmpty()) null else RuleTarget(it[0] as Int, it[1] as String?) },
    )

private val TimeWindowSaver =
    listSaver<TimeWindow, Int>(
        save = { listOf(it.start.toSecondOfDay(), it.end.toSecondOfDay()) },
        restore = {
            TimeWindow(
                LocalTime.ofSecondOfDay(it[0].toLong()),
                LocalTime.ofSecondOfDay(it[1].toLong()),
            )
        },
    )

private val RuleDraftSaver =
    listSaver<RuleDraft, Any?>(
        save = { d ->
            listOf(
                d.name,
                d.packageName,
                d.appLabel,
                d.keywords,
                d.window?.start?.toSecondOfDay(),
                d.window?.end?.toSecondOfDay(),
                d.prompt,
                d.cwd,
                d.model,
                d.permissionMode,
                d.cooldownMinutes,
                d.dailyLimit,
                d.enabled,
                d.onlyOnChange,
                d.harness,
                d.allowAll,
            )
        },
        restore = { s ->
            val startSec = s[4] as Int?
            val endSec = s[5] as Int?
            val window =
                if (startSec != null && endSec != null) {
                    TimeWindow(
                        LocalTime.ofSecondOfDay(startSec.toLong()),
                        LocalTime.ofSecondOfDay(endSec.toLong()),
                    )
                } else {
                    null
                }
            RuleDraft(
                name = s[0] as String,
                packageName = s[1] as String,
                appLabel = s[2] as String,
                keywords = s[3] as String,
                window = window,
                prompt = s[6] as String,
                cwd = s[7] as String?,
                model = s[8] as String?,
                permissionMode = s[9] as String,
                cooldownMinutes = s[10] as Int,
                dailyLimit = s[11] as Int,
                enabled = s[12] as Boolean,
                onlyOnChange = s[13] as Boolean,
                harness = s[14] as String,
                allowAll = s[15] as Boolean,
            )
        },
    )

/** 主机 [backend] 上的“通知触发”：列出规则、开关；点一条进去编辑、删除。通知都在手机上收，命中后在那台上起对话。 */
@Composable
internal fun NotifyTriggerScreen(
    hub: ConversationHub,
    backend: String,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
    defaultHarness: String = Harnesses.DEFAULT,
) {
    val app = LocalContext.current.applicationContext as Application
    LaunchedEffect(Unit) { withContext(Dispatchers.IO) { NotifyRuleStore.load(app) } }
    // 上限按全部设备的规则一起算
    val total = NotifyRuleStore.observed.size
    val rules = NotifyRuleStore.observed.filter { it.backend == backend }
    val listenerGranted = rememberPermissionState(ZetaNotificationListener::granted)
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editing by
        rememberSaveable(stateSaver = RuleTargetSaver) { mutableStateOf<RuleTarget?>(null) }
    val now = WallClock.millis()
    val zone = ZoneId.systemDefault()

    MiuixPage(
        title = Strings.settingsTitleNotifyTriggers(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Add,
                Strings.notifyNewRule(),
                enabled = total < NotifyRules.MAX_RULES,
            ) {
                editing = RuleTarget(++nextOpenId, null)
            }
        },
    ) {
        if (!listenerGranted) {
            item(key = "listener") { ListenerMissing(hub, rules) }
        }
        item(key = "rules") {
            RulesGroup(rules, now, zone, app) { rule ->
                editing = RuleTarget(++nextOpenId, rule.id)
            }
        }
    }

    SlideInPage(editing, onBack = { editing = null }) { target ->
        key(target.openId) {
            RuleEditor(
                hub = hub,
                backend = backend,
                current = target.id?.let { id -> rules.firstOrNull { it.id == id } },
                defaultHarness = defaultHarness,
                onBack = { editing = null },
                onOpenConversation = onOpenConversation,
            )
        }
    }
}

/** 还没有通知使用权：规则不会触发（有开着的规则时标红）。 */
@Composable
private fun ListenerMissing(hub: ConversationHub, rules: List<NotifyRule>) {
    PermissionFixNotice(
        hub,
        PermissionId.NotificationListener,
        Strings.notifyListenerMissing(),
        Strings.notifyListenerMissingSummary(),
        if (rules.any { it.enabled }) StatusTone.Error else StatusTone.Warning,
    )
}

/** 规则一览：每条一行开关，点进去编辑。 */
@Composable
private fun RulesGroup(
    rules: List<NotifyRule>,
    now: Long,
    zone: ZoneId,
    app: Application,
    onEdit: (NotifyRule) -> Unit,
) {
    PreferenceGroup(
        title = Strings.notifyRulesHeader(rules.size),
        footer = Strings.notifyListFooter(),
    ) {
        if (rules.isEmpty()) {
            item {
                EmptyRow(Strings.notifyNoRules(), Strings.settingsScheduleEmptyHint())
            }
        }
        rules.forEach { rule ->
            val summary = ruleSummary(rule, now, zone)
            item(key = rule.id) {
                SwitchWithDividerPreference(
                    title = rule.name,
                    summary = summary,
                    checked = rule.enabled,
                    onCheckedChange = { on ->
                        NotifyRuleStore.updateRule(app, rule.id) { it.copy(enabled = on) }
                    },
                    onClick = { onEdit(rule) },
                )
            }
        }
    }
}

/** 规则的摘要一行：哪个应用，再加今天触发几次、上次的结果。关键词和时段在编辑页里看，关没关着看开关。 */
internal fun ruleSummary(rule: NotifyRule, now: Long, zone: ZoneId): String {
    val last = rule.lastRun
    val fired = NotifyRules.firedToday(rule, now, zone)
    val state =
        if (last?.outcome == RunOutcome.Running) {
            listOf(Strings.settingsScheduleRunning())
        } else {
            listOfNotNull(
                if (fired > 0) Strings.notifyFiredToday(fired) else null,
                last?.let { Strings.settingsScheduleLastOutcome(outcomeWord(it.outcome)) },
            )
        }
    val prefix =
        listOfNotNull(
            harnessBadge(rule.harness),
            rule.appLabel.ifBlank { rule.packageName },
        )
    return (prefix + state).joinToString(" · ")
}

/** 编辑器里开着的那个对话框。 */
private enum class RuleDialog {
    Keywords,
    Start,
    End,
    Cwd,
    Delete,
    Leave,
}

/** 新建或编辑一条规则；编辑时下面还有运行记录和删除。[current] 是清单里这条规则此刻的样子，页面退场期间停在退场前那一刻。 */
@Composable
private fun RuleEditor(
    hub: ConversationHub,
    backend: String,
    current: NotifyRule?,
    defaultHarness: String = Harnesses.DEFAULT,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
) {
    val app = LocalContext.current.applicationContext as Application
    val zone = ZoneId.systemDefault()
    val closing = remember { CloseOnce() }
    val original = heldWhileLeaving(current)
    val initialDraft by
        rememberSaveable(stateSaver = RuleDraftSaver) {
            mutableStateOf(
                original?.let(NotifyRules::draftOf)
                    ?: RuleDraft(
                        "",
                        "",
                        "",
                        "",
                        null,
                        "",
                        harness = Harnesses.normalize(defaultHarness),
                    ),
            )
        }
    var draft by rememberSaveable(stateSaver = RuleDraftSaver) { mutableStateOf(initialDraft) }
    val update: (RuleDraft.() -> RuleDraft) -> Unit = { change -> draft = draft.change() }
    // 关掉“只在某个时段触发”时 draft 里没有时段：记着上次的，再打开时还是它
    var lastWindow by
        rememberSaveable(stateSaver = TimeWindowSaver) {
            mutableStateOf(original?.window ?: TimeWindow(LocalTime.of(8, 0), LocalTime.of(22, 0)))
        }
    fun setWindow(value: TimeWindow) {
        lastWindow = value
        draft = draft.copy(window = value)
    }
    var dialog by remember { mutableStateOf<RuleDialog?>(null) }
    var picking by remember { mutableStateOf(false) }
    val nonce = remember { rulePreviewNonce() }

    val dirty = draft != initialDraft
    val problem = NotifyRules.problem(draft)
    val visibleProblem = problem?.takeIf { draftStarted(draft) || original != null }
    val defaultCwd = hub.defaultCwd(backend)
    val now = WallClock.millis()
    val leave = { if (dirty) dialog = RuleDialog.Leave else onBack() }
    BackHandler(enabled = dirty && dialog != RuleDialog.Leave && !picking) {
        dialog = RuleDialog.Leave
    }

    fun save() {
        if (problem != null) return
        closing.run {
            saveRule(app, backend, original, draft, now)
            onBack()
        }
    }

    MiuixPage(
        title = if (original == null) Strings.notifyNewTitle() else Strings.notifyEditTitle(),
        onBack = leave,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Ok,
                contentDescription = Strings.commonSave(),
                enabled = problem == null && !closing.done,
                onClick = ::save,
            )
        },
        dialogs = {
            RuleDialogs(
                dialog = dialog,
                draft = draft,
                times = draft.window ?: lastWindow,
                defaultCwd = defaultCwd,
                original = original,
                update = update,
                onWindow = ::setWindow,
                onClose = { dialog = null },
                onLeave = {
                    dialog = null
                    onBack()
                },
                onDelete = {
                    dialog = null
                    closing.run {
                        original?.let { deleteRule(app, it) }
                        onBack()
                    }
                },
            )
        },
    ) {
        // 名称是跑完那条通知的标题，也是每次运行那个对话的名字
        item(key = "name") {
            FieldGroup(title = Strings.settingsScheduleName()) {
                TextField(
                    value = draft.name,
                    onValueChange = { text ->
                        update { copy(name = text.clipChars(NotifyRules.MAX_NAME)) }
                    },
                    label = Strings.notifyNameExample(),
                    singleLine = true,
                )
            }
        }
        item(key = "trigger") {
            TriggerGroup(
                draft = draft,
                lastWindow = lastWindow,
                update = update,
                onPickApp = { picking = true },
                onDialog = { dialog = it },
            )
        }
        visibleProblem?.let { text ->
            item(key = "problem") { ListNotice(text, StatusTone.Error) }
        }
        item(key = "prompt") {
            RulePromptField(draft.prompt) { text -> update { copy(prompt = text) } }
        }
        if (draft.prompt.isNotBlank()) {
            textBlock(
                "preview",
                rulePromptPreview(draft, now, nonce),
                title = Strings.notifyPreviewHeader(),
            )
        }
        item(key = "limits") { RuleLimitsGroup(draft, update) }
        item(key = "run") {
            RuleRunGroup(hub, backend, draft, defaultCwd, update) { dialog = RuleDialog.Cwd }
        }
        item(key = "alert") {
            OnlyOnChangeGroup(hub, draft.onlyOnChange) { on -> update { copy(onlyOnChange = on) } }
        }
        if (original != null) {
            item(key = "record") { RuleRecordGroup(hub, original, now, zone, onOpenConversation) }
            item(key = "delete") {
                PreferenceGroup {
                    item { DangerRow(Strings.notifyDeleteRule()) { dialog = RuleDialog.Delete } }
                }
            }
        }
    }

    SlideInPage(visible = picking, onBack = { picking = false }) {
        AppPicker(
            current = draft.packageName,
            onPick = { pkg, label ->
                update { copy(packageName = pkg, appLabel = label) }
                picking = false
            },
            onBack = { picking = false },
        )
    }
}

/** 名称或指令填过了：这时才在触发条件下面说哪里还不对。 */
private fun draftStarted(draft: RuleDraft): Boolean =
    draft.name.isNotBlank() || draft.prompt.isNotBlank()

/** 存下规则：新建的加进去，编辑的照草稿改。 */
private fun saveRule(
    app: Application,
    backend: String,
    original: NotifyRule?,
    draft: RuleDraft,
    now: Long,
) {
    if (original == null) {
        NotifyRuleStore.update(app) { it + NotifyRules.toRule(draft, now, backend = backend) }
    } else {
        NotifyRuleStore.updateRule(app, original.id) { NotifyRules.applyDraft(it, draft) }
    }
}

/** 删掉规则和它留在通知栏里的通知；之前运行留下的对话还在。 */
private fun deleteRule(app: Application, rule: NotifyRule) {
    NotifyRuleStore.update(app) { list -> list.filterNot { it.id == rule.id } }
    ScheduleRunner.clearNotification(app, NotifyRecords, rule.id)
}

/** 编辑器的对话框：时段的起止、关键词、工作目录和删除确认。 */
@Composable
private fun RuleDialogs(
    dialog: RuleDialog?,
    draft: RuleDraft,
    times: TimeWindow,
    defaultCwd: String,
    original: NotifyRule?,
    update: (RuleDraft.() -> RuleDraft) -> Unit,
    onWindow: (TimeWindow) -> Unit,
    onClose: () -> Unit,
    onLeave: () -> Unit,
    onDelete: () -> Unit,
) {
    var keywordsInput by remember(dialog) { mutableStateOf(draft.keywords) }
    TimeDialog(
        visible = dialog == RuleDialog.Start,
        initial = times.start,
        onConfirm = {
            onWindow(times.copy(start = it))
            onClose()
        },
        onDismiss = onClose,
    )
    TimeDialog(
        visible = dialog == RuleDialog.End,
        initial = times.end,
        onConfirm = {
            onWindow(times.copy(end = it))
            onClose()
        },
        onDismiss = onClose,
    )
    TextInputDialog(
        show = dialog == RuleDialog.Keywords,
        title = Strings.notifyKeywords(),
        summary = Strings.notifyKeywordsHelp(),
        value = keywordsInput,
        onValueChange = { keywordsInput = it },
        label = Strings.notifyKeywordsExample(),
        confirmText = Strings.commonOk(),
        onConfirm = {
            update { copy(keywords = keywordsInput.trim()) }
            onClose()
        },
        onDismissRequest = onClose,
    )
    CwdDialog(
        visible = dialog == RuleDialog.Cwd,
        cwd = draft.cwd.orEmpty(),
        defaultCwd = defaultCwd,
        onConfirm = { cwd ->
            update { copy(cwd = cwd) }
            onClose()
        },
        onDismiss = onClose,
    )
    ConfirmDialog(
        show = dialog == RuleDialog.Delete,
        title = Strings.notifyDeleteRule(),
        summary = original?.let { Strings.notifyDeleteConfirm(it.name) },
        confirmText = Strings.commonDelete(),
        destructive = true,
        onConfirm = onDelete,
        onDismissRequest = onClose,
    )
    ConfirmDialog(
        show = dialog == RuleDialog.Leave,
        title = Strings.setupClaudeDiscardTitle(),
        summary = null,
        confirmText = Strings.setupClaudeDiscard(),
        destructive = true,
        onConfirm = onLeave,
        onDismissRequest = onClose,
    )
}

/** 触发条件：哪个应用、关键词，和只在某个时段触发（打开时下面是起止时间）。 */
@Composable
private fun TriggerGroup(
    draft: RuleDraft,
    lastWindow: TimeWindow,
    update: (RuleDraft.() -> RuleDraft) -> Unit,
    onPickApp: () -> Unit,
    onDialog: (RuleDialog) -> Unit,
) {
    val window = draft.window
    PreferenceGroup(title = Strings.notifyTrigger()) {
        item(key = "app") {
            ArrowPreference(
                title = Strings.notifyApp(),
                summary = draft.packageName.takeIf { it.isNotBlank() && it != draft.appLabel },
                endActions = {
                    PreferenceValue(
                        draft.appLabel
                            .ifBlank { draft.packageName }
                            .ifBlank { Strings.notifyChoose() },
                    )
                },
                onClick = onPickApp,
            )
        }
        item(key = "keywords") {
            BasicComponent(
                title = Strings.notifyKeywords(),
                summary = keywordsSummary(draft.keywords),
                onClick = { onDialog(RuleDialog.Keywords) },
            )
        }
        item(key = "window") {
            SwitchPreference(
                title = Strings.notifyOnlyWindow(),
                summary = window?.let(NotifyRules::windowText) ?: Strings.notifyAllDay(),
                checked = window != null,
                onCheckedChange = { on -> update { copy(window = lastWindow.takeIf { on }) } },
            )
        }
        if (window != null) {
            item(key = "start") {
                ValuePickerRow(Strings.notifyFrom(), Schedules.clock(window.start)) {
                    onDialog(RuleDialog.Start)
                }
            }
            item(key = "end") {
                ValuePickerRow(Strings.notifyTo(), Schedules.clock(window.end)) {
                    onDialog(RuleDialog.End)
                }
            }
        }
    }
}

private fun keywordsSummary(keywords: String): String =
    NotifyRules.parseKeywords(keywords)
        .takeIf { it.isNotEmpty() }
        ?.joinToString(Strings.notifyKeywordSeparator()) ?: Strings.notifyKeywordsAny()

/** 指令输入框；用了 {title}、{text} 时下面提醒验证码等内容也会原样交给 Claude。 */
@Composable
private fun RulePromptField(prompt: String, onChange: (String) -> Unit) {
    val risky = NotifyRules.usesPlaceholders(prompt)
    Column {
        FieldGroup(
            title = Strings.settingsSchedulePrompt(),
            footer = if (risky) null else promptFooter(),
        ) {
            TextField(
                value = prompt,
                onValueChange = onChange,
                label = Strings.notifyPromptExample("{text}"),
                maxLines = 10,
            )
        }
        if (risky) {
            PreferenceGroup(footer = promptFooter()) {
                item {
                    // 用了 {title}、{text} 时，验证码、银行和支付通知也原样发出去；不想交出去的应用，不要给它设规则
                    NoticeRow(
                        title = Strings.notifyRiskyTitle(),
                        tone = StatusTone.Warning,
                        summary = Strings.notifyRiskySummary(),
                    )
                }
            }
        }
    }
}

/** 用一条示例通知预览发给助手的样子；分隔符里的随机串每次运行都不一样。 */
internal fun rulePromptPreview(draft: RuleDraft, now: Long, nonce: String): String {
    val sample =
        PostedNotification(
            key = "",
            postTime = now,
            packageName = draft.packageName,
            title = Strings.notifySampleTitle(),
            text = Strings.notifySampleText(),
        )
    return NotifyRules.render(
        draft.prompt,
        sample,
        draft.appLabel.ifBlank { Strings.notifySampleApp() },
        nonce,
    )
}

/** 防止失控：冷却时间和每天最多几次（每天的次数第二天重新计数；同一条通知只触发一次）。 */
@Composable
private fun RuleLimitsGroup(draft: RuleDraft, update: (RuleDraft.() -> RuleDraft) -> Unit) {
    PreferenceGroup(
        title = Strings.notifyLimits(),
        footer = Strings.notifyLimitsFooter(),
    ) {
        val cooldown = draft.cooldownMinutes
        val cooldowns = (NotifyRules.COOLDOWN_CHOICES + cooldown).distinct().sorted()
        item(key = "cooldown") {
            DropdownPreference(
                title = Strings.notifyCooldown(),
                items = cooldowns.map(NotifyRules::cooldownText),
                selectedIndex = cooldowns.indexOf(cooldown),
                onSelectedIndexChange = { index ->
                    cooldowns.getOrNull(index)?.let { minutes ->
                        update { copy(cooldownMinutes = minutes) }
                    }
                },
            )
        }
        val dailyLimit = draft.dailyLimit
        val limits = (NotifyRules.DAILY_LIMIT_CHOICES + dailyLimit).distinct().sorted()
        item(key = "limit") {
            DropdownPreference(
                title = Strings.notifyDailyMax(),
                items = limits.map(Strings::notifyTimes),
                selectedIndex = limits.indexOf(dailyLimit),
                onSelectedIndexChange = { index ->
                    limits.getOrNull(index)?.let { limit -> update { copy(dailyLimit = limit) } }
                },
            )
        }
    }
}

/** 运行方式：工作目录、模型、权限模式；不在安全模式时说明风险。 */
@Composable
private fun RuleRunGroup(
    hub: ConversationHub,
    backend: String,
    draft: RuleDraft,
    defaultCwd: String,
    update: (RuleDraft.() -> RuleDraft) -> Unit,
    onPickCwd: () -> Unit,
) {
    PreferenceGroup(
        title = Strings.settingsScheduleRunGroup(),
        footer = Strings.notifyRunFooter(),
    ) {
        item(key = "harness") {
            HarnessPreference(draft.harness) { chosen ->
                if (chosen != draft.harness) {
                    val (nextMode, nextAllowAll) =
                        migratePermissionForHarness(chosen, draft.permissionMode, draft.allowAll)
                    update {
                        copy(
                            harness = chosen,
                            model = null,
                            permissionMode = nextMode,
                            allowAll = nextAllowAll,
                        )
                    }
                }
            }
        }
        item(key = "cwd") {
            BasicComponent(
                title = Strings.commonWorkingDir(),
                summary =
                    draft.cwd.orEmpty().ifBlank { Strings.settingsScheduleDefaultCwd(defaultCwd) },
                onClick = onPickCwd,
            )
        }
        item(key = "model") {
            ModelPreference(hub, backend, draft.model, draft.harness) { model ->
                update { copy(model = model) }
            }
        }
        val mode = draft.permissionMode
        item(key = "mode") {
            PermissionModePreference(
                harness = draft.harness,
                mode = mode,
                allowAll = draft.allowAll,
                onMode = { chosen -> update { copy(permissionMode = chosen) } },
                onAllowAll = { on -> update { copy(allowAll = on) } },
            )
        }
        if (NotifyRules.hasRisk(draft.harness, mode, draft.allowAll)) {
            item(key = "risk") { RuleRiskRow(draft.harness, mode, draft.allowAll) }
        }
    }
}

@Composable
private fun RuleRiskRow(harness: String, mode: String, allowAll: Boolean) {
    // 自动接受编辑只放行改文件；完全放行与 Antigravity 的全部放行放行所有操作；自动判断由工具自己决定放行哪些。只给信得过的应用这样设
    val allowAllOn = Harnesses.allowAll(harness, allowAll)
    val riskLabel =
        if (allowAllOn) Strings.settingsFollowAgyAllowAll() else permissionModeLabel(mode)
    val riskSummary =
        if (!allowAllOn && mode == "acceptEdits") Strings.notifyRiskEdits()
        else Strings.notifyRiskAll()
    NoticeRow(
        title = Strings.notifyModeRisk(riskLabel),
        tone = StatusTone.Warning,
        summary = riskSummary,
    )
}

/** 运行记录：上一次运行、今天触发几次（和冷却到什么时候），有跳过的说明跳过了几次。 */
@Composable
private fun RuleRecordGroup(
    hub: ConversationHub,
    original: NotifyRule,
    now: Long,
    zone: ZoneId,
    onOpenConversation: () -> Unit,
) {
    PreferenceGroup(title = Strings.commonRunHistory()) {
        original.lastRun?.let { run ->
            item(key = "last") {
                LastRunRow(hub, run, Instant.ofEpochMilli(now), zone, onOpenConversation)
            }
        }
        item(key = "today") {
            val fired = NotifyRules.firedToday(original, now, zone)
            val until = NotifyRules.cooldownUntil(original, now)
            BasicComponent(
                title = Strings.notifyFiredToday(fired),
                summary =
                    listOfNotNull(
                            Strings.notifyDailyLimitValue(original.dailyLimit),
                            cooldownText(until, now, zone),
                        )
                        .joinToString(" · "),
            )
        }
        if (original.skips > 0) {
            item(key = "skips") {
                SkipsRow(
                    original.skips,
                    original.lastSkip,
                    Strings.settingsScheduleSkippedBusy(),
                    Instant.ofEpochMilli(now),
                    zone,
                )
            }
        }
    }
}

/** “冷却到 …”；不在冷却时为 null。 */
private fun cooldownText(until: Long?, now: Long, zone: ZoneId): String? = until?.let {
    Strings.notifyCooldownUntil(
        Schedules.formatWhen(Instant.ofEpochMilli(it), Instant.ofEpochMilli(now), zone),
    )
}

/** 选应用时列出的一个。 */
private class AppEntry(val packageName: String, val label: String)

/** 有桌面图标的应用（Zeta 自己除外），按名字排序。 */
private fun launcherApps(context: Context): List<AppEntry> {
    val collator = Collator.getInstance(Locale.CHINA)
    return InstalledApps.launchable(context)
        .map { AppEntry(it.packageName, it.label) }
        .filterNot { AppVariant.isZetaPackage(it.packageName) }
        .distinctBy { it.packageName }
        .sortedWith { a, b -> collator.compare(a.label, b.label) }
}

/** 选应用：通知栏里现在有通知的排前面，下面是全部有桌面图标的应用；别的可以手动输入包名。 顶栏下面是 Miuix 的搜索框：点进去后列表换成搜索结果，点取消或返回回到列表。 */
@Composable
private fun AppPicker(
    current: String,
    onPick: (packageName: String, label: String) -> Unit,
    onBack: () -> Unit,
) {
    val context = LocalContext.current
    var apps by remember { mutableStateOf<List<AppEntry>?>(null) }
    var active by remember { mutableStateOf<List<AppEntry>>(emptyList()) }
    LaunchedEffect(Unit) {
        val (all, recent) = withContext(Dispatchers.IO) { loadPickerApps(context) }
        active = recent
        apps = all
    }
    var query by remember { mutableStateOf("") }
    var searching by remember { mutableStateOf(false) }
    // 手动输入包名的对话框开着时是框里先填好的字（搜索时是搜的那串），关着是 null
    var manual by remember { mutableStateOf<String?>(null) }
    val stopSearching = {
        searching = false
        query = ""
    }
    val onExpandedChange = { expanded: Boolean ->
        if (expanded) searching = true else stopSearching()
    }
    // 列表的滚动位置提出来：搜索时列表换成结果，回来时还在原处
    val listState = rememberLazyListState()
    val resultsState = rememberLazyListState()
    LaunchedEffect(searching, query) { if (searching) resultsState.scrollToItem(0) }
    val shownState = if (searching) resultsState else listState
    val cards = AppCards(current, onPick, manualRow = { prefill -> manual = prefill })
    MiuixPage(
        title = Strings.notifyPickApp(),
        onBack = onBack,
        topBarBottomContent = {
            SearchBar(
                modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
                inputField = {
                    InputField(
                        query = query,
                        onQueryChange = { query = it },
                        onSearch = { query = it },
                        expanded = searching,
                        onExpandedChange = onExpandedChange,
                        label = Strings.notifySearchApps(),
                    )
                },
                outsideEndAction = {
                    Text(
                        text = Strings.commonCancel(),
                        modifier =
                            Modifier.padding(end = 12.dp)
                                .clickable(
                                    interactionSource = null,
                                    indication = null,
                                    onClick = stopSearching,
                                ),
                        style = MiuixTheme.textStyles.body1,
                        fontWeight = FontWeight.Bold,
                        color = MiuixTheme.colorScheme.primary,
                    )
                },
                expanded = searching,
                onExpandedChange = onExpandedChange,
                content = {},
            )
        },
        listState = shownState,
        dialogs = {
            ManualPackageDialog(
                show = manual != null,
                initial = manual.orEmpty(),
                apps = apps,
                onPick = { pkg, label ->
                    manual = null
                    onPick(pkg, label)
                },
                onDismiss = { manual = null },
            )
        },
    ) {
        if (searching) appSearchItems(apps, active, query, cards)
        else appListItems(apps, active, cards)
    }
}

/** 有桌面图标的应用，和通知栏里现在有通知的那些（名字取前者的，没有的另查）。 */
private fun loadPickerApps(context: Context): Pair<List<AppEntry>, List<AppEntry>> {
    val all = launcherApps(context)
    val labels = all.associate { it.packageName to it.label }
    return all to
        ZetaNotificationListener.activePackages().map {
            AppEntry(it, labels[it] ?: InstalledApps.label(context, it))
        }
}

/** 应用名或包名里有 [query]（去掉首尾空白，不分大小写）。 */
private fun appMatches(entry: AppEntry, query: String): Boolean =
    entry.label.contains(query.trim(), ignoreCase = true) ||
        entry.packageName.contains(query.trim(), ignoreCase = true)

/** 画应用卡片要的：现在选的是哪个、点了选哪个，和卡片头上“手动输入包名”那一行。 */
private class AppCards(
    val current: String,
    val onPick: (packageName: String, label: String) -> Unit,
    val manualRow: (prefill: String) -> Unit,
)

@Composable
private fun AppRow(entry: AppEntry, cards: AppCards) {
    BasicComponent(
        title = entry.label,
        summary = entry.packageName.takeIf { it != entry.label },
        endActions =
            if (entry.packageName == cards.current) ({ PreferenceValue(Strings.commonCurrent()) })
            else null,
        onClick = { cards.onPick(entry.packageName, entry.label) },
    )
}

@Composable
private fun ManualRow(cards: AppCards, prefill: String = "") {
    BasicComponent(title = Strings.notifyManualPackage(), onClick = { cards.manualRow(prefill) })
}

/** 一张卡片里的一串应用，逐行放进列表（全部应用可能有几百个）。[manual] 时卡片里排在应用前面的是“手动输入包名”。 */
private fun LazyListScope.appCard(
    key: String,
    title: String?,
    entries: List<AppEntry>,
    cards: AppCards,
    footer: String? = null,
    manual: Boolean = false,
    prefill: String = "",
) {
    val offset = if (manual) 1 else 0
    val count = entries.size + offset
    if (title != null) item(key = "$key:title") { SmallTitle(text = title) }
    if (manual)
        item(key = "$key:head") {
            CardListSegment(0, count, footerBelow = footer != null) { ManualRow(cards, prefill) }
        }
    itemsIndexed(entries, key = { _, entry -> "$key:${entry.packageName}" }) { index, entry ->
        CardListSegment(index + offset, count, footerBelow = footer != null) {
            AppRow(entry, cards)
        }
    }
    if (footer != null) item(key = "$key:footer") { FooterHint(summary = footer) }
}

/** 平时的列表：通知栏里现在有通知的，然后是全部应用（最多 400 个）；还没读到时说明一行。 */
private fun LazyListScope.appListItems(
    apps: List<AppEntry>?,
    active: List<AppEntry>,
    cards: AppCards,
) {
    if (apps == null) {
        item(key = "loading") {
            PreferenceGroup {
                item { LoadingRow(Strings.notifyLoadingApps()) }
            }
        }
        return
    }
    if (active.isNotEmpty()) appCard("recent", Strings.notifyActiveApps(), active, cards)
    appCard(
        key = "all",
        title = Strings.notifyAllApps(),
        entries = apps.take(400),
        cards = cards,
        footer = Strings.notifyAllAppsFooter(),
        manual = true,
    )
}

/**
 * 搜索结果：通知栏里有通知的匹配项在前，其余的（不重复）在后；没输入时是空的。「手动输入包名」打开时框里先填好搜的这串；一个都没找到时说没找到，
 * 下面就是这一行（没有桌面图标的应用不在列表里，常常是要手动输入包名的）。
 */
private fun LazyListScope.appSearchItems(
    all: List<AppEntry>?,
    active: List<AppEntry>,
    query: String,
    cards: AppCards,
) {
    if (query.isBlank()) return
    val typed = query.trim()
    val recent = active.filter { appMatches(it, query) }
    if (all == null && recent.isEmpty()) {
        // 应用列表还在读：先别下「没找到」的结论
        appListItems(null, active, cards)
        return
    }
    val rest =
        all.orEmpty()
            .filter { entry ->
                appMatches(entry, query) && recent.none { it.packageName == entry.packageName }
            }
            .take(400)
    if (recent.isEmpty() && rest.isEmpty()) {
        item(key = "found-none") {
            PreferenceGroup {
                // 搜不到是一句提示（正常字色），不是一行禁用项；下一行就是出路
                item {
                    NoticeRow(
                        Strings.notifyNoAppFound(typed),
                        StatusTone.Neutral,
                        Strings.notifyNoAppFoundHint(),
                    )
                }
                item { ManualRow(cards, typed) }
            }
        }
        return
    }
    if (recent.isNotEmpty()) appCard("found-recent", Strings.notifyActiveApps(), recent, cards)
    appCard("found-all", Strings.notifyAllApps(), rest, cards, manual = true, prefill = typed)
}

/** 手动输入包名；名字从读到的列表里找，找不到另查。 */
@Composable
private fun ManualPackageDialog(
    show: Boolean,
    initial: String,
    apps: List<AppEntry>?,
    onPick: (packageName: String, label: String) -> Unit,
    onDismiss: () -> Unit,
) {
    val context = LocalContext.current
    var input by remember(show) { mutableStateOf(initial) }
    TextInputDialog(
        show = show,
        title = Strings.notifyPackageDialog(),
        summary = Strings.notifyPackageExample(),
        value = input,
        onValueChange = { input = it.trim() },
        label = "com.example.app",
        confirmText = Strings.commonOk(),
        confirmEnabled = input.isNotBlank(),
        onConfirm = {
            val pkg = input.trim()
            onPick(
                pkg,
                apps?.firstOrNull { it.packageName == pkg }?.label
                    ?: InstalledApps.label(context, pkg),
            )
        },
        onDismissRequest = onDismiss,
    )
}
