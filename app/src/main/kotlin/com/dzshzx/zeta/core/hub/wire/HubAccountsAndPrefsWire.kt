package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable internal data class AccountLoginWire(val url: String = "", val notice: String = "")

@Serializable
internal data class QuotaWindowWire(
    val label: String? = null,
    val percent: String? = null,
    val used: Double? = null,
    val severity: String = "",
    val reset: String = "",
)

@Serializable
internal data class QuotaExtraWire(
    val label: String = "",
    val amount: String = "",
    val used: Double? = null,
    val detail: String = "",
)

@Serializable
internal data class ResetCreditWire(
    val label: String,
    val action: String,
    val title: String,
    val confirm: String,
    val key: String,
    val note: String,
)

@Serializable
internal data class QuotaViewWire(
    @SerialName("reset_credit") val resetCredit: ResetCreditWire? = null,
    val plan: String = "",
    val unavailable: Boolean = false,
    @SerialName("login_ended") val loginEnded: Boolean = false,
    val blocked: Boolean = false,
    @SerialName("blocked_until") val blockedUntil: String = "",
    val windows: List<QuotaWindowWire?>? = null,
    val extra: QuotaExtraWire? = null,
    val footnote: String = "",
    val refreshing: Boolean = false,
    val headline: QuotaWindowWire? = null,
)

@Serializable
internal data class AccountRowWire(
    val name: String = "",
    val email: String = "",
    val organization: String = "",
    @SerialName("display_name") val displayName: String = "",
    val title: String = "",
    val subscription: String = "",
    val plan: String = "",
    val current: Boolean = false,
    val expired: Boolean = false,
)

@Serializable
internal data class RelayRowWire(
    val name: String = "",
    val baseUrl: String = "",
    val model: String = "",
    val hasKey: Boolean = false,
    val keyEditable: Boolean = false,
    val current: Boolean = false,
)

@Serializable
internal data class AccountsWire(
    val loaded: Boolean = false,
    val accounts: List<AccountRowWire>? = null,
    @SerialName("current_account") val currentAccount: AccountRowWire? = null,
    val blocker: String = "",
    val relays: List<RelayRowWire>? = null,
    val working: String = "",
    val problem: String = "",
    val login: AccountLoginWire? = null,
    /** 刚结束的那次登录记下的新号名（贴码完成或登录命令自己完成）；没有时为空。 */
    @SerialName("login_saved") val loginSaved: String = "",
    val relay: String = "",
    val quota: QuotaViewWire? = null,
    val reading: Boolean = false,
)

@Serializable
internal data class PrefsWire(
    val dark: Boolean? = null,
    @SerialName("auto_load_remote_images") val autoLoadRemoteImages: Boolean = false,
    @SerialName("busy_send_mode") val busySendMode: String = "",
    @SerialName("wrap_lines") val wrapLines: Boolean = true,
)

@Serializable
internal data class ArchivedAutomationWire(
    val id: String = "",
    val name: String = "",
    val prompt: String = "",
    val backend: String = "",
    val harness: String = "",
    val enabled: Boolean = false,
    val archived: Boolean = true,
)

@Serializable
internal data class ArchivedAutomationsReplyWire(
    @SerialName("scheduled_tasks") val scheduledTasks: List<ArchivedAutomationWire>? = null,
    @SerialName("notify_rules") val notifyRules: List<ArchivedAutomationWire>? = null,
)

/** `prefs.set` 局部更新补丁；`dark` 用 [OptionalField] 区分未修改、显式 `null`（跟随系统）与 `true`/`false`。 */
@Serializable
internal data class PrefsPatchWire(
    val dark: OptionalField<Boolean?> = OptionalField.Absent,
    @SerialName("auto_load_remote_images") val autoLoadRemoteImages: Boolean? = null,
    @SerialName("busy_send_mode") val busySendMode: String? = null,
    @SerialName("wrap_lines") val wrapLines: Boolean? = null,
)

@Serializable
internal data class HarnessLocalWire(
    val compactWindows: List<Long>? = null,
    val idleChoices: List<Int>? = null,
    val autoTitle: Boolean = false,
    val cwd: String = "",
)

@Serializable
internal data class HarnessLocalSetParamsWire(
    val backend: String,
    val harness: String? = null,
    val autoTitle: Boolean? = null,
)

@Serializable
internal data class EffortConfigWire(
    val inlineValue: String = "",
    val inlineLevels: List<String>? = null,
    val inlineClearable: Boolean = false,
)

@Serializable internal data class ModelEffortWire(val model: String = "", val level: String = "")

@Serializable
internal data class AssistantEffortWire(
    val ready: Boolean = false,
    val levels: List<String>? = null,
)

@Serializable internal data class PermissionFieldPatchWire(val key: String, val value: String)

/** `harnesscfg.setdefaults` 的参数：一次只带一个改动字段，字段含义同 `hub/harnesscfg.DefaultsPatch`。 */
@Serializable
internal data class SetDefaultsParamsWire(
    val backend: String,
    val harness: String,
    val model: String? = null,
    val effort: ModelEffortWire? = null,
    val speed: String? = null,
    val permissionMode: String? = null,
    val permissionField: PermissionFieldPatchWire? = null,
    val toolPermission: String? = null,
    val compactWindow: Long? = null,
    val autoCompactLimit: Int? = null,
    val autoCompactScope: String? = null,
)

@Serializable internal data class AutoCompactChoiceWire(val percent: Int, val tokens: Long)

@Serializable
internal data class HarnessDefaultsWire(
    val model: String = "",
    val permissionMode: String = "",
    val efforts: List<ModelEffortWire?>? = null,
    val effort: String = "",
    val compactWindow: Long = 0L,
    val compactWindowMin: Long = 0L,
    val toolPermission: String = "",
    val autoCompactPercent: Int = 0,
    val autoCompactChoices: List<AutoCompactChoiceWire>? = null,
    val autoCompactTokenLimit: Long = 0L,
    val autoCompactTokenLimitScope: String = "",
    val permissionFields: Map<String, String>? = null,
    val speed: String = "",
)

@Serializable
internal data class DeviceDefaultsWire(
    val local: HarnessLocalWire = HarnessLocalWire(),
    val defaults: HarnessDefaultsWire? = null,
    val effort: EffortConfigWire? = null,
    val rev: Long = 0L,
)

@Serializable
internal data class ModelChoiceWire(
    val value: String = "",
    val label: String = "",
    val id: String = "",
    val idName: String = "",
    val older: Boolean = false,
    val effortLevels: List<String>? = null,
    val defaultEffort: String = "",
    val fixed: Boolean = false,
    val orchestrator: Boolean = false,
    val preset: String = "",
)

@Serializable
internal data class OrchestratorModelWire(
    val value: String = "",
    val label: String = "",
    val id: String = "",
    val effortLevels: List<String>? = null,
    val defaultEffort: String = "",
)

@Serializable
internal data class ModelChoicesWire(
    val source: String = "",
    val models: List<ModelChoiceWire>? = null,
    val agentModels: List<ModelChoiceWire>? = null,
    val orchestratorModels: List<OrchestratorModelWire>? = null,
    val speeds: List<ComposerChoiceWire>? = null,
    val effort: EffortConfigWire? = null,
    val rev: Long = 0L,
)
