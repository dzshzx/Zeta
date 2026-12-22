package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.voice.CloudSpeechService
import com.dzshzx.zeta.core.voice.SpeechConfig
import com.dzshzx.zeta.core.voice.SpeechConfigStore
import com.dzshzx.zeta.core.voice.SpeechHub
import com.dzshzx.zeta.core.voice.SpeechInput
import com.dzshzx.zeta.core.voice.SpeechProvider
import com.dzshzx.zeta.core.voice.SpeechRequest
import com.dzshzx.zeta.core.voice.SpeechUsage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TrimInputTransformation
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.voice.TestTalkRow
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.preference.ArrowPreference

internal fun SpeechProvider.label(): String =
    when (this) {
        SpeechProvider.System -> Strings.voiceProviderSystem()
        SpeechProvider.DashScope -> Strings.voiceProviderDashScope()
        SpeechProvider.OpenAI -> Strings.voiceProviderOpenAI()
        SpeechProvider.DeepSeek -> Strings.voiceProviderDeepSeek()
    }

@Composable
internal fun VoiceInputEntry(onOpen: () -> Unit) {
    val store = rememberSpeechConfigs()
    val config by store.config.collectAsStateWithLifecycle()
    ArrowPreference(
        title = Strings.voiceInputTitle(),
        startAction = { SettingsIcon(MiuixSymbolIcons.Mic) },
        endActions = { PreferenceValue(config.provider.label()) },
        onClick = onOpen,
    )
}

@Composable
private fun rememberSpeechConfigs(): SpeechConfigStore {
    val context = LocalContext.current
    return remember(context) {
        ZetaRuntime.get(context.applicationContext as Application).speech
    }
}

@Stable
private class VoiceEditor(
    private val store: SpeechConfigStore,
    private val hub: () -> SpeechHub?,
    private val scope: CoroutineScope,
    draft: MutableState<SpeechConfig>,
) {
    var draft by draft
        private set

    var saving by mutableStateOf(false)
        private set

    var problem by mutableStateOf<String?>(null)
        private set

    /** 选了一家云端服务，等用户看过录音会发到哪里再生效。 */
    var asking by mutableStateOf<SpeechProvider?>(null)

    val saved: SpeechConfig
        get() = store.config.value

    fun update(next: SpeechConfig) {
        draft = next
        problem = null
    }

    fun pick(provider: SpeechProvider) {
        if (provider == draft.provider) return
        if (provider == SpeechProvider.System || provider == saved.provider)
            update(draft.copy(provider = provider))
        else asking = provider
    }

    fun save(onDone: () -> Unit) {
        val config = draft
        saving = true
        problem = null
        scope.launch {
            val why = runCatching {
                withContext(Dispatchers.IO) {
                    config.cloud?.let {
                        checkNotNull(hub()) { Strings.coreNotConnected() }
                            .check(SpeechRequest(config.provider, it))
                    }
                }
                store.save(config)
            }
                .exceptionOrNull()
            saving = false
            if (why == null) onDone() else problem = why.message ?: why.javaClass.simpleName
        }
    }
}

@Composable
internal fun VoiceInputScreen(onBack: () -> Unit) {
    val context = LocalContext.current
    val store = rememberSpeechConfigs()
    val saved by store.config.collectAsStateWithLifecycle()
    val scope = rememberCoroutineScope()
    val editor =
        remember(store) {
            val runtime = ZetaRuntime.get(context.applicationContext as Application)
            // 草稿里有密钥，只放内存，不进系统保存的界面状态
            VoiceEditor(
                store,
                { runtime.host.hubBridge?.speech },
                scope,
                mutableStateOf(store.config.value),
            )
        }
    val draft = editor.draft
    val dirty = draft != saved
    EditorPage(
        title = Strings.voiceInputTitle(),
        dirty = dirty,
        canSave = dirty && !editor.saving,
        saving = editor.saving,
        onSave = { editor.save(onBack) },
        onBack = onBack,
        dialogs = { ConsentDialog(editor) },
    ) {
        item(key = "provider") { ProviderGroup(draft.provider, editor::pick) }
        draft.cloud?.let { service -> cloudItems(draft, service, editor::update) }
        item(key = "audio") { AudioProcessingGroup(draft, editor::update) }
        item(key = "terms") { TermsField(draft, editor::update) }
        editor.problem?.let { text ->
            item(key = "problem") { ListNotice(text, StatusTone.Error) }
        }
        item(key = "test") {
            PreferenceGroup(
                title = Strings.voiceTestTitle(),
                footer = Strings.voiceTestFooter(),
            ) {
                item { TestTalkRow({ editor.draft }, enabled = !editor.saving) }
            }
        }
    }
}

