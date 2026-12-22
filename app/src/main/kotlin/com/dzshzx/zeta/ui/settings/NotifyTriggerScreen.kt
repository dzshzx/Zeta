package com.dzshzx.zeta.ui.settings

import android.app.Application
import android.content.Context
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.HarnessOption
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.migration.ArchivedAutomationView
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
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SearchField
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.SwitchWithDividerPreference
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.TrimInputTransformation
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.components.rememberJsonState
import java.text.Collator
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

private fun promptFooter() = Strings.notifyPromptFooter("{title}", "{text}", "{app}")

@Composable
internal fun NotifyTriggerEntry(backend: String, onOpen: () -> Unit) {
    val context = LocalContext.current
    val notifyRules = LocalPlatform.current.notifyRules
    LaunchedEffect(notifyRules) { withContext(Dispatchers.IO) { notifyRules.load(context) } }
    val observed = notifyRules.observed
    val rules = remember(observed, backend) { observed.filter { it.backend == backend } }
    val enabled = remember(rules) { rules.count { it.enabled } }
    ArrowPreference(
        title = Strings.settingsTitleNotifyTriggers(),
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

@Composable
internal fun NotifyTriggerScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
    defaultHarness: String = Harnesses.DEFAULT,
) {
    val app = LocalContext.current.applicationContext as Application
    val notifyRules = LocalPlatform.current.notifyRules
    LaunchedEffect(notifyRules) { withContext(Dispatchers.IO) { notifyRules.load(app) } }
    val observed = notifyRules.observed
    val total = observed.size
    val canAdd = total < NotifyRules.MAX_RULES
    val rules = remember(observed, backend) { observed.filter { it.backend == backend } }
    val localArchived = notifyRules.archivedObserved
    val hubArchived = rememberHubArchivedAutomations(backend)
    val archived =
        remember(localArchived, hubArchived.notifyRules, backend) {
            mergeArchivedWithHub(localArchived, hubArchived.notifyRules, backend) { item ->
                ArchivedAutomationView(
                    id = item.id,
                    name = item.name,
                    prompt = item.prompt,
                    backend = item.backend,
                    harness = item.harness,
                    subtitle = item.appLabel.ifBlank { item.packageName },
                    fromHub = false,
                )
            }
        }
    val listenerGranted = rememberPermissionState(ZetaNotificationListener::granted)
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editing by
        rememberSaveable(stateSaver = OpenTargetSaver) { mutableStateOf<OpenTarget?>(null) }
    var selectedArchived by remember(backend) { mutableStateOf<ArchivedAutomationView?>(null) }
    val now = WallClock.millis()
    val zone = ZoneId.systemDefault()

    MiuixPage(
        title = Strings.settingsTitleNotifyTriggers(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Add,
                Strings.notifyNewRule(),
                enabled = canAdd,
            ) {
                editing = OpenTarget(++nextOpenId, null)
            }
        },
        dialogs = {
            ArchivedAutomationDialogs(
                selected = selectedArchived,
                onDismiss = { selectedArchived = null },
                onDelete = { item -> notifyRules.deleteArchivedRule(app, item.id) },
            )
        },
    ) {
        if (!listenerGranted) {
            item(key = "listener") { ListenerMissing(rules) }
        }
        if (!canAdd) {
            item(key = "limit") {
                ListNotice(
                    text = Strings.notifyLimitReached(NotifyRules.MAX_RULES),
                    tone = StatusTone.Neutral,
                    summary = Strings.notifyLimitReachedSummary(),
                )
            }
        }
        item(key = "rules") {
            RulesGroup(rules, notifyRules, now, zone, app) { rule ->
                editing = OpenTarget(++nextOpenId, rule.id)
            }
        }
        if (archived.isNotEmpty()) {
            item(key = "archived") {
                ArchivedAutomationsGroup(
                    title = Strings.notifyArchivedTitle(archived.size),
                    footer = Strings.notifyArchivedFooter(),
                    items = archived,
                    onOpen = { selectedArchived = it },
                )
            }
        }
    }

    SlideInPage(editing, onBack = { editing = null }) { target ->
        key(target.openId) {
            RuleEditor(
                backend = backend,
                current = target.id?.let { id -> rules.firstOrNull { it.id == id } },
                defaultHarness = defaultHarness,
                onBack = { editing = null },
                onOpenConversation = onOpenConversation,
            )
        }
    }
}

@Composable
private fun ListenerMissing(rules: List<NotifyRule>) {
    PermissionFixNotice(
        PermissionId.NotificationListener,
        Strings.notifyListenerMissing(),
        Strings.notifyListenerMissingSummary(),
        if (rules.any { it.enabled }) StatusTone.Error else StatusTone.Warning,
    )
}

@Composable
private fun RulesGroup(
    rules: List<NotifyRule>,
    notifyRules: NotifyRuleStore,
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
                        notifyRules.updateRule(app, rule.id) { it.copy(enabled = on) }
                    },
                    onClick = { onEdit(rule) },
                )
            }
        }
    }
}

