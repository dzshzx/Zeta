package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PhoneToolDefinitionWire
import com.dzshzx.zeta.phone.tools.PhoneTool
import com.dzshzx.zeta.phone.tools.PhoneToolGroups
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

internal object PhoneToolCatalog {
    val tools: List<PhoneTool>
        get() = ScreenToolDefs.tools + PhoneToolGroups.all.flatMap { it.tools }

    val definitions: List<JsonElement>
        get() = tools.map { it.definition }

    val wireDefinitions: List<PhoneToolDefinitionWire> by lazy {
        definitions.map {
            HubWireJson.decode(PhoneToolDefinitionWire.serializer(), it, "phone_tool")
        }
    }

    /** 全部手机工具的名字和中文名字（设置里的工具权限页用）。 */
    val labels: List<Pair<String, String>>
        get() = tools.map { it.name to it.label }

    /** 这一步做了什么，一句中文（「点按「搜索」」「打开 Wi-Fi」）。[scene] 是胶囊才知道的现场，有它时说得更具体； 聊天里没有，传 null。不认识的名字返回 null。 */
    fun title(name: String, input: JsonObject, scene: CallScene? = null): String? =
        ScreenToolDefs.title(name, input, scene) ?: PhoneToolGroups.find(name)?.title(name, input)

    /** 拼接恒定静态设备画像（按 U3：不裁剪工具段落、不含动态词，护住 KV Cache）。 */
    fun instructionsFor(profile: PhoneDeviceProfile?): String =
        if (profile == null) INSTRUCTIONS else INSTRUCTIONS + "\n" + profile.toInstructionLine()

    /** MCP initialize 交给代理的说明：怎么用这一整套手机工具。 */
    const val INSTRUCTIONS =
        "These tools operate the user's Android phone. This conversation itself runs on a different computer. " +
            "Use `screen` to read what is on the display: it lists the visible controls by index (`node`), plus a `coordinate_contract`. " +
            "Prefer acting on a control by its index (`node`), which stays valid until the next observation; " +
            "when you already know a control's text or resource id, `match` / `id` find it on the live screen without calling `screen` first; " +
            "use coordinates (`x`/`y` or `tap` box `x1,y1,x2,y2`) only when the control is not listed. " +
            "When passing coordinates (`tap`, `long_press`, `swipe`), `coordinate_space` defaults to `image_px` matching the latest `image_size=WxH` header, " +
            "or you may specify `normalized` (0-1000 across the full display) or `screen`; `node`/`match`/`id` omit `coordinate_space`. " +
            "Every action returns a fresh list of controls, so you rarely need to call `screen` again after acting. " +
            "Use `scroll` to page through lists: it reports whether the content actually moved and whether the end was reached. " +
            "Use `wait` after something slow (loading, a new page, an app starting) instead of polling with `screen`. " +
            "Apps you open with `open_app` run on a hidden background screen by default, so the user can keep using their phone meanwhile " +
            "(they can watch it live in Zeta); `open_app` also opens links, deep links and settings pages (`uri`, `action`). " +
            "Every tool acts on the current screen, which is the one you last opened an app on; " +
            "each observation starts by naming it. If a background display disconnects, stale observations are immediately invalidated and tools return DISPLAY_UNAVAILABLE (never falling back to the main screen): re-open with `open_app` or explicitly switch with `screen(display: \"main\")`. " +
            "The background screen has no home screen or status bar: switch apps with `open_app`, go back with `press_key` back. " +
            "Call `show_to_user` to move the app from the background screen to the main screen when the user must act themselves " +
            "(payment, password, captcha, a login or permission prompt meant for them) or when they want to see the result in that app; after it you are on the main screen. " +
            "Call `release_gui` when you finish UI operations to hide the floating capsule and sleep (or close) the background screen. " +
            "Use `display: main` with `open_app` only when the user wants it done in front of them. " +
            "Use `observe_mode: fast_vision` (compact screenshot) when the control list is not enough (images, games, canvas-drawn pages); prefer `tree` for native UI. " +
            "Many system apps can do things themselves when asked: check `app_tools` before driving a system app's screen. " +
            "`shell` runs a command as root on the phone, not on the host computer where your shell tool runs: " +
            "use it for pm, am, cmd, settings, dumpsys, getprop, logcat and the like. " +
            "If something needs the user's own hands, bring it to them with `show_to_user` and tell them what to do."
}

/**
 * 胶囊比聊天多知道的现场：当前操作的是不是后台屏幕（[onAgentDisplay]），后台屏幕上最近打开的应用（[agentDisplayApp]），
 * 控件编号对应的控件（[control]，这次调用要用的那批编号）。
 */
internal class CallScene(
    val onAgentDisplay: Boolean,
    val agentDisplayApp: String?,
    val control: (Int) -> SceneControl?,
)

/** 编号对应的控件：上面的字（[label]，密码框没有）、是不是密码框。 */
internal class SceneControl(val label: String?, val password: Boolean)
