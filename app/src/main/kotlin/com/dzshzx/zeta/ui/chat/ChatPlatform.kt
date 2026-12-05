package com.dzshzx.zeta.ui.chat

import android.net.Uri
import android.provider.DocumentsContract
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.CameraPhotos
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.FileLimits
import com.dzshzx.zeta.core.ImageExport
import com.dzshzx.zeta.core.PickedFile
import com.dzshzx.zeta.core.SharedFolders
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UriFile
import com.dzshzx.zeta.core.fromTreeUri
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.phone.tools.BrowserTools
import com.dzshzx.zeta.ui.browser.BrowserStepButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.pane.SessionExporter
import com.dzshzx.zeta.ui.pane.rememberAndroidSessionExporter
import kotlinx.serialization.json.JsonObject
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 聊天页里涉及 Android 平台能力的部分：手机工具标题、浏览器按钮、朗读、系统选择器、后台屏幕与按住说话。 */
object ChatPlatform {
    /** 手机工具 [tool]（`mcp__phone__` 后面那段）这一步的标题；认不出是 null，显示「手机 · 工具名」。 */
    fun phoneToolTitle(tool: String, input: JsonObject): String? =
        PhoneToolCatalog.title(tool, input)

    /** 工具这一步标题行末尾的钮（浏览器工具那步是「在浏览器里查看」）；没有就什么都不画。 */
    @Composable
    fun ToolStepAction(step: ToolStep) {
        if (step.look.phoneTool == BrowserTools.NAME) BrowserStepButton()
    }

    /** 回答下方复制键后面的朗读键。 */
    @Composable fun ReadAloudButton(answer: AnswerItem) = PhoneReadAloudButton(answer)

    /**
     * 附件菜单里「图片」「拍照」「文件」用的系统选择器和相机，选好的（最多 [FileLimits.MAX_FILES] 个）、 拍好的都交给
     * [onPicked]：三者只是来的界面不同，图片和照片也是复制原文件进主机。
     */
    @Composable
    fun rememberFilePickers(onPicked: (List<PickedFile>) -> Unit): FilePickers {
        val context = LocalContext.current.applicationContext
        val images =
            rememberLauncherForActivityResult(
                ActivityResultContracts.PickMultipleVisualMedia(FileLimits.MAX_FILES),
            ) { uris ->
                onPicked(uris.map { UriFile(context, it) })
            }
        val files =
            rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) {
                uris ->
                onPicked(uris.map { UriFile(context, it) })
            }
        // 相机正往哪个地址写；跟着界面状态存，拍照时进程被系统收走、回来时还认得
        var shooting by rememberSaveable { mutableStateOf<Uri?>(null) }
        val camera =
            rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { saved ->
                val target = shooting ?: return@rememberLauncherForActivityResult
                shooting = null
                if (saved) {
                    CameraPhotos.keep(target)
                    onPicked(listOf(UriFile(context, target)))
                } else {
                    CameraPhotos.discard(context, target)
                }
            }
        return remember(images, files, camera) {
            object : FilePickers {
                override fun pickImages() =
                    images.launch(
                        PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly),
                    )

                override fun takePhoto() {
                    // 相机一次只开一个：菜单收起前连点两下时，第二下不再开
                    if (shooting != null) return
                    val target = CameraPhotos.newTarget(context)
                    shooting = target
                    // 系统里没有相机应用能接手时 launch 抛 ActivityNotFoundException
                    runCatching { camera.launch(target) }
                        .onFailure {
                            shooting = null
                            CameraPhotos.discard(context, target)
                            context.showToast(Strings.composerNoCameraApp(), long = true)
                        }
                }

                override fun pickFiles() = files.launch(arrayOf("*/*"))
            }
        }
    }

    /** 侧栏的导出（存成 .md 文件）和分享；多选导出选好了保存位置时调 [onSavedMany]。 */
    @Composable
    fun rememberSessionExporter(
        hub: ConversationHub,
        onSavedMany: () -> Unit,
    ): SessionExporter = rememberAndroidSessionExporter(hub, onSavedMany)

    /**
     * 引用文件夹对话框里「用系统选择器选」：返回的函数从路径 [startPath] 打开选择器，选好的文件夹在 Linux 里的路径交给 [onPicked] （选的不在内部存储里是
     * null）。只有手机本机那台能引用手机上的文件夹。
     */
    @Composable
    fun rememberFolderTreePicker(onPicked: (String?) -> Unit): (String) -> Unit {
        val launcher =
            rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
                if (uri != null) onPicked(SharedFolders.fromTreeUri(uri))
            }
        return { path -> runCatching { launcher.launch(treeStart(path)) } }
    }

    /** 对话所在的主机用不了时占满聊天页的说明（Debian 的检查、安装、root 提示）。 */
    @Composable
    fun Unavailable(
        hub: ConversationHub,
        padding: PaddingValues,
        onOpenInstall: () -> Unit,
        onOpenRemoteHosts: () -> Unit,
        onOpenSettings: () -> Unit,
    ) = PhoneUnavailable(hub, padding, onOpenInstall, onOpenRemoteHosts, onOpenSettings)

    /** 输入栏上方、这个对话独有的一条（后台屏幕：Claude 在后台开着的应用，点开看和接管）；没有就什么都不画。 */
    @Composable
    fun ConversationStrip(
        hub: ConversationHub,
        conversation: Conversation,
        modifier: Modifier,
    ) = AgentDisplayRow(hub, conversation, modifier)

    /** 全屏看图打开时对它的窗口做的设置（铺进刘海区、系统栏图标用浅色）。 */
    @Composable fun ImmersiveImageWindow() = ImmersiveWindow()

    /** 全屏看图底栏的「保存到相册」「分享」。 */
    @Composable fun rememberImageExporter(): ImageExporter = rememberPhoneImageExporter()

    /** 按住说话用的识别；没有识别服务时是 null。 */
    @Composable fun rememberTalkInput(): TalkInput? = rememberSpeechTalk()
}

