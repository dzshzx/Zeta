package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
internal data class HarnessNamesWire(
    val title: String = "",
    val short: String = "",
    val cli: String = "",
    val command: String = "",
    val site: String = "",
    val provider: String = "",
)

@Serializable
internal data class HarnessFilesWire(
    val instructions: String = "",
    @SerialName("instructions_alt") val instructionsAlt: String = "",
    @SerialName("global_rules") val globalRules: String = "",
    @SerialName("rules_dir") val rulesDir: String = "",
    @SerialName("memory_index") val memoryIndex: String = "",
    @SerialName("config_dir") val configDir: String = "",
    val agents: String = "",
    val skills: String = "",
    @SerialName("readonly_skills") val readonlySkills: List<String>? = null,
    val hooks: String = "",
    @SerialName("project_hooks") val projectHooks: String = "",
    val sidecars: String = "",
)

@Serializable
internal data class HarnessRelayWire(
    val protocol: String = "",
    @SerialName("key_hint") val keyHint: String = "",
    @SerialName("url_optional") val urlOptional: Boolean = false,
)

@Serializable
internal data class HarnessCapsWire(
    @SerialName("mcp_panel") val mcpPanel: Boolean = false,
    val sandbox: Boolean = false,
    @SerialName("allow_all") val allowAll: Boolean = false,
    @SerialName("auto_compact") val autoCompact: Boolean = false,
    @SerialName("auto_compact_limit") val autoCompactLimit: Boolean = false,
    @SerialName("context_window") val contextWindow: Boolean = false,
    @SerialName("auto_memory") val autoMemory: Boolean = false,
    @SerialName("rule_files") val ruleFiles: Boolean = false,
    @SerialName("skill_toggle") val skillToggle: Boolean = false,
    @SerialName("dollar_skill_trigger") val dollarSkillTrigger: Boolean = false,
    @SerialName("tool_permission") val toolPermission: Boolean = false,
    @SerialName("permission_rules") val permissionRules: Boolean = false,
    @SerialName("permission_extras") val permissionExtras: Boolean = false,
    @SerialName("auto_title") val autoTitle: Boolean = false,
    @SerialName("subagent_effort") val subagentEffort: Boolean = false,
    @SerialName("subagent_device_models") val subagentDeviceModels: Boolean = false,
    @SerialName("subagent_tools") val subagentTools: Boolean = false,
    @SerialName("subagent_raw_model") val subagentRawModel: Boolean = false,
    val effort: String = "",
    @SerialName("effort_levels") val effortLevels: List<String>? = null,
    @SerialName("effort_standalone") val effortStandalone: Boolean = false,
    @SerialName("hook_toggle") val hookToggle: String = "",
    val pages: List<String>? = null,
)

@Serializable
internal data class HarnessOptionWire(
    val value: String? = null,
    val label: String? = null,
    @SerialName("label_code") val labelCode: String = "",
    val description: String = "",
    @SerialName("description_code") val descriptionCode: String = "",
    val risk: String = "",
)

@Serializable
internal data class HarnessFieldWire(
    val key: String = "",
    val label: String = "",
    @SerialName("label_code") val labelCode: String = "",
    val options: List<HarnessOptionWire>? = null,
    val custom: HarnessOptionWire? = null,
)

@Serializable
internal data class HarnessToolWire(
    val name: String? = null,
    val label: String? = null,
    @SerialName("label_code") val labelCode: String = "",
    val common: Boolean = false,
)

@Serializable
internal data class HarnessInfoWire(
    val name: String = "",
    val names: HarnessNamesWire? = null,
    val files: HarnessFilesWire? = null,
    val login: String = "",
    val relay: HarnessRelayWire? = null,
    @SerialName("rule_example") val ruleExample: String = "",
    @SerialName("effort_command") val effortCommand: String = "",
    val caps: HarnessCapsWire? = null,
    @SerialName("permission_mode_options")
    val permissionModeOptions: List<HarnessOptionWire>? = null,
    @SerialName("default_mode") val defaultMode: String = "",
    @SerialName("mode_aliases") val modeAliases: Map<String, String>? = null,
    @SerialName("tool_permission_options")
    val toolPermissionOptions: List<HarnessOptionWire>? = null,
    @SerialName("artifact_review_policies")
    val artifactReviewPolicies: List<HarnessOptionWire>? = null,
    @SerialName("auto_compact_limit_scopes")
    val autoCompactLimitScopes: List<HarnessOptionWire>? = null,
    @SerialName("permission_fields") val permissionFields: List<HarnessFieldWire>? = null,
    @SerialName("subagent_models") val subagentModels: List<HarnessOptionWire>? = null,
    val tools: List<HarnessToolWire>? = null,
    @SerialName("hook_events") val hookEvents: List<String>? = null,
    @SerialName("effort_menu") val effortMenu: List<String>? = null,
)

@Serializable
internal data class HarnessesReplyWire(
    val harnesses: List<HarnessInfoWire>? = null,
)
