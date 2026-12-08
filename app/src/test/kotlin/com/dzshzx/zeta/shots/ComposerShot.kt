package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.ui.chat.Composer
import com.dzshzx.zeta.ui.chat.ComposerSlashState
import com.dzshzx.zeta.ui.chat.HoldToTalk
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 单独画聊天页的输入栏（贴在屏幕底部），回调都是空的；[state] 是输入框里的字，[voice] 是按住说话，[commands] 是可提示的斜杠命令，[prepare]
 * 在拍之前操作画面（比如按住一行）。
 */
fun ShotTest.shootComposer(
    name: String,
    state: TextFieldState = TextFieldState(),
    voice: HoldToTalk? = null,
    commands: List<SlashCommand> = emptyList(),
    prepare: AndroidComposeTestRule<*, *>.() -> Unit = {},
) =
    shoot(name, prepare = prepare) {
        Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
            Box(
                Modifier.fillMaxSize().padding(padding).padding(12.dp),
                contentAlignment = Alignment.BottomCenter,
            ) {
                Composer(
                    state = state,
                    busy = false,
                    enabled = true,
                    attachments = emptyList(),
                    files = emptyList(),
                    slash = ComposerSlashState(suggestions = commands),
                    onPickImages = {},
                    onTakePhoto = {},
                    onPickFiles = {},
                    onPickFolder = {},
                    onEnterPath = {},
                    onOpenPrompts = {},
                    onRemoveAttachment = {},
                    onRemoveFile = {},
                    onSend = {},
                    onStop = {},
                    voice = voice,
                )
            }
        }
    }