@Composable
private fun ConsentDialog(editor: VoiceEditor) {
    val asking = editor.asking
    ConfirmDialog(
        show = asking != null,
        title = Strings.voiceConsentTitle(),
        summary =
            when (asking) {
                SpeechProvider.OpenAI -> Strings.voiceConsentOpenAI()
                SpeechProvider.DeepSeek -> Strings.voiceConsentDeepSeek()
                else -> Strings.voiceConsentDashScope()
            },
        confirmText = Strings.voiceConsentConfirm(),
        onConfirm = {
            asking?.let { editor.update(editor.draft.copy(provider = it)) }
            editor.asking = null
        },
        onDismissRequest = { editor.asking = null },
    )
}

@Composable
private fun ProviderGroup(provider: SpeechProvider, onPick: (SpeechProvider) -> Unit) {
    val context = LocalContext.current
    val phone = remember { SpeechInput.available(context) }
    PreferenceGroup(
        footer =
            when (provider) {
                SpeechProvider.System ->
                    if (phone) Strings.voiceProviderSystemNote() else Strings.voiceNoRecognizer()
                SpeechProvider.DashScope -> Strings.voiceProviderDashScopeNote()
                SpeechProvider.OpenAI -> Strings.voiceProviderOpenAINote()
                SpeechProvider.DeepSeek -> Strings.voiceProviderDeepSeekNote()
            },
    ) {
        item {
            DropdownPreference(
                title = Strings.voiceProviderTitle(),
                items = SpeechProvider.entries.map { it.label() },
                selectedIndex = provider.ordinal,
                onSelectedIndexChange = { onPick(SpeechProvider.entries[it]) },
            )
        }
    }
}

private fun LazyListScope.cloudItems(
    config: SpeechConfig,
    service: CloudSpeechService,
    update: (SpeechConfig) -> Unit,
) {
    val change = { next: CloudSpeechService -> update(config.withCloud(next)) }
    val provider = config.provider
    val dashScope = provider == SpeechProvider.DashScope
    val deepSeek = provider == SpeechProvider.DeepSeek
    item(key = "connection") { ConnectionFields(provider, service, change) }
    if (!deepSeek) {
        item(key = "model") { ModelField(service, dashScope, change) }
    }
    item(key = "limits") {
        val context = LocalContext.current
        val usedSeconds = remember { SpeechUsage.of(context).secondsToday }
        PreferenceGroup(
            footer =
                if (deepSeek) Strings.voiceLimitsFooterDeepSeek() else Strings.voiceLimitsFooter(),
        ) {
            item {
                DropdownPreference(
                    title = Strings.voiceDailyLimit(),
                    items = SpeechConfig.DAILY_MINUTES.map { Strings.voiceMinutes(it) },
                    selectedIndex = SpeechConfig.DAILY_MINUTES.indexOf(config.dailyMinutes),
                    unknownValue = Strings.voiceMinutes(config.dailyMinutes),
                    onSelectedIndexChange = {
                        update(config.copy(dailyMinutes = SpeechConfig.DAILY_MINUTES[it]))
                    },
                )
            }
            item {
                ValueRow(Strings.voiceUsedToday(), Strings.voiceMinutes((usedSeconds + 59) / 60))
            }
            val plainPrefix = if (dashScope) "ws://" else "http://"
            if (
                provider == SpeechProvider.OpenAI ||
                    service.allowPlain ||
                    service.url.startsWith(plainPrefix)
            ) {
                item {
                    SwitchPreference(
                        title = Strings.voiceAllowPlain(),
                        summary = Strings.voiceAllowPlainSummary(),
                        checked = service.allowPlain,
                        onCheckedChange = { change(service.copy(allowPlain = it)) },
                    )
                }
            }
        }
    }
}

