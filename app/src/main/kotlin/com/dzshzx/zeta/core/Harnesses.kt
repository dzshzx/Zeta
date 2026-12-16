package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.wire.HarnessCapsWire
import com.dzshzx.zeta.core.hub.wire.HarnessInfoWire
import com.dzshzx.zeta.core.hub.wire.HarnessOptionWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.i18n.coreSaid
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/**
 * 对话背后的命令行工具。工具名（[CLAUDE]、[AGY]）只当标识用：参数、存取用的键、图标；叫法、能力和各页用的表都查核心的工具描述（[desc]），
 * 不按名字分支。描述是核心编进来的那份（helper/harnessdef/harnesses.json，构建时打进包里），不起 zeta-hub 时也同步读得到：
 * 定时任务、通知触发在应用一起来就要按能力规整存着的设置。
 */
object Harnesses {
    const val CLAUDE = "claude"
    const val AGY = "agy"
    const val CODEX = "codex"

    /** 没说是哪种工具、名字认不出时用的（同核心 `harnessdef.Default`）：协议里没写工具的旧数据都是它的。 */
    const val DEFAULT = CLAUDE

    /** 这一版 Android 认得的工具（有图标、有对应的配置页），先后同核心 `harnessdef.All`（[defaultFor] 照它挑）；描述里别的工具忽略。 */
    val ALL: List<String> = listOf(CLAUDE, AGY, CODEX)

    /** 界面上列工具的先后：照打包的描述（核心 `harnessdef.Infos` 按界面名排好的），同中枢给桌面版的。 */
    val DISPLAY: List<String> by lazy { descs.keys.toList() }

    private val descs: Map<String, HarnessDesc> by lazy {
        known(HarnessDesc.listOf(Json.parseToJsonElement(bundled())))
    }

    /** [list] 里认得的工具，按工具名，先后照 [list]；不认识的工具（比这一版新的核心加的）忽略。 */
    internal fun known(list: List<HarnessDesc>): Map<String, HarnessDesc> =
        list.filter { it.name in ALL }.associateBy { it.name }

    fun normalize(value: String?): String = value?.takeIf { it in ALL } ?: DEFAULT

    /**
     * 一台设备上装了 [installed] 这几种工具时新对话默认该换成哪种：默认工具没装、装了别的时是装了的第一种（按 [ALL] 的先后）；默认工具装了或一种都没装时为
     * null，不用换。规矩同中枢加远程设备时按探测结果定的（hub/host 的 `Found.DefaultHarness`）。
     */
    fun defaultFor(installed: Collection<String>): String? =
        if (DEFAULT in installed) null else ALL.firstOrNull { it in installed }

    /** 工具 [harness] 的描述；描述里没有这种工具时是只有工具名的空描述（叫法是工具名、能力全无、表为空）。 */
    fun desc(harness: String?): HarnessDesc =
        normalize(harness).let { descs[it] ?: HarnessDesc(it) }

    fun title(harness: String): String = desc(harness).title

    fun shortTitle(harness: String): String = desc(harness).short

    fun cliName(harness: String): String = desc(harness).cli

    /** 查权限模式 [mode] 的本地化显示名：优先查 [harness] 自己的模式表，找不到时跨工具按值查，仍找不到返回原值。 */
    fun permissionModeLabel(mode: String, harness: String? = null): String =
        harness?.let { desc(it).permissionModeOption(mode)?.label }
            ?: ALL.firstNotNullOfOrNull { desc(it).permissionModeOption(mode)?.label }
            ?: mode

    fun permissionModeRisk(mode: String?, harness: String? = null): String {
        if (mode.isNullOrEmpty()) return ""
        return harness?.let { desc(it).permissionModeRisk(mode).ifEmpty { null } }
            ?: ALL.firstNotNullOfOrNull { desc(it).permissionModeRisk(mode).ifEmpty { null } }
            ?: ""
    }