/** 打开系统的选择器、相机（见 [ChatPlatform.rememberFilePickers]）。 */
interface FilePickers {
    fun pickImages()

    /** 打开系统相机拍一张；没有能拍照的应用时提示一句。 */
    fun takePhoto()

    fun pickFiles()
}

/** 全屏看图里对一张图做的事（见 [ChatPlatform.rememberImageExporter]），做完自己提示成没成。 */
interface ImageExporter {
    fun save(image: ImageExport)

    fun share(image: ImageExport)
}

/**
 * 回答下方复制键后面的朗读键：点了用系统的朗读引擎念这段回答（Markdown 换成念得顺的文字，见 core/voice），
 * 正在念时换成主题色的停止键，再点停下。退到后台、锁屏后接着念，通知上也能停。
 */
@Composable
private fun PhoneReadAloudButton(answer: AnswerItem) {
    val context = LocalContext.current
    val reading by ReadAloud.state.collectAsState()
    val active = reading.id == answer.id
    FlatIconButton(
        icon = if (active) ZetaIcons.Stop else MiuixSymbolIcons.VolumeUp,
        contentDescription = if (active) Strings.chatStopReadAloud() else Strings.chatReadAloud(),
        size = IconButtonSize.Small,
        selected = active,
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    ) {
        ReadAloud.toggle(context, answer.id, answer.text)
    }
}

/** 系统文件选择器从哪里开始：当前所在的内部存储目录。 */
private fun treeStart(path: String): Uri? {
    val rest =
        Regex("/data/media/\\d+(/.*)?")
            .matchEntire(SharedFolders.bindSource(path))
            ?.groupValues
            ?.get(1)
            ?.trim('/') ?: return null
    return DocumentsContract.buildDocumentUri(
        "com.android.externalstorage.documents",
        "primary:$rest",
    )
}
