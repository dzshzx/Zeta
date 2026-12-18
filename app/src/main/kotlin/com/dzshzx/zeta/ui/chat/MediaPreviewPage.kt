package com.dzshzx.zeta.ui.chat

import android.content.Context
import android.graphics.SurfaceTexture
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.media.MediaPlayer
import android.view.Surface
import android.view.TextureView
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableLongState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.tonalFill
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Slider
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
data class MediaPreviewTarget(
    val title: String,
    val backend: String,
    val path: String,
    val isVideo: Boolean,
    val size: Long = 0L,
    val mtime: Long = 0L,
    val mime: String = "",
    val localFile: File? = null,
)

private sealed interface MediaLoadState {
    data object Loading : MediaLoadState

    data class Failed(val reason: String) : MediaLoadState

    data class Ready(val file: File) : MediaLoadState
}

@Composable
internal fun MediaPreviewPage(target: MediaPreviewTarget, onBack: () -> Unit) {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val exporter = rememberOptionalFileExporter()

    var retryKey by remember(target.backend, target.path, target.mtime) { mutableIntStateOf(0) }
    val state by
        produceState<MediaLoadState>(
            MediaLoadState.Loading,
            target.backend,
            target.path,
            target.mtime,
            target.size,
            target.localFile,
            retryKey,
        ) {
            value = MediaLoadState.Loading
            value = withContext(Dispatchers.IO) { loadMediaFile(context, hub, target) }
        }

    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val fileName =
        remember(target.path, pageTitle, target.isVideo) {
            FileExport.safeDownloadName(
                target.path.ifBlank { pageTitle },
                fallback = if (target.isVideo) "video.mp4" else "audio.mp3",
            )
        }
    val mime =
        remember(target.mime, fileName) { FileExport.normalizeMimeType(target.mime, fileName) }
    val activeFile = (state as? MediaLoadState.Ready)?.file
    val subtitle =
        listOfNotNull(
                if (target.isVideo) Strings.filePreviewVideoBadge()
                else Strings.filePreviewAudioBadge(),
                target.size.takeIf { it > 0L }?.let(::formatBytes),
            )
            .joinToString(" · ")

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        actions = {
            if (activeFile != null && activeFile.isFile) {
                IconActionButton(
                    icon = MiuixSymbolIcons.Download,
                    contentDescription = Strings.fileSaveAsAction(),
                    onClick = { exporter?.saveLocalFile(activeFile, fileName, mime) },
                )
            }
            FilePreviewMenu {
                copyPath(target.path)
                if (activeFile != null && activeFile.isFile) {
                    export(
                        openIcon =
                            if (target.isVideo) MiuixSymbolIcons.Video else MiuixSymbolIcons.Music1,
                        onSaveLocal = { exporter?.saveLocalFile(activeFile, fileName, mime) },
                        onOpenOther = {
                            exporter?.openLocalWithOtherApp(activeFile, mime, pageTitle)
                        },
                        onShare = { exporter?.shareLocalFile(activeFile, mime, pageTitle) },
                    )
                }
            }
        },
    ) { scope ->
        when (val current = state) {
            MediaLoadState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is MediaLoadState.Failed ->
                FilePreviewFailure(
                    message = current.reason,
                    modifier = Modifier.padding(scope.contentPadding),
                    onRetry = { retryKey += 1 },
                )
            is MediaLoadState.Ready ->
                // 换文件或重试都从头来过，播放器里的状态不必各自带键。
                key(current.file.absolutePath, retryKey) {
                    NativeMediaPlayerView(
                        file = current.file,
                        title = pageTitle,
                        isVideo = target.isVideo,
                        modifier = Modifier.fillMaxSize().padding(scope.contentPadding),
                        onOpenOther = {
                            exporter?.openLocalWithOtherApp(current.file, mime, pageTitle)
                        },
                        onRetry = { retryKey += 1 },
                    )
                }
        }
    }
}

