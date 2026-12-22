package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.graphics.vector.ImageVector
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.symbol.Add
import top.yukonga.miuix.kmp.icon.symbol.Ai
import top.yukonga.miuix.kmp.icon.symbol.ArrowDown
import top.yukonga.miuix.kmp.icon.symbol.Camera1
import top.yukonga.miuix.kmp.icon.symbol.ChevronBackward
import top.yukonga.miuix.kmp.icon.symbol.ChevronForward
import top.yukonga.miuix.kmp.icon.symbol.Clear
import top.yukonga.miuix.kmp.icon.symbol.Close1
import top.yukonga.miuix.kmp.icon.symbol.Community
import top.yukonga.miuix.kmp.icon.symbol.Compress
import top.yukonga.miuix.kmp.icon.symbol.Copy
import top.yukonga.miuix.kmp.icon.symbol.Delete
import top.yukonga.miuix.kmp.icon.symbol.DisplayBrightness
import top.yukonga.miuix.kmp.icon.symbol.Download
import top.yukonga.miuix.kmp.icon.symbol.Edit
import top.yukonga.miuix.kmp.icon.symbol.Error1
import top.yukonga.miuix.kmp.icon.symbol.Error2
import top.yukonga.miuix.kmp.icon.symbol.ExpandLess
import top.yukonga.miuix.kmp.icon.symbol.ExpandMore1
import top.yukonga.miuix.kmp.icon.symbol.Favorites
import top.yukonga.miuix.kmp.icon.symbol.File
import top.yukonga.miuix.kmp.icon.symbol.Folder
import top.yukonga.miuix.kmp.icon.symbol.Forward
import top.yukonga.miuix.kmp.icon.symbol.GeneratePdf
import top.yukonga.miuix.kmp.icon.symbol.GridView
import top.yukonga.miuix.kmp.icon.symbol.Hide
import top.yukonga.miuix.kmp.icon.symbol.Image
import top.yukonga.miuix.kmp.icon.symbol.Info
import top.yukonga.miuix.kmp.icon.symbol.Keyboard
import top.yukonga.miuix.kmp.icon.symbol.Layers
import top.yukonga.miuix.kmp.icon.symbol.Link
import top.yukonga.miuix.kmp.icon.symbol.Lock
import top.yukonga.miuix.kmp.icon.symbol.Mic
import top.yukonga.miuix.kmp.icon.symbol.MindMap
import top.yukonga.miuix.kmp.icon.symbol.More
import top.yukonga.miuix.kmp.icon.symbol.MultiSelect
import top.yukonga.miuix.kmp.icon.symbol.Music1
import top.yukonga.miuix.kmp.icon.symbol.NewMessage
import top.yukonga.miuix.kmp.icon.symbol.Notes
import top.yukonga.miuix.kmp.icon.symbol.Ok
import top.yukonga.miuix.kmp.icon.symbol.Pause
import top.yukonga.miuix.kmp.icon.symbol.Phone
import top.yukonga.miuix.kmp.icon.symbol.Pin
import top.yukonga.miuix.kmp.icon.symbol.Play
import top.yukonga.miuix.kmp.icon.symbol.Ppt
import top.yukonga.miuix.kmp.icon.symbol.Refresh
import top.yukonga.miuix.kmp.icon.symbol.Rename
import top.yukonga.miuix.kmp.icon.symbol.Repair1
import top.yukonga.miuix.kmp.icon.symbol.ReplyAll
import top.yukonga.miuix.kmp.icon.symbol.Search
import top.yukonga.miuix.kmp.icon.symbol.SelectAll
import top.yukonga.miuix.kmp.icon.symbol.Settings
import top.yukonga.miuix.kmp.icon.symbol.Share
import top.yukonga.miuix.kmp.icon.symbol.Show
import top.yukonga.miuix.kmp.icon.symbol.Sidebar
import top.yukonga.miuix.kmp.icon.symbol.Stopwatch
import top.yukonga.miuix.kmp.icon.symbol.Tasks
import top.yukonga.miuix.kmp.icon.symbol.Theme
import top.yukonga.miuix.kmp.icon.symbol.Translate
import top.yukonga.miuix.kmp.icon.symbol.Tune
import top.yukonga.miuix.kmp.icon.symbol.Unpin
import top.yukonga.miuix.kmp.icon.symbol.Update
import top.yukonga.miuix.kmp.icon.symbol.Video
import top.yukonga.miuix.kmp.icon.symbol.VolumeUp
import top.yukonga.miuix.kmp.symbol.VariableSymbol
import top.yukonga.miuix.kmp.symbol.toImageVector

/**
 * Zeta 用到的 Miuix 符号图标（`miuix-icons-symbol`），都转成默认字重、24dp 的 [ImageVector] 并缓存。
 *
 * `toImageVector()` 每次调用都重新解码路径、新建一个 [ImageVector]，所以不在界面代码里直接调，统一从这里取；要用新图标就加在这里。 菜单项、玻璃按钮和
 * `ToolLook` 都收 [ImageVector]，这里也就不改成 `VariableSymbol` 或 `Painter`。这些图标的视口是 1330×1330，和自绘图标的 24×24
 * 网格不同，所以不放进 `ZetaIcons`。
 */
