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

internal class AttachmentPickers(
    val pickImages: () -> Unit,
    val takePhoto: () -> Unit,
    val pickFiles: () -> Unit,
)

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