    /**
     * 按工具能力与风险等级规整存下来的权限模式与全部放行：
     * - 没有「全部放行」的工具一律关掉 [allowAll]；
     * - [mode] 已在目标工具的模式表中时直接保留，是它认得的旧名字（[HarnessDesc.modeAliases]）时换成现用的；
     * - 否则按原模式的风险等级映射（原工具的旧名字先换成现用的）：目标工具有全部放行且原模式是 danger 时拆成 auto + allowAll=true；
     *   其他已识别风险映射到目标工具同风险档位，没有那一档的取它的自动档，不悄悄放宽；无法识别的非法模式原样保留供校验报错。
     */
    fun normalizePermission(
        harness: String,
        mode: String,
        allowAll: Boolean,
    ): Pair<String, Boolean> {
        val d = desc(harness)
        val effectiveAllowAll = allowAll && d.caps.allowAll
        if (d.permissionModeOption(mode) != null) return mode to effectiveAllowAll
        d.modeAliases[mode]?.let {
            return it to effectiveAllowAll
        }
        val risk =
            permissionModeRisk(mode)
                .ifEmpty {
                    permissionModeRisk(ALL.firstNotNullOfOrNull { desc(it).modeAliases[mode] })
                }
                .ifEmpty {
                    return mode to effectiveAllowAll
                }
        if (d.caps.allowAll && risk == HarnessOption.RISK_DANGER) return d.autoModeOr(mode) to true
        return (d.modeForRisk(risk) ?: d.autoModeOr(mode)) to effectiveAllowAll
    }

    /** 全部放行开着（[on]）、工具也有这一项时为真：没有全部放行的工具一律当关着。 */
    fun allowAll(harness: String, on: Boolean): Boolean = on && desc(harness).caps.allowAll

    private fun bundled(): String =
        Harnesses::class.java.classLoader?.getResourceAsStream(RESOURCE)?.use {
            it.readBytes().decodeToString()
        } ?: error("包里没有工具描述 $RESOURCE（app/build.gradle.kts 的 catalogResources 放进去）")

    private const val RESOURCE = "harnesses.json"
}

/**
 * 表里的一个选项：[value] 是写进配置的值；叫法 [label] 与说明 [description] 按界面语言说（对应核心文字表的键，没有或不认识时用附带原文）； 权限模式选项另带
 * [risk]（[RISK_SAFE]..[RISK_DANGER]）驱动图标、着色与风险提示。
 */
data class HarnessOption(
    val value: String,
    val text: String,
    val labelCode: String = "",
    val descriptionText: String = "",
    val descriptionCode: String = "",
    val risk: String = "",
) {
    val label: String
        get() = coreSaid(labelCode, null, text)

    val description: String
        get() = coreSaid(descriptionCode, null, descriptionText)

    companion object {
        const val RISK_SAFE = "safe"
        const val RISK_PLAN = "plan"
        const val RISK_EDITS = "edits"
        const val RISK_AUTO = "auto"
        const val RISK_DANGER = "danger"
    }
}

/**
 * 一项有几个固定选项的设置：[key] 是配置里的键，叫法规矩同 [HarnessOption]。[custom] 是配置里写成选项之外的结构时报的值和叫法，只显示、不能选；没有这种写法的为
 * null。
 */
data class HarnessField(
    val key: String,
    val text: String,
    val labelCode: String,
    val options: List<HarnessOption>,
    val custom: HarnessOption? = null,
) {
    val label: String
        get() = coreSaid(labelCode, null, text)

    /** 选项之外的值 [value] 怎么显示：认得的写法用它的叫法，别的照原文。 */
    fun unlistedLabel(value: String): String = custom?.takeIf { it.value == value }?.label ?: value
}

/** 一个工具调用名（Read、run_command）的叫法，规矩同 [HarnessOption]；[common] 的是 Subagent 编辑页上逐个勾选的常用工具。 */
data class HarnessTool(
    val name: String,
    val text: String,
    val common: Boolean,
    val labelCode: String = "",
) {
    val label: String
        get() = coreSaid(labelCode, null, text)
}