@Composable
private fun NativeMediaPlayerView(
    file: File,
    title: String,
    isVideo: Boolean,
    modifier: Modifier,
    onOpenOther: () -> Unit,
    onRetry: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles

    var player by remember { mutableStateOf<MediaPlayer?>(null) }
    var prepared by remember { mutableStateOf(false) }
    var playing by remember { mutableStateOf(false) }
    var playbackFailed by remember { mutableStateOf(false) }
    var durationMs by remember { mutableLongStateOf(0L) }
    val positionState = remember { mutableLongStateOf(0L) }
    var videoRatio by remember { mutableFloatStateOf(16f / 9f) }
    var surfaceRef by remember { mutableStateOf<Surface?>(null) }

    fun updateRatio(width: Int, height: Int) {
        if (isVideo && width > 0 && height > 0) {
            videoRatio = (width.toFloat() / height).coerceIn(0.4f, 2.5f)
        }
    }

    val context = LocalContext.current
    val attributes =
        remember(isVideo) {
            AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(
                    if (isVideo) AudioAttributes.CONTENT_TYPE_MOVIE
                    else AudioAttributes.CONTENT_TYPE_MUSIC,
                )
                .build()
        }

    fun pause() {
        runCatching { player?.takeIf { it.isPlaying }?.pause() }
        playing = false
    }

    val audioManager = remember { context.getSystemService(AudioManager::class.java) }
    val audioFocus =
        remember(attributes) {
            AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
                .setAudioAttributes(attributes)
                .setOnAudioFocusChangeListener { change ->
                    if (
                        change == AudioManager.AUDIOFOCUS_LOSS ||
                            change == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT
                    )
                        pause()
                }
                .build()
        }
    DisposableEffect(audioFocus) { onDispose { audioManager.abandonAudioFocusRequest(audioFocus) } }
    // 没有通知可以停，退到后台或锁屏就暂停
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { pause() }

    DisposableEffect(Unit) {
        val mp = MediaPlayer()
        var disposed = false
        runCatching {
            mp.setAudioAttributes(attributes)
            mp.setDataSource(file.absolutePath)
            mp.setOnPreparedListener { readyPlayer ->
                if (disposed) return@setOnPreparedListener
                prepared = true
                durationMs = readyPlayer.duration.toLong().coerceAtLeast(0L)
                updateRatio(readyPlayer.videoWidth, readyPlayer.videoHeight)
                surfaceRef?.let { runCatching { readyPlayer.setSurface(it) } }
            }
            mp.setOnVideoSizeChangedListener { _, width, height ->
                if (!disposed) updateRatio(width, height)
            }
            mp.setOnCompletionListener {
                if (disposed) return@setOnCompletionListener
                playing = false
                positionState.longValue = durationMs
            }
            mp.setOnErrorListener { failedPlayer, _, _ ->
                if (!disposed) {
                    playbackFailed = true
                    playing = false
                    prepared = false
                    if (player === failedPlayer) player = null
                }
                runCatching { failedPlayer.setSurface(null) }
                runCatching { failedPlayer.release() }
                true
            }
            mp.prepareAsync()
            player = mp
        }
            .onFailure {
                playbackFailed = true
                runCatching { mp.release() }
            }
        onDispose {
            disposed = true
            player = null
            runCatching { mp.setSurface(null) }
            runCatching {
                if (mp.isPlaying) mp.stop()
            }
            runCatching { mp.release() }
        }
    }

    LaunchedEffect(player, playing, prepared) {
        val mp = player ?: return@LaunchedEffect
        while (playing && prepared) {
            positionState.longValue =
                runCatching { mp.currentPosition.toLong().coerceAtLeast(0L) }
                    .getOrDefault(positionState.longValue)
            delay(250L)
        }
    }

    if (playbackFailed) {
        FilePreviewFailure(
            message = Strings.filePreviewMediaLoadFailed(),
            modifier = modifier,
            onRetry = onRetry,
            onOpenOther = onOpenOther,
        )
        return
    }

    Column(
        modifier = modifier.padding(horizontal = 16.dp, vertical = 16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        if (isVideo) {
            Box(
                modifier = Modifier.fillMaxWidth().weight(1f, fill = false),
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier =
                        Modifier.aspectRatio(videoRatio)
                            .clip(SquircleShape(ZetaCorner.Card))
                            .background(colors.tonalFill),
                    contentAlignment = Alignment.Center,
                ) {
                    AndroidView(
                        modifier = Modifier.fillMaxSize(),
                        factory = { ctx ->
                            TextureView(ctx).apply {
                                surfaceTextureListener =
                                    object : TextureView.SurfaceTextureListener {
                                        override fun onSurfaceTextureAvailable(
                                            st: SurfaceTexture,
                                            width: Int,
                                            height: Int,
                                        ) {
                                            surfaceRef?.let { runCatching { it.release() } }
                                            val s = Surface(st)
                                            surfaceRef = s
                                            player?.let { mp ->
                                                runCatching { mp.setSurface(s) }
                                            }
                                        }

                                        override fun onSurfaceTextureSizeChanged(
                                            st: SurfaceTexture,
                                            width: Int,
                                            height: Int,
                                        ) = Unit

                                        override fun onSurfaceTextureDestroyed(
                                            st: SurfaceTexture,
                                        ): Boolean {
                                            player?.let { mp ->
                                                runCatching { mp.setSurface(null) }
                                            }
                                            surfaceRef?.let { runCatching { it.release() } }
                                            surfaceRef = null
                                            return true
                                        }

                                        override fun onSurfaceTextureUpdated(
                                            st: SurfaceTexture,
                                        ) = Unit
                                    }
                            }
                        },
                    )
                }
            }
            Spacer(Modifier.height(20.dp))
        } else {
            Box(
                modifier = Modifier.size(96.dp).clip(CircleShape).background(colors.tonalFill),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = MiuixSymbolIcons.Music1,
                    contentDescription = Strings.filePreviewAudioBadge(),
                    modifier = Modifier.size(44.dp),
                    tint = colors.primary,
                )
            }
            Spacer(Modifier.height(16.dp))
            Text(
                text = title,
                style = styles.body1,
                fontWeight = ZetaFontWeight.ItemTitle,
                color = colors.onBackground,
                maxLines = 2,
                overflow = TextOverflow.MiddleEllipsis,
            )
            Spacer(Modifier.height(20.dp))
        }

        Column(
            modifier = Modifier.fillMaxWidth().cardSurface().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            MediaProgressSlider(
                positionState = positionState,
                durationMs = durationMs,
                enabled = prepared && durationMs > 0L,
                onSeekTo = { targetMs ->
                    if (prepared) {
                        player?.let { mp -> runCatching { mp.seekTo(targetMs.toInt()) } }
                    }
                },
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                MediaPositionText(
                    positionState = positionState,
                    style = styles.footnote1.mono(),
                    color = colors.onSurfaceVariantSummary,
                )
                IconActionButton(
                    icon = if (playing) MiuixSymbolIcons.Pause else MiuixSymbolIcons.Play,
                    contentDescription =
                        if (playing) Strings.filePreviewPause() else Strings.filePreviewPlay(),
                    glass = false,
                    backgroundColor = colors.primary,
                    tint = colors.onPrimary,
                    enabled = prepared,
                    onClick = {
                        val mp = player ?: return@IconActionButton
                        if (!prepared) return@IconActionButton
                        runCatching {
                            if (mp.isPlaying) {
                                pause()
                            } else {
                                if (
                                    durationMs > 0L && positionState.longValue >= durationMs - 200L
                                ) {
                                    mp.seekTo(0)
                                    positionState.longValue = 0L
                                }
                                audioManager.requestAudioFocus(audioFocus)
                                mp.start()
                                playing = true
                            }
                        }
                            .onFailure { playbackFailed = true }
                    },
                )
                Text(
                    text = formatMediaTime(durationMs),
                    style = styles.footnote1.mono(),
                    color = colors.onSurfaceVariantSummary,
                )
            }
        }
    }
}