object MiuixSymbolIcons {
    val Add by symbol { MiuixIcons.Symbol.Add }
    val Ai by symbol { MiuixIcons.Symbol.Ai }
    val ArrowDown by symbol { MiuixIcons.Symbol.ArrowDown }
    val Camera1 by symbol { MiuixIcons.Symbol.Camera1 }
    val ChevronBackward by symbol { MiuixIcons.Symbol.ChevronBackward }
    val ChevronForward by symbol { MiuixIcons.Symbol.ChevronForward }
    val Clear by symbol { MiuixIcons.Symbol.Clear }
    val Close1 by symbol { MiuixIcons.Symbol.Close1 }
    val Community by symbol { MiuixIcons.Symbol.Community }
    val Compress by symbol { MiuixIcons.Symbol.Compress }
    val Copy by symbol { MiuixIcons.Symbol.Copy }
    val Delete by symbol { MiuixIcons.Symbol.Delete }
    val DisplayBrightness by symbol { MiuixIcons.Symbol.DisplayBrightness }
    val Download by symbol { MiuixIcons.Symbol.Download }
    val Edit by symbol { MiuixIcons.Symbol.Edit }
    val Error1 by symbol { MiuixIcons.Symbol.Error1 }
    val Error2 by symbol { MiuixIcons.Symbol.Error2 }
    val ExpandLess by symbol { MiuixIcons.Symbol.ExpandLess }
    val ExpandMore1 by symbol { MiuixIcons.Symbol.ExpandMore1 }
    val Favorites by symbol { MiuixIcons.Symbol.Favorites }
    val File by symbol { MiuixIcons.Symbol.File }
    val Folder by symbol { MiuixIcons.Symbol.Folder }
    val Forward by symbol { MiuixIcons.Symbol.Forward }
    val GeneratePdf by symbol { MiuixIcons.Symbol.GeneratePdf }
    val GridView by symbol { MiuixIcons.Symbol.GridView }
    val Hide by symbol { MiuixIcons.Symbol.Hide }
    val Image by symbol { MiuixIcons.Symbol.Image }
    val Info by symbol { MiuixIcons.Symbol.Info }
    val Keyboard by symbol { MiuixIcons.Symbol.Keyboard }
    val Layers by symbol { MiuixIcons.Symbol.Layers }
    val Link by symbol { MiuixIcons.Symbol.Link }
    val Lock by symbol { MiuixIcons.Symbol.Lock }
    val Mic by symbol { MiuixIcons.Symbol.Mic }
    val MindMap by symbol { MiuixIcons.Symbol.MindMap }
    val More by symbol { MiuixIcons.Symbol.More }
    val MultiSelect by symbol { MiuixIcons.Symbol.MultiSelect }
    val Music1 by symbol { MiuixIcons.Symbol.Music1 }
    val NewMessage by symbol { MiuixIcons.Symbol.NewMessage }
    val Notes by symbol { MiuixIcons.Symbol.Notes }
    val Ok by symbol { MiuixIcons.Symbol.Ok }
    val Pause by symbol { MiuixIcons.Symbol.Pause }
    val Phone by symbol { MiuixIcons.Symbol.Phone }
    val Pin by symbol { MiuixIcons.Symbol.Pin }
    val Play by symbol { MiuixIcons.Symbol.Play }
    val Ppt by symbol { MiuixIcons.Symbol.Ppt }
    val Refresh by symbol { MiuixIcons.Symbol.Refresh }
    val Rename by symbol { MiuixIcons.Symbol.Rename }
    val Repair1 by symbol { MiuixIcons.Symbol.Repair1 }
    val ReplyAll by symbol { MiuixIcons.Symbol.ReplyAll }
    val Search by symbol { MiuixIcons.Symbol.Search }
    val SelectAll by symbol { MiuixIcons.Symbol.SelectAll }
    val Settings by symbol { MiuixIcons.Symbol.Settings }
    val Share by symbol { MiuixIcons.Symbol.Share }
    val Show by symbol { MiuixIcons.Symbol.Show }
    val Sidebar by symbol { MiuixIcons.Symbol.Sidebar }
    val Stopwatch by symbol { MiuixIcons.Symbol.Stopwatch }
    val Tasks by symbol { MiuixIcons.Symbol.Tasks }
    val Theme by symbol { MiuixIcons.Symbol.Theme }
    val Translate by symbol { MiuixIcons.Symbol.Translate }
    val Tune by symbol { MiuixIcons.Symbol.Tune }
    val Unpin by symbol { MiuixIcons.Symbol.Unpin }
    val Update by symbol { MiuixIcons.Symbol.Update }
    val Video by symbol { MiuixIcons.Symbol.Video }
    val VolumeUp by symbol { MiuixIcons.Symbol.VolumeUp }
}

private fun symbol(source: () -> VariableSymbol): Lazy<ImageVector> = lazy {
    source().toImageVector()
}