internal fun ruleSummary(rule: NotifyRule, now: Long, zone: ZoneId): String {
    val last = rule.lastRun
    val fired = NotifyRules.firedToday(rule, now, zone)
    val state =
        when {
            last?.outcome == RunOutcome.Running -> listOf(Strings.settingsScheduleRunning())
            else ->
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

private enum class RuleDialog {
    Keywords,
    Start,
    End,
    Cwd,
    Delete,
}

@Composable
private fun RuleEditor(
    backend: String,
    current: NotifyRule?,
    defaultHarness: String = Harnesses.DEFAULT,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
) {
    val app = LocalContext.current.applicationContext as Application
    val deviceSettings = LocalDeviceSettings.current
    val notifyRules = LocalPlatform.current.notifyRules
    val zone = ZoneId.systemDefault()
    val closing = remember { CloseOnce() }
    val original = heldWhileLeaving(current)
    val initialDraft by rememberJsonState {
        original?.let(NotifyRules::draftOf)
            ?: run {
                val resolved = Harnesses.resolveOrDefault(defaultHarness)
                RuleDraft(
                    "",
                    "",
                    "",
                    "",
                    null,
                    "",
                    permissionMode =
                        Harnesses.normalizePermission(resolved, NotifyRules.DEFAULT_MODE, false)
                            .first,
                    harness = resolved,
                )
            }
    }
    var draft by rememberJsonState { initialDraft }
    val update: (RuleDraft.() -> RuleDraft) -> Unit = { change -> draft = draft.change() }
    var lastWindow by rememberJsonState {
        original?.window ?: TimeWindow(LocalTime.of(8, 0), LocalTime.of(22, 0))
    }
    fun setWindow(value: TimeWindow) {
        lastWindow = value
        draft = draft.copy(window = value)
    }
    var dialog by remember { mutableStateOf<RuleDialog?>(null) }
    var picking by remember { mutableStateOf(false) }
    val nonce = remember { NotifyRules.nonce() }

    val dirty = draft != initialDraft
    val problem = NotifyRules.problem(draft)
    val visibleProblem = problem?.takeIf { draftStarted(draft) || original != null }
    val defaultCwd = deviceSettings.defaultCwd(backend)
    val now = WallClock.millis()
    fun save() {
        if (problem != null) return
        closing.run {
            saveRule(app, notifyRules, backend, original, draft, now)
            onBack()
        }
    }

    EditorPage(
        title = if (original == null) Strings.notifyNewTitle() else Strings.notifyEditTitle(),
        dirty = dirty,
        canSave = problem == null && !closing.done,
        onSave = ::save,
        onBack = onBack,
        interceptBack = !picking,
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
                onDelete = {
                    dialog = null
                    closing.run {
                        original?.let { deleteRule(app, notifyRules, it) }
                        onBack()
                    }
                },
            )
        },
    ) {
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
        item(key = "run") { RuleRunGroup(backend, draft, update) { dialog = RuleDialog.Cwd } }
        item(key = "alert") {
            OnlyOnChangeGroup(draft.onlyOnChange) { on -> update { copy(onlyOnChange = on) } }
        }
        if (original != null) {
            item(key = "record") { RuleRecordGroup(original, now, zone, onOpenConversation) }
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

private fun draftStarted(draft: RuleDraft): Boolean =
    draft.name.isNotBlank() || draft.prompt.isNotBlank()

private fun saveRule(
    app: Application,
    notifyRules: NotifyRuleStore,
    backend: String,
    original: NotifyRule?,
    draft: RuleDraft,
    now: Long,
) {
    if (original == null) {
        notifyRules.update(app) { it + NotifyRules.toRule(draft, now, backend = backend) }
    } else {
        notifyRules.updateRule(app, original.id) { NotifyRules.applyDraft(it, draft) }
    }
}

private fun deleteRule(app: Application, notifyRules: NotifyRuleStore, rule: NotifyRule) {
    notifyRules.update(app) { list -> list.filterNot { it.id == rule.id } }
    ScheduleRunner.clearNotification(app, NotifyRecords, rule.id)
}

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
}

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
            ActionRow(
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
                ArrowPreference(
                    title = Strings.notifyFrom(),
                    endActions = { PreferenceValue(Schedules.clock(window.start)) },
                    onClick = { onDialog(RuleDialog.Start) },
                )
            }
            item(key = "end") {
                ArrowPreference(
                    title = Strings.notifyTo(),
                    endActions = { PreferenceValue(Schedules.clock(window.end)) },
                    onClick = { onDialog(RuleDialog.End) },
                )
            }
        }
    }
}

private fun keywordsSummary(keywords: String): String =
    NotifyRules.parseKeywords(keywords)
        .takeIf { it.isNotEmpty() }
        ?.joinToString(Strings.notifyKeywordSeparator()) ?: Strings.notifyKeywordsAny()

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