@Composable
private fun MediaProgressSlider(
    positionState: MutableLongState,
    durationMs: Long,
    enabled: Boolean,
    onSeekTo: (Long) -> Unit,
) {
    val positionMs = positionState.longValue
    val fraction =
        if (durationMs > 0L) (positionMs.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f) else 0f
    Slider(
        value = fraction,
        onValueChange = { next ->
            val targetMs = (next * durationMs).toLong().coerceIn(0L, durationMs)
            positionState.longValue = targetMs
            onSeekTo(targetMs)
        },
        enabled = enabled,
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
private fun MediaPositionText(
    positionState: MutableLongState,
    style: TextStyle,
    color: Color,
) {
    Text(
        text = formatMediaTime(positionState.longValue),
        style = style,
        color = color,
    )
}

internal fun formatMediaTime(ms: Long): String {
    val totalSeconds = (ms / 1000L).coerceAtLeast(0L)
    val hours = totalSeconds / 3600L
    val minutes = (totalSeconds % 3600L) / 60L
    val seconds = totalSeconds % 60L
    return if (hours > 0L) "%d:%02d:%02d".format(hours, minutes, seconds)
    else "%02d:%02d".format(minutes, seconds)
}

private fun loadMediaFile(
    context: Context,
    hub: HubBridge?,
    target: MediaPreviewTarget,
): MediaLoadState {
    val loaded =
        PreviewFileCache.localOrDownload(
            context = context,
            files = hub?.files,
            localFile = target.localFile,
            backend = target.backend,
            path = target.path,
            mtime = target.mtime,
            size = target.size,
        ) ?: return MediaLoadState.Failed(Strings.sshNoResponse())
    return loaded.fold(
        onSuccess = { MediaLoadState.Ready(it) },
        onFailure = { err ->
            MediaLoadState.Failed(Strings.filePreviewLoadFailed(errorReason(err)))
        },
    )
}
