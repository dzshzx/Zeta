package com.dzshzx.zeta.core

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

    /** 这一版 Android 认得的工具（有图标、有对应的配置页），按显示顺序；描述里别的工具忽略。 */
    val ALL: List<String> = listOf(CLAUDE, AGY, CODEX)

    private val descs: Map<String, HarnessDesc> by lazy {
        known(HarnessDesc.listOf(Json.parseToJsonElement(bundled())))
    }

    /** [list] 里认得的工具，按工具名；不认识的工具（比这一版新的核心加的）忽略。 */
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

    /**
     * 按工具规整存下来的权限模式与全部放行：没有「全部放行」的工具一律关掉；有全部放行、又不认 `bypassPermissions` 的工具（旧数据里会有）， 换成 `auto`
     * 并开启全部放行。
     */
    fun normalizePermission(
        harness: String,
        mode: String,
        allowAll: Boolean,
    ): Pair<String, Boolean> {
        val d = desc(harness)
        return when {
            !d.caps.allowAll -> mode to false
            mode == BYPASS && mode !in d.permissionModes -> AUTO to true
            else -> mode to allowAll
        }
    }

    /** 全部放行开着（[on]）、工具也有这一项时为真：没有全部放行的工具一律当关着。 */
    fun allowAll(harness: String, on: Boolean): Boolean = on && desc(harness).caps.allowAll

    private fun bundled(): String =
        Harnesses::class.java.classLoader?.getResourceAsStream(RESOURCE)?.use {
            it.readBytes().decodeToString()
        } ?: error("包里没有工具描述 $RESOURCE（app/build.gradle.kts 的 catalogResources 放进去）")

    private const val RESOURCE = "harnesses.json"
    private const val BYPASS = "bypassPermissions"
    private const val AUTO = "auto"
}

/** 表里的一个选项：[value] 是写进配置的值；叫法 [label] 按界面语言说（[labelCode] 是核心文字表的键，没有或不认识时用 [text]）。 */
data class HarnessOption(val value: String, val text: String, val labelCode: String = "") {
    val label: String
        get() = coreSaid(labelCode, null, text)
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
    val contextWindow: Boolean = false,
    val autoMemory: Boolean = false,
    val ruleFiles: Boolean = false,
    val skillToggle: Boolean = false,
    val toolPermission: Boolean = false,
    val autoTitle: Boolean = false,
    /** Subagent 编辑页能设思考强度 */
    val subagentEffort: Boolean = false,
    /** 思考强度怎么分档：[EFFORT_FIXED]、[EFFORT_PER_MODEL]，空串是不能设 */
    val effort: String = "",
    val effortLevels: List<String> = emptyList(),
    /** 这种工具另有的配置页（`PAGE_*`） */
    val pages: List<String> = emptyList(),
) {
    val effortPerModel: Boolean
        get() = effort == EFFORT_PER_MODEL

    companion object {
        const val EFFORT_FIXED = "fixed"
        const val EFFORT_PER_MODEL = "per_model"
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
    val caps: HarnessCaps = HarnessCaps(),
    /** 对话能用的权限模式，按菜单里的先后 */
    val permissionModes: List<String> = emptyList(),
    /** 没设时的默认模式 */
    val defaultMode: String = "",
    /** 默认工具放行的几档（只有 [HarnessCaps.toolPermission] 的工具有） */
    val toolPermissions: List<String> = emptyList(),
    /** Subagent 定义里模型的选项，按菜单里的先后（值为空是不写，`inherit` 是跟随主对话） */
    val subagentModels: List<HarnessOption> = emptyList(),
    /** 给 Subagent 的工具起叫法用的表 */
    val tools: List<HarnessTool> = emptyList(),
) {
    /** 授权码里带着 state（用 # 隔开），没有 # 的是没复制全 */
    val loginCodeHasState: Boolean
        get() = login == LOGIN_CODE_WITH_STATE

    /** 能粘贴授权后跳转到的网址 */
    val loginTakesUrl: Boolean
        get() = login == LOGIN_CODE_OR_URL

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
            val name = o.str("name")?.takeIf { it.isNotBlank() } ?: return null
            val names = o.obj("names") ?: EMPTY
            val files = o.obj("files") ?: EMPTY
            val relay = o.obj("relay") ?: EMPTY
            val title = names.nonBlank("title") ?: name
            return HarnessDesc(
                name = name,
                title = title,
                short = names.nonBlank("short") ?: title,
                cli = names.nonBlank("cli") ?: title,
                command = names.nonBlank("command") ?: name,
                site = names.str("site").orEmpty(),
                provider = names.str("provider").orEmpty(),
                instructionsFile = files.str("instructions").orEmpty(),
                instructionsAltFile = files.str("instructions_alt").orEmpty(),
                globalRulesFile = files.str("global_rules").orEmpty(),
                rulesDir = files.str("rules_dir").orEmpty(),
                memoryIndexFile = files.str("memory_index").orEmpty(),
                configDir = files.str("config_dir").orEmpty(),
                agentsDir = files.str("agents").orEmpty(),
                skillsDir = files.str("skills").orEmpty(),
                readonlySkillDirs = files.strings("readonly_skills"),
                hooksFile = files.str("hooks").orEmpty(),
                projectHooksFile = files.str("project_hooks").orEmpty(),
                sidecarsFile = files.str("sidecars").orEmpty(),
                login = o.str("login").orEmpty(),
                relayProtocol = relay.str("protocol").orEmpty(),
                relayKeyHint = relay.str("key_hint").orEmpty(),
                relayUrlOptional = relay.bool("url_optional") == true,
                ruleExample = o.str("rule_example").orEmpty(),
                caps = capsOf(o.obj("caps") ?: EMPTY),
                permissionModes = o.strings("permission_modes"),
                defaultMode = o.str("default_mode").orEmpty(),
                toolPermissions = o.strings("tool_permissions"),
                subagentModels =
                    o.objects("subagent_models").mapNotNull { m ->
                        m.str("value")?.let {
                            HarnessOption(it, m.str("label") ?: it, m.str("label_code").orEmpty())
                        }
                    },
                tools =
                    o.objects("tools").mapNotNull { t ->
                        t.str("name")?.let {
                            HarnessTool(
                                it,
                                t.str("label") ?: it,
                                t.bool("common") == true,
                                t.str("label_code").orEmpty(),
                            )
                        }
                    },
            )
        }

        private fun capsOf(c: JsonObject) =
            HarnessCaps(
                mcpPanel = c.bool("mcp_panel") == true,
                sandbox = c.bool("sandbox") == true,
                allowAll = c.bool("allow_all") == true,
                autoCompact = c.bool("auto_compact") == true,
                contextWindow = c.bool("context_window") == true,
                autoMemory = c.bool("auto_memory") == true,
                ruleFiles = c.bool("rule_files") == true,
                skillToggle = c.bool("skill_toggle") == true,
                toolPermission = c.bool("tool_permission") == true,
                autoTitle = c.bool("auto_title") == true,
                subagentEffort = c.bool("subagent_effort") == true,
                effort = c.str("effort").orEmpty(),
                effortLevels = c.strings("effort_levels"),
                pages = c.strings("pages"),
            )

        private val EMPTY = JsonObject(emptyMap())

        /** 叫法：没给或是空白时为 null，按缺省回退。 */
        private fun JsonObject.nonBlank(key: String): String? = str(key)?.ifBlank { null }
    }
}