@Composable
private fun RuleLimitsGroup(
    draft: RuleDraft,
    update: (RuleDraft.() -> RuleDraft) -> Unit,
) {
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

@Composable
private fun RuleRunGroup(
    backend: String,
    draft: RuleDraft,
    update: (RuleDraft.() -> RuleDraft) -> Unit,
    onPickCwd: () -> Unit,
) {
    UnattendedRunGroup(
        backend = backend,
        params =
            RunParams(
                harness = draft.harness,
                cwd = draft.cwd.orEmpty(),
                model = draft.model,
                mode = draft.permissionMode,
                allowAll = draft.allowAll,
            ),
        footer = Strings.notifyRunFooter(),
        onChange = { next ->
            update {
                copy(
                    harness = next.harness,
                    cwd = next.cwd.ifEmpty { null },
                    model = next.model,
                    permissionMode = next.mode,
                    allowAll = next.allowAll,
                )
            }
        },
        onPickCwd = onPickCwd,
    ) {
        if (NotifyRules.hasRisk(draft.harness, draft.permissionMode, draft.allowAll)) {
            item(key = "risk") { RuleRiskRow(draft.harness, draft.permissionMode, draft.allowAll) }
        }
    }
}

@Composable
private fun RuleRiskRow(harness: String, mode: String, allowAll: Boolean) {
    val allowAllOn = Harnesses.allowAll(harness, allowAll)
    val riskLabel =
        if (allowAllOn) Strings.settingsFollowAgyAllowAll() else permissionModeLabel(mode, harness)
    val riskSummary =
        if (
            !allowAllOn &&
                Harnesses.desc(harness).permissionModeRisk(mode) == HarnessOption.RISK_EDITS
        )
            Strings.notifyRiskEdits()
        else Strings.notifyRiskAll()
    NoticeRow(
        title = Strings.notifyModeRisk(riskLabel),
        tone = StatusTone.Warning,
        summary = riskSummary,
    )
}

@Composable
private fun RuleRecordGroup(
    original: NotifyRule,
    now: Long,
    zone: ZoneId,
    onOpenConversation: () -> Unit,
) {
    PreferenceGroup(title = Strings.commonRunHistory()) {
        original.lastRun?.let { run ->
            item(key = "last") {
                LastRunRow(run, Instant.ofEpochMilli(now), zone, onOpenConversation)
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

private fun cooldownText(until: Long?, now: Long, zone: ZoneId): String? = until?.let {
    Strings.notifyCooldownUntil(
        Schedules.formatWhen(Instant.ofEpochMilli(it), Instant.ofEpochMilli(now), zone),
    )
}

private class AppEntry(val packageName: String, val label: String)

private fun launcherApps(context: Context): List<AppEntry> {
    val collator = Collator.getInstance(Locale.CHINA)
    return InstalledApps.launchable(context)
        .map { AppEntry(it.packageName, it.label) }
        .filterNot { AppVariant.isZetaPackage(it.packageName) }
        .distinctBy { it.packageName }
        .sortedWith { a, b -> collator.compare(a.label, b.label) }
}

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
    var manual by remember { mutableStateOf<String?>(null) }
    val stopSearching = {
        searching = false
        query = ""
    }
    val onExpandedChange = { expanded: Boolean ->
        if (expanded) searching = true else stopSearching()
    }
    val listState = rememberLazyListState()
    val resultsState = rememberLazyListState()
    LaunchedEffect(searching, query) { if (searching) resultsState.scrollToItem(0) }
    val shownState = if (searching) resultsState else listState
    val cards = AppCards(current, onPick, manualRow = { prefill -> manual = prefill })
    MiuixPage(
        title = Strings.notifyPickApp(),
        onBack = onBack,
        topBarBottomContent = {
            SearchField(
                query = query,
                onQueryChange = { query = it },
                expanded = searching,
                onExpandedChange = onExpandedChange,
                modifier = Modifier.padding(bottom = 8.dp),
                label = Strings.notifySearchApps(),
                onCancel = stopSearching,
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

private fun loadPickerApps(context: Context): Pair<List<AppEntry>, List<AppEntry>> {
    val all = launcherApps(context)
    val labels = all.associate { it.packageName to it.label }
    return all to
        ZetaNotificationListener.activePackages().map {
            AppEntry(it, labels[it] ?: InstalledApps.label(context, it))
        }
}

private fun appMatches(entry: AppEntry, query: String): Boolean =
    entry.label.contains(query.trim(), ignoreCase = true) ||
        entry.packageName.contains(query.trim(), ignoreCase = true)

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
    ActionRow(title = Strings.notifyManualPackage(), onClick = { cards.manualRow(prefill) })
}

private fun LazyListScope.appCard(
    key: String,
    title: String?,
    entries: List<AppEntry>,
    cards: AppCards,
    footer: String? = null,
    manual: Boolean = false,
    prefill: String = "",
) {
    cardListGroup(key = key, title = title, footer = footer) {
        if (manual) item(key = "head") { ManualRow(cards, prefill) }
        items(
            entries,
            key = { _, entry -> entry.packageName },
            contentType = { _, _ -> "notify_app_row" },
        ) { _, entry ->
            AppRow(entry, cards)
        }
    }
}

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
        inputTransformation = TrimInputTransformation,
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