/** 工具能做的事（核心的 `sessionproto.HarnessCaps`）。描述里没有的、认不出的都按没有。 */
data class HarnessCaps(
    val mcpPanel: Boolean = false,
    val sandbox: Boolean = false,
    val allowAll: Boolean = false,
    val autoCompact: Boolean = false,
    val autoCompactLimit: Boolean = false,
    val contextWindow: Boolean = false,
    val autoMemory: Boolean = false,
    val ruleFiles: Boolean = false,
    val skillToggle: Boolean = false,
    val dollarSkillTrigger: Boolean = false,
    val toolPermission: Boolean = false,
    val permissionRules: Boolean = false,
    val permissionExtras: Boolean = false,
    val autoTitle: Boolean = false,
    /** Subagent 编辑页能设思考强度 */
    val subagentEffort: Boolean = false,
    val subagentDeviceModels: Boolean = false,
    val subagentTools: Boolean = false,
    /** 思考强度怎么分档：[EFFORT_FIXED]、[EFFORT_PER_MODEL]，空串是不能设 */
    val effort: String = "",
    val effortLevels: List<String> = emptyList(),
    /** [EFFORT_PER_MODEL] 工具的默认思考强度独立于默认模型存储（如 Codex），未声明档位时允许回退而不视作不支持 */
    val effortStandalone: Boolean = false,
    /** 钩子启停方式：[HOOK_TOGGLE_PER_ENTRY]、[HOOK_TOGGLE_GLOBAL]，空串是无钩子页 */
    val hookToggle: String = "",
    /** 这种工具另有的配置页（`PAGE_*`） */
    val pages: List<String> = emptyList(),
) {
    val effortPerModel: Boolean
        get() = effort == EFFORT_PER_MODEL

    companion object {
        const val EFFORT_FIXED = "fixed"
        const val EFFORT_PER_MODEL = "per_model"
        const val HOOK_TOGGLE_PER_ENTRY = "per_entry"
        const val HOOK_TOGGLE_GLOBAL = "global"
        const val PAGE_AGY_SETTINGS = "agy_settings"
        const val PAGE_AGY_PLUGINS = "agy_plugins"
        const val PAGE_AGY_HOOKS = "agy_hooks"
        const val PAGE_AGY_SIDECARS = "agy_sidecars"
    }
}

/**
 * 核心下发的一种工具的描述（`sessionproto.HarnessInfo`，协议见 docs/core.md「工具描述」）。[name] 以外都有缺省值：比 Android
 * 旧的核心少给的项按缺省处理， 多给的字段忽略。
 */
