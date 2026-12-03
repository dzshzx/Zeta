package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.alerts
import com.dzshzx.zeta.core.environment
import com.dzshzx.zeta.core.overlay
import com.dzshzx.zeta.core.phone
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.pane.HostSwitcher

// 手机上聊天页的两块：手机本机的 Debian 用不了时的说明，输入栏上方的后台屏幕条。经 AndroidChatPlatform 交给共用的聊天页。

/** 手机本机的 Debian 用不了：在检查、没有 root、还没装。 */
@Composable
internal fun PhoneUnavailable(
    hub: ConversationHub,
    padding: PaddingValues,
    onOpenInstall: () -> Unit,
    onOpenRemoteHosts: () -> Unit,
    onOpenSettings: () -> Unit,
) {
    when (hub.environment.setup) {
        SetupState.Checking ->
            PageMessage(
                Modifier.padding(padding),
                title = Strings.chatCheckingEnv(),
                loading = true,
            )
        SetupState.NoRoot -> NoRootMessage(hub, padding, onOpenRemoteHosts)
        else -> NoEnvironmentMessage(hub, padding, onOpenInstall, onOpenRemoteHosts, onOpenSettings)
    }
}

/** 后台屏幕条：顶部胶囊正显示这个对话时，后台屏幕在胶囊里看和接管，这里不再重复一条。 */
@Composable
internal fun AgentDisplayRow(hub: ConversationHub, conversation: Conversation, modifier: Modifier) {
    var viewingScreen by remember { mutableStateOf(false) }
    if (hub.alerts.overlayFocus !== conversation.overlay) {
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
    hub: ConversationHub,
    padding: PaddingValues,
    onOpenRemoteHosts: () -> Unit,
) {
    UnavailableMessage(
        hub = hub,
        padding = padding,
        title = Strings.chatNeedRoot(),
        message = Strings.chatNeedRootBody(),
        onOpenRemoteHosts = onOpenRemoteHosts,
        primary =
            ButtonBarAction(
                Strings.chatRecheckRoot(),
                role = ButtonRole.Primary,
                onClick = hub.environment::checkSetup,
            ),
    )
}

/** 还没有 Linux 环境时的说明：装一个、在设置里指向已有的，或连远程设备。 */
@Composable
private fun NoEnvironmentMessage(
    hub: ConversationHub,
    padding: PaddingValues,
    onOpenInstall: () -> Unit,
    onOpenRemoteHosts: () -> Unit,
    onOpenSettings: () -> Unit,
) {
    UnavailableMessage(
        hub = hub,
        padding = padding,
        title = Strings.chatNoLinuxEnv(),
        message = Strings.chatNoLinuxEnvBody(),
        onOpenRemoteHosts = onOpenRemoteHosts,
        primary =
            ButtonBarAction(
                if (hub.environment.ownStatus?.base == true) Strings.chatContinueInstallDebian()
                else Strings.chatInstallDebian(),
                role = ButtonRole.Primary,
                onClick = onOpenInstall,
            ),
    ) {
        ButtonBar(
            ButtonBarAction(Strings.chatOpenSettings(), onClick = onOpenSettings),
            ButtonBarAction(Strings.chatRecheckEnv(), onClick = hub.environment::checkSetup),
        )
    }
}

/**
 * 手机本机用不了时的整页说明，几种情况一个样子：标题、一句说明，下面的按钮都是 [ButtonBar]、一行至多两个。 第一行是「连接远程设备」和这种情况的主操作 [primary]；
 * 已经加过远程主机时「连接远程设备」换成上面的主机胶囊，第一行只剩主操作。别的操作 [more] 排在第二行。
 */
@Composable
private fun UnavailableMessage(
    hub: ConversationHub,
    padding: PaddingValues,
    title: String,
    message: String,
    onOpenRemoteHosts: () -> Unit,
    primary: ButtonBarAction,
    more: (@Composable () -> Unit)? = null,
) {
    val hasRemote = hub.remoteHosts.isNotEmpty()
    PageMessage(modifier = Modifier.padding(padding), title = title, message = message) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (hasRemote) HostSwitcher(hub)
            ButtonBar(
                if (hasRemote) null
                else ButtonBarAction(Strings.chatConnectRemote(), onClick = onOpenRemoteHosts),
                primary,
            )
            more?.invoke()
        }
    }
}
