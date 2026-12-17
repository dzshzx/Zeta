package com.dzshzx.zeta.ui.setup

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AccountsState
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LoginState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.TextField
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
internal fun LoginScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val context = LocalContext.current
    val deviceSettings = LocalDeviceSettings.current
    val accounts = LocalAccounts.current
    val desc = Harnesses.desc(harness)
    val service = accounts.accounts(backend, harness)
    val flow = service.login
    val state = flow.state
    LaunchedEffect(backend, harness) { if (service.state == null) service.refresh() }
    val account = service.state
    var code by remember { mutableStateOf("") }
    val leave = {
        flow.cancel()
        onBack()
    }
    val statusTitle = Strings.setupLoginStatusOn(deviceSettings.backendName(backend))
    MiuixPage(
        title = Strings.chatSignIn(desc.short),
        onBack = leave,
    ) {
        item(key = "status") { LoginStatusGroup(account, statusTitle) }
        when (state) {
            LoginState.Idle,
            is LoginState.Failed -> {
                if (state is LoginState.Failed)
                    item(key = "failed") {
                        ListNotice(state.message, StatusTone.Error)
                    }
                item(key = "start") {
                    ListButtonBar(
                        ButtonBarAction(
                            if (account?.loggedIn == true) Strings.setupLoginAnother()
                            else Strings.setupLoginStart(),
                            role = ButtonRole.Primary,
                        ) {
                            code = ""
                            flow.start()
                        },
                    )
                }
            }
            LoginState.Starting ->
                item(key = "starting") { FooterHint(Strings.setupLoginPreparing()) }
            is LoginState.WaitingCode,
            LoginState.Verifying ->
                loginCodeItems(
                    state = state,
                    code = code,
                    takesUrl = desc.loginTakesUrl,
                    provider = desc.provider,
                    onCodeChange = {
                        code = it
                        flow.clearNotice()
                    },
                    onOpen = { openLoginPage(context, it) },
                    onCopy = { copyText(context, "login", it) },
                    onSubmit = { flow.submit(code) },
                )
            LoginState.Done -> {
                item(key = "done") { FooterHint(Strings.setupLoginSuccess()) }
                item(key = "finish") {
                    ListButtonBar(
                        ButtonBarAction(
                            Strings.setupFinish(),
                            role = ButtonRole.Primary,
                            onClick = leave,
                        ),
                    )
                }
            }
        }
    }
}

@Composable
private fun LoginStatusGroup(account: AccountsState?, title: String) {
    val relay = account?.relay
    val current = account?.current
    val summary =
        when {
            account == null || !account.loggedIn -> null
            relay != null -> relay.baseUrl.ifBlank { null }
            current != null ->
                listOfNotNull(
                        current.email.ifBlank { null },
                        current.plan.ifBlank { null },
                    )
                    .joinToString(" · ")
                    .ifBlank { null }
            else -> null
        }
    PreferenceGroup(title = title) {
        item {
            BasicComponent(
                title =
                    when {
                        account == null -> Strings.commonReading()
                        relay != null -> Strings.settingsAccountsRelayEntry(relay.name)
                        account.loggedIn -> Strings.setupLoggedIn()
                        else -> Strings.setupNotLoggedIn()
                    },
                summary = summary,
            )
        }
    }
}

private fun LazyListScope.loginCodeItems(
    state: LoginState,
    code: String,
    takesUrl: Boolean,
    provider: String,
    onCodeChange: (String) -> Unit,
    onOpen: (String) -> Unit,
    onCopy: (String) -> Unit,
    onSubmit: () -> Unit,
) {
    val url = (state as? LoginState.WaitingCode)?.url
    item(key = "step1") {
        PreferenceGroup(
            title = Strings.setupLoginStep1(),
            footer =
                Strings.setupLoginStep1Footer(
                    provider.ifEmpty { null }?.let(Strings::setupLoginAccountOf)
                        ?: Strings.setupLoginAccountToAdd(),
                    if (takesUrl) "url" else "code",
                ),
        ) {
            item {
                ArrowPreference(
                    title = Strings.setupLoginOpenPage(),
                    enabled = url != null,
                    onClick = { url?.let(onOpen) },
                )
            }
            item {
                ActionRow(
                    title = Strings.setupLoginCopyLink(),
                    summary = Strings.setupLoginCopyLinkSummary(),
                    enabled = url != null,
                    onClick = { url?.let(onCopy) },
                )
            }
        }
    }
    item(key = "step2") {
        FieldGroup(title = Strings.setupLoginStep2()) {
            TextField(
                value = code,
                onValueChange = onCodeChange,
                label =
                    if (takesUrl) Strings.setupLoginCodeOrUrlHint()
                    else Strings.setupLoginCodeHint(),
                enabled = state is LoginState.WaitingCode,
                showClearButton = true,
                singleLine = true,
            )
        }
    }
    (state as? LoginState.WaitingCode)?.notice?.let {
        item(key = "notice") { ListNotice(it, StatusTone.Error) }
    }
    item(key = "submit") {
        ListButtonBar(
            ButtonBarAction(
                if (state is LoginState.Verifying) Strings.setupLoginVerifying()
                else Strings.setupLoginFinish(),
                enabled = code.isNotBlank(),
                role = ButtonRole.Primary,
                busy = state is LoginState.Verifying,
                onClick = onSubmit,
            ),
        )
    }
}

private fun openLoginPage(context: Context, url: String) {
    runCatching {
        context.startActivity(
            Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
}

@Composable
private fun ListButtonBar(action: ButtonBarAction) {
    ButtonBar(action, modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp))
}
