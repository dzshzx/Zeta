package com.dzshzx.zeta.ui.chat

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.CameraPhotos
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.FileLimits
import com.dzshzx.zeta.core.PickedFile
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.UriFile
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.pane.HostSwitcher

// 手机上聊天页的本地能力组件：本机 Debian 用不了时的说明、输入栏上方的后台屏幕条、系统附件选择器与相机。

/** 附件菜单里“图片”“拍照”“文件”的系统选择器与相机入口。 */
internal class AttachmentPickers(
    val pickImages: () -> Unit,
    val takePhoto: () -> Unit,
    val pickFiles: () -> Unit,
)

/** 附件菜单里“图片”“拍照”“文件”用的系统选择器和相机，选好或拍好的文件统一交给 [onPicked]。 */
@Composable
internal fun rememberAttachmentPickers(onPicked: (List<PickedFile>) -> Unit): AttachmentPickers {
    val context = LocalContext.current.applicationContext
    val images =
        rememberLauncherForActivityResult(
            ActivityResultContracts.PickMultipleVisualMedia(FileLimits.MAX_FILES),
        ) { uris ->
            onPicked(uris.map { UriFile(context, it) })
        }
    val files =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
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
        AttachmentPickers(
            pickImages = {
                images.launch(
                    PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly),
                )
            },
            takePhoto = {
                // 相机一次只开一个：菜单收起前连点两下时，第二下不再开
                if (shooting == null) {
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
            },
            pickFiles = { files.launch(arrayOf("*/*")) },
        )
    }
}

/** 手机本机的 Debian 用不了：在检查、没有 root、还没装。 */
@Composable
internal fun PhoneUnavailable(
    padding: PaddingValues,
    onOpenInstall: () -> Unit,
    onOpenRemoteHosts: () -> Unit,
    onOpenSettings: () -> Unit,
) {
    val environment = LocalPlatform.current.environment
    when (environment.setup) {
        SetupState.Checking ->
            PageMessage(
                Modifier.padding(padding),
                title = Strings.chatCheckingEnv(),
                loading = true,
            )
        SetupState.NoRoot -> NoRootMessage(environment, padding, onOpenRemoteHosts)
        else ->
            NoEnvironmentMessage(
                environment,
                padding,
                onOpenInstall,
                onOpenRemoteHosts,
                onOpenSettings,
            )
    }
}

/** 后台屏幕条：顶部胶囊正显示这个对话时，后台屏幕在胶囊里看和接管，这里不再重复一条。 */
@Composable
internal fun AgentDisplayRow(conversation: Conversation, modifier: Modifier) {
    val alerts = LocalPlatform.current.alerts
    var viewingScreen by remember { mutableStateOf(false) }
    if (alerts.overlayFocus !== conversation.overlay) {
        AgentDisplayStrip(
            phone = conversation.phone,
            onOpen = { viewingScreen = true },
            modifier = modifier,
        )
    }
    if (viewingScreen) AgentDisplayViewer(conversation.phone) { viewingScreen = false }
}

/** 没有 root 时的说明：去 root 管理器授权后重新检查，或连远程设备。 */
@Composable
private fun NoRootMessage(
    environment: EnvController,
    padding: PaddingValues,
    onOpenRemoteHosts: () -> Unit,
) {
    UnavailableMessage(
        padding = padding,
        title = Strings.chatNeedRoot(),
        message = Strings.chatNeedRootBody(),
        onOpenRemoteHosts = onOpenRemoteHosts,
        primary =
            ButtonBarAction(
                Strings.chatRecheckRoot(),
                role = ButtonRole.Primary,
                onClick = environment::checkSetup,
            ),
    )
}

/** 还没有 Linux 环境时的说明：装一个、在设置里指向已有的，或连远程设备。 */
@Composable
private fun NoEnvironmentMessage(
    environment: EnvController,
    padding: PaddingValues,
    onOpenInstall: () -> Unit,
    onOpenRemoteHosts: () -> Unit,
    onOpenSettings: () -> Unit,
) {
    UnavailableMessage(
        padding = padding,
        title = Strings.chatNoLinuxEnv(),
        message = Strings.chatNoLinuxEnvBody(),
        onOpenRemoteHosts = onOpenRemoteHosts,
        primary =
            ButtonBarAction(
                if (environment.ownStatus?.base == true) Strings.chatContinueInstallDebian()
                else Strings.chatInstallDebian(),
                role = ButtonRole.Primary,
                onClick = onOpenInstall,
            ),
    ) {
        ButtonBar(
            ButtonBarAction(Strings.chatOpenSettings(), onClick = onOpenSettings),
            ButtonBarAction(Strings.chatRecheckEnv(), onClick = environment::checkSetup),
        )
    }
}

/**
 * 手机本机用不了时的整页说明，几种情况一个样子：标题、一句说明，下面的按钮都是 [ButtonBar]、一行至多两个。 第一行是「连接远程设备」和这种情况的主操作 [primary]；
 * 已经加过远程主机时「连接远程设备」换成上面的主机胶囊，第一行只剩主操作。别的操作 [more] 排在第二行。
 */
@Composable
private fun UnavailableMessage(
    padding: PaddingValues,
    title: String,
    message: String,
    onOpenRemoteHosts: () -> Unit,
    primary: ButtonBarAction,
    more: (@Composable () -> Unit)? = null,
) {
    val hasRemote = LocalDeviceSettings.current.remoteHosts.isNotEmpty()
    PageMessage(modifier = Modifier.padding(padding), title = title, message = message) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (hasRemote) HostSwitcher()
            ButtonBar(
                if (hasRemote) null
                else ButtonBarAction(Strings.chatConnectRemote(), onClick = onOpenRemoteHosts),
                primary,
            )
            more?.invoke()
        }
    }
}