data class HarnessDesc(
    val name: String,
    /** 界面上的名字（Claude Code、Antigravity） */
    val title: String = name,
    /** 位置紧时的短名（Claude、Antigravity） */
    val short: String = title,
    /** 说命令行工具本身时的名字（Claude Code、Antigravity CLI） */
    val cli: String = title,
    /** 终端里的命令（claude、agy） */
    val command: String = name,
    /** 账号的网站（claude.ai）：账号同步来的 Skill、账号的 MCP 连接器在那里管；没有时为空 */
    val site: String = "",
    /** 登录用的账号是哪家的（Google）；没有时为空 */
    val provider: String = "",
    /** 项目指令文件名（CLAUDE.md、AGENTS.md）；也认的另一个名字（GEMINI.md），没有时为空 */
    val instructionsFile: String = "",
    val instructionsAltFile: String = "",
    /** 所有项目通用的用户级指令或规则文件（~ 开头） */
    val globalRulesFile: String = "",
    /** 工作区里放规则文件的目录（相对工作区），没有时为空 */
    val rulesDir: String = "",
    /** 自动记忆的索引文件名（MEMORY.md），没有自动记忆时为空 */
    val memoryIndexFile: String = "",
    /** 配置目录、Subagent 目录、Skill 目录（~ 开头） */
    val configDir: String = "",
    val agentsDir: String = "",
    val skillsDir: String = "",
    /** Skill 目录之外也加载、Zeta 只读的 Skill 目录 */
    val readonlySkillDirs: List<String> = emptyList(),
    /** 钩子页的用户级、项目级钩子文件，Sidecars 页的配置文件；没有这些页时为空 */
    val hooksFile: String = "",
    val projectHooksFile: String = "",
    val sidecarsFile: String = "",
    /** 登录时粘贴的东西的格式：[LOGIN_CODE_WITH_STATE]、[LOGIN_CODE_OR_URL] */
    val login: String = "",
    /** 中转要讲的接口（Anthropic Messages、Gemini API）、密钥输入框的占位、地址能不能不填 */
    val relayProtocol: String = "",
    val relayKeyHint: String = "",
    val relayUrlOptional: Boolean = false,
    /** 工具权限规则的写法举例 */
    val ruleExample: String = "",
    /** 终端里保存默认思考强度的命令（如 `/effort`），没有时为空 */
    val effortCommand: String = "",
    val caps: HarnessCaps = HarnessCaps(),
    /** 结构化权限模式选项（含本地化叫法、说明与风险等级） */
    val permissionModeOptions: List<HarnessOption> = emptyList(),
    /** 没设时的默认模式 */
    val defaultMode: String = "",
    /** 还认的别的模式名（旧版本的、别的工具的）现在算哪种 */
    val modeAliases: Map<String, String> = emptyMap(),
    /** 结构化默认工具放行选项（含本地化叫法） */
    val toolPermissionOptions: List<HarnessOption> = emptyList(),
    /** Antigravity 产物审查策略选项 */
    val artifactReviewPolicies: List<HarnessOption> = emptyList(),
    /** 自动压缩计数范围的非空选项（只有 [HarnessCaps.autoCompactLimit] 的工具有） */
    val autoCompactLimitScopes: List<HarnessOption> = emptyList(),
    /** 设置页上逐项选的权限设置，有它时代替默认权限模式那一行 */
    val permissionFields: List<HarnessField> = emptyList(),
    /** Subagent 定义里模型的选项，按菜单里的先后（值为空是不写，`inherit` 是跟随主对话） */
    val subagentModels: List<HarnessOption> = emptyList(),
    /** 给 Subagent 的工具起叫法用的表 */
    val tools: List<HarnessTool> = emptyList(),
    /** 钩子页可选的事件列表 */
    val hookEvents: List<String> = emptyList(),
    /** 工具级的思考强度菜单：还不知道是哪个模型、或模型没声明档位时列的几档（核心按工具算好下发，同 `HarnessInfo.EffortMenu`） */
    val effortMenu: List<String> = emptyList(),
) {
    /** 授权码里带着 state（用 # 隔开），没有 # 的是没复制全 */
    val loginCodeHasState: Boolean
        get() = login == LOGIN_CODE_WITH_STATE

    /** 能粘贴授权后跳转到的网址 */
    val loginTakesUrl: Boolean
        get() = login == LOGIN_CODE_OR_URL

    val permissionModes: List<String> = permissionModeOptions.map { it.value }

    fun permissionModeOption(value: String?): HarnessOption? = value?.let { v ->
        permissionModeOptions.firstOrNull { it.value == v }
            ?: permissionPicks(v)?.let { picks ->
                val picked = permissionFields.mapNotNull { f ->
                    f.options.firstOrNull { it.value == picks[f.key] }
                }
                HarnessOption(
                    v,
                    picked.joinToString(" · ") { it.label },
                    risk =
                        picked.lastOrNull { it.risk.isNotEmpty() }?.risk ?: HarnessOption.RISK_AUTO,
                )
            }
    }

    /** 认出逐项选的权限（写成「键=值,键=值」）好显示和校验；不是这种写法时为 null。对话里怎么选由中枢算（`composer.permission`）。 */
    private fun permissionPicks(mode: String): Map<String, String>? {
        val pairs = mode.split(",").map { it.substringBefore("=") to it.substringAfter("=", "") }
        val known = pairs.all { (key, value) ->
            permissionFields.any { f -> f.key == key && f.options.any { it.value == value } }
        }
        return if (known) pairs.toMap() else null
    }

    fun permissionModeLabel(value: String): String = permissionModeOption(value)?.label ?: value

    fun permissionModeRisk(value: String?): String = permissionModeOption(value)?.risk.orEmpty()

    /** 风险等级是 [risk] 的那一档。自动放行先看 `auto` 这个名字换成什么：Codex 的「照设置」也标成自动放行，但设置里可能是从不询问加完全访问。 */
    fun modeForRisk(risk: String): String? =
        modeAliases[risk].takeIf { risk == HarnessOption.RISK_AUTO }
            ?: permissionModeOptions.firstOrNull { it.risk == risk }?.value

    /** 自动放行的那档；没有时是工具的默认，描述缺失时是 [fallback]。 */
    fun autoModeOr(fallback: String): String =
        modeForRisk(HarnessOption.RISK_AUTO) ?: defaultMode.ifEmpty { fallback }

    val commonTools: List<HarnessTool>
        get() = tools.filter { it.common }

    /** 模型 [value] 在 Subagent 模型菜单里的叫法（不分大小写），没有时是值本身。 */
    fun subagentModelLabel(value: String): String =
        subagentModels.firstOrNull { it.value.equals(value, ignoreCase = true) }?.label ?: value

    companion object {
        const val LOGIN_CODE_WITH_STATE = "code_with_state"
        const val LOGIN_CODE_OR_URL = "code_or_url"

        /** `{harnesses: [...]}`（同核心 `system.harnesses` 的结果）里的描述；不成样子的项跳过。 */
        fun listOf(result: JsonElement?): List<HarnessDesc> =
            ((result as? JsonObject)?.get("harnesses") as? JsonArray)
                ?.mapNotNull { (it as? JsonObject)?.let(::of) }
                .orEmpty()

        /** 一项描述；没有 `name` 时为 null。认不出的字段忽略，缺的按缺省。 */
        fun of(o: JsonObject): HarnessDesc? {
            val wire =
                runCatching { HubWireJson.decode(HarnessInfoWire.serializer(), o, "harness") }
                    .getOrNull() ?: return null
            return fromWire(wire)
        }

        internal fun fromWire(wire: HarnessInfoWire): HarnessDesc? {
            val name = wire.name.takeIf { it.isNotBlank() } ?: return null
            val names = wire.names
            val files = wire.files
            val relay = wire.relay
            val title = names?.title?.ifBlank { null } ?: name
            return HarnessDesc(
                name = name,
                title = title,
                short = names?.short?.ifBlank { null } ?: title,
                cli = names?.cli?.ifBlank { null } ?: title,
                command = names?.command?.ifBlank { null } ?: name,
                site = names?.site.orEmpty(),
                provider = names?.provider.orEmpty(),
                instructionsFile = files?.instructions.orEmpty(),
                instructionsAltFile = files?.instructionsAlt.orEmpty(),
                globalRulesFile = files?.globalRules.orEmpty(),
                rulesDir = files?.rulesDir.orEmpty(),
                memoryIndexFile = files?.memoryIndex.orEmpty(),
                configDir = files?.configDir.orEmpty(),
                agentsDir = files?.agents.orEmpty(),
                skillsDir = files?.skills.orEmpty(),
                readonlySkillDirs = files?.readonlySkills.orEmpty(),
                hooksFile = files?.hooks.orEmpty(),
                projectHooksFile = files?.projectHooks.orEmpty(),
                sidecarsFile = files?.sidecars.orEmpty(),
                login = wire.login,
                relayProtocol = relay?.protocol.orEmpty(),
                relayKeyHint = relay?.keyHint.orEmpty(),
                relayUrlOptional = relay?.urlOptional == true,
                ruleExample = wire.ruleExample,
                effortCommand = wire.effortCommand,
                caps = capsOf(wire.caps),
                permissionModeOptions = optionsOf(wire.permissionModeOptions),
                defaultMode = wire.defaultMode,
                modeAliases = wire.modeAliases.orEmpty(),
                toolPermissionOptions = optionsOf(wire.toolPermissionOptions),
                artifactReviewPolicies = optionsOf(wire.artifactReviewPolicies),
                autoCompactLimitScopes = optionsOf(wire.autoCompactLimitScopes),
                permissionFields =
                    wire.permissionFields.orEmpty().map {
                        HarnessField(
                            key = it.key,
                            text = it.label,
                            labelCode = it.labelCode,
                            options = optionsOf(it.options),
                            custom = optionsOf(listOfNotNull(it.custom)).firstOrNull(),
                        )
                    },
                subagentModels = optionsOf(wire.subagentModels),
                tools =
                    wire.tools.orEmpty().mapNotNull { t ->
                        t.name?.let { toolName ->
                            HarnessTool(
                                name = toolName,
                                text = t.label ?: toolName,
                                common = t.common,
                                labelCode = t.labelCode,
                            )
                        }
                    },
                hookEvents = wire.hookEvents.orEmpty(),
                effortMenu = wire.effortMenu.orEmpty(),
            )
        }

        private fun optionsOf(list: List<HarnessOptionWire>?): List<HarnessOption> =
            list.orEmpty().mapNotNull { m ->
                m.value?.let { value ->
                    HarnessOption(
                        value = value,
                        text = m.label ?: value,
                        labelCode = m.labelCode,
                        descriptionText = m.description,
                        descriptionCode = m.descriptionCode,
                        risk = m.risk,
                    )
                }
            }

        private fun capsOf(c: HarnessCapsWire?) =
            if (c == null) {
                HarnessCaps()
            } else {
                HarnessCaps(
                    mcpPanel = c.mcpPanel,
                    sandbox = c.sandbox,
                    allowAll = c.allowAll,
                    autoCompact = c.autoCompact,
                    autoCompactLimit = c.autoCompactLimit,
                    contextWindow = c.contextWindow,
                    autoMemory = c.autoMemory,
                    ruleFiles = c.ruleFiles,
                    skillToggle = c.skillToggle,
                    dollarSkillTrigger = c.dollarSkillTrigger,
                    toolPermission = c.toolPermission,
                    permissionRules = c.permissionRules,
                    permissionExtras = c.permissionExtras,
                    autoTitle = c.autoTitle,
                    subagentEffort = c.subagentEffort,
                    subagentDeviceModels = c.subagentDeviceModels,
                    subagentTools = c.subagentTools,
                    effort = c.effort,
                    effortLevels = c.effortLevels.orEmpty(),
                    effortStandalone = c.effortStandalone,
                    hookToggle = c.hookToggle,
                    pages = c.pages.orEmpty(),
                )
            }
    }
}