@Composable
private fun ConnectionFields(
    provider: SpeechProvider,
    service: CloudSpeechService,
    change: (CloudSpeechService) -> Unit,
) {
    FieldGroup(
        title = Strings.voiceConnection(),
        footer =
            when (provider) {
                SpeechProvider.DashScope -> Strings.voiceDashScopeUrlFooter()
                SpeechProvider.DeepSeek -> Strings.voiceDeepSeekUrlFooter()
                else -> Strings.voiceOpenAIUrlFooter()
            },
    ) {
        TextField(
            value = service.key,
            onValueChange = { change(service.copy(key = it.trim())) },
            label = Strings.voiceApiKey(),
            inputTransformation = TrimInputTransformation,
            singleLine = true,
            password = true,
        )
        TextField(
            value = service.url,
            onValueChange = { change(service.copy(url = it.trim())) },
            label =
                if (provider == SpeechProvider.OpenAI) "https://api.openai.com/v1"
                else Strings.voiceUrlOptional(),
            showClearButton = true,
            inputTransformation = TrimInputTransformation,
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
    }
}

@Composable
private fun ModelField(
    service: CloudSpeechService,
    dashScope: Boolean,
    change: (CloudSpeechService) -> Unit,
) {
    FieldGroup(
        title = Strings.voiceModel(),
        footer = if (dashScope) Strings.voiceVocabularyFooter() else null,
    ) {
        TextField(
            value = service.model,
            onValueChange = { change(service.copy(model = it.trim())) },
            label = if (dashScope) "fun-asr-realtime" else "whisper-1",
            showClearButton = true,
            inputTransformation = TrimInputTransformation,
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii),
        )
        if (dashScope) {
            TextField(
                value = service.vocabulary,
                onValueChange = { change(service.copy(vocabulary = it.trim())) },
                label = Strings.voiceVocabulary(),
                showClearButton = true,
                inputTransformation = TrimInputTransformation,
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii),
            )
        }
    }
}

@Composable
private fun AudioProcessingGroup(config: SpeechConfig, update: (SpeechConfig) -> Unit) {
    PreferenceGroup(
        title = Strings.voiceAudioProcessing(),
        footer = Strings.voiceAudioProcessingFooter(),
    ) {
        item {
            SwitchPreference(
                title = Strings.voiceNoiseSuppression(),
                summary = Strings.voiceNoiseSuppressionSummary(),
                checked = config.noiseSuppression,
                onCheckedChange = { update(config.copy(noiseSuppression = it)) },
            )
        }
        item {
            SwitchPreference(
                title = Strings.voiceEchoCancellation(),
                summary = Strings.voiceEchoCancellationSummary(),
                checked = config.echoCancellation,
                onCheckedChange = { update(config.copy(echoCancellation = it)) },
            )
        }
        item {
            SwitchPreference(
                title = Strings.voicePreferBluetoothMic(),
                summary = Strings.voicePreferBluetoothMicSummary(),
                checked = config.preferBluetoothMic,
                onCheckedChange = { update(config.copy(preferBluetoothMic = it)) },
            )
        }
    }
}

@Composable
private fun TermsField(config: SpeechConfig, update: (SpeechConfig) -> Unit) {
    FieldGroup(title = Strings.voiceTerms(), footer = Strings.voiceTermsFooter()) {
        TextField(
            value = config.terms,
            onValueChange = { update(config.copy(terms = it)) },
            label = Strings.voiceTermsHint(),
            minLines = 3,
            maxLines = 10,
        )
    }
}
