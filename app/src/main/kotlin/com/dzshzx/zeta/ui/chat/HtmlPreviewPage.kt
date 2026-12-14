package com.dzshzx.zeta.ui.chat

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.resolveHtmlAssetPath
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.scrollableBlurBlocked
import com.dzshzx.zeta.ui.components.miuix.scrollableBlurPositionKey
import com.dzshzx.zeta.ui.markdown.safeLinkUrl
import java.io.ByteArrayInputStream
import java.io.File
import java.net.URI
import java.security.MessageDigest
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

@Immutable
data class HtmlPreviewTarget(
    val title: String,
    val backend: String,
    val path: String,
    val size: Long = 0L,
    val mtime: Long = 0L,
    val fallbackReadText: (() -> String?)? = null,
)

/** 纯策略判断模块：隔离 WebView 虚拟域资源解析、外部网络请求拦截与外链跳转判定，便于 JVM 单元测试。 */
object HtmlPreviewPolicy {
    const val VIRTUAL_HOST = "zeta-preview.local"
    const val VIRTUAL_DOC_PREFIX = "/__zeta_doc__/"
    const val ENTRY_URL = "https://$VIRTUAL_HOST$VIRTUAL_DOC_PREFIX"

    sealed interface RequestDecision {
        data object ServeMainHtml : RequestDecision

        data class ServeAsset(val hostPath: String, val mime: String) : RequestDecision

        data object PassThrough : RequestDecision

        data object BlockForbidden : RequestDecision
    }

    sealed interface NavigationDecision {
        data object AllowInWebView : NavigationDecision

        data class OpenExternalBrowser(val url: String) : NavigationDecision

        data object BlockNavigation : NavigationDecision
    }

    fun decideRequest(
        url: String,
        method: String,
        htmlFilePath: String,
        allowExternal: Boolean,
    ): RequestDecision {
        val trimmed = url.trim()
        val colon = trimmed.indexOf(':')
        if (colon <= 0) return RequestDecision.BlockForbidden
        val scheme = trimmed.substring(0, colon).lowercase()
        when (scheme) {
            "data",
            "blob",
            "about" -> return RequestDecision.PassThrough
            "http",
            "https" -> Unit
            else -> return RequestDecision.BlockForbidden
        }

        val parsed =
            runCatching { URI(trimmed) }.getOrNull() ?: return RequestDecision.BlockForbidden
        val host = parsed.host?.lowercase().orEmpty()
        if (host.isEmpty()) return RequestDecision.BlockForbidden

        if (host == VIRTUAL_HOST) {
            if (scheme != "https" || !method.equals("GET", ignoreCase = true)) {
                return RequestDecision.BlockForbidden
            }
            val rawPath = parsed.rawPath ?: return RequestDecision.BlockForbidden
            if (rawPath == VIRTUAL_DOC_PREFIX || rawPath == VIRTUAL_DOC_PREFIX.trimEnd('/')) {
                return RequestDecision.ServeMainHtml
            }
            if (!rawPath.startsWith(VIRTUAL_DOC_PREFIX)) {
                return RequestDecision.BlockForbidden
            }
            val relPath = rawPath.removePrefix(VIRTUAL_DOC_PREFIX)
            if (relPath.isEmpty()) return RequestDecision.ServeMainHtml
            val resolved =
                resolveHtmlAssetPath(htmlFilePath, relPath) ?: return RequestDecision.BlockForbidden
            return RequestDecision.ServeAsset(
                hostPath = resolved,
                mime = FileExport.normalizeMimeType(null, resolved),
            )
        }

        return if (allowExternal) RequestDecision.PassThrough else RequestDecision.BlockForbidden
    }

    fun decideNavigation(url: String): NavigationDecision {
        val trimmed = url.trim()
        if (trimmed.isEmpty()) return NavigationDecision.BlockNavigation
        val parsed = runCatching { URI(trimmed) }.getOrNull()
        val host = parsed?.host?.lowercase().orEmpty()
        if (host == VIRTUAL_HOST) {
            val baseOnly = trimmed.substringBefore('#')
            return if (baseOnly == ENTRY_URL || baseOnly == ENTRY_URL.trimEnd('/')) {
                NavigationDecision.AllowInWebView
            } else {
                NavigationDecision.BlockNavigation
            }
        }
        val safeExternal = safeLinkUrl(trimmed)
        if (safeExternal != null) {
            val scheme = safeExternal.substringBefore(':').lowercase()
            if (scheme == "http" || scheme == "https" || scheme == "mailto") {
                return NavigationDecision.OpenExternalBrowser(safeExternal)
            }
        }
        return NavigationDecision.BlockNavigation
    }
}

private const val MAX_HTML_SOURCE_CHARS = 2 * 1024 * 1024

private sealed interface HtmlPreviewState {
    data object Loading : HtmlPreviewState

    data class Failed(val reason: String) : HtmlPreviewState

    class Ready(
        val htmlBytes: ByteArray,
        val cacheFile: File?,
        val sourceText: String,
        val sourceLines: List<String>,
        val sourceTruncated: Boolean,
        val totalBytes: Long,
    ) : HtmlPreviewState
}

@Composable
internal fun HtmlPreviewPage(target: HtmlPreviewTarget, onBack: () -> Unit) {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val exporter = rememberOptionalFileExporter()
    val wrapLines = LocalWrapLines.current
    val setWrapLines = LocalSetWrapLines.current

    var retryKey by remember(target.backend, target.path, target.mtime) { mutableIntStateOf(0) }
    var showSource by rememberSaveable(target.backend, target.path) { mutableStateOf(false) }
    var allowExternalResources by
        rememberSaveable(target.backend, target.path) { mutableStateOf(false) }
    val allowExternalFlag = remember { AtomicBoolean(false) }
    allowExternalFlag.set(allowExternalResources)

    var webViewRef by remember { mutableStateOf<WebView?>(null) }

    val state by
        produceState<HtmlPreviewState>(
            HtmlPreviewState.Loading,
            target.backend,
            target.path,
            target.mtime,
            target.size,
            retryKey,
        ) {
            value = HtmlPreviewState.Loading
            value = withContext(Dispatchers.IO) { loadHtmlPreview(context, hub, target) }
        }

    val ready = state as? HtmlPreviewState.Ready
    val listState = rememberLazyListState()
    val verticalScrollState = rememberScrollState()
    val horizontalScrollState = rememberScrollState()
    val scrolled by
        remember(ready, showSource, wrapLines, listState, verticalScrollState) {
            androidx.compose.runtime.derivedStateOf {
                when {
                    ready == null || !showSource -> false
                    wrapLines -> listState.canScrollBackward
                    else -> verticalScrollState.value > 0
                }
            }
        }

    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val subtitle =
        when {
            ready == null -> ""
            showSource -> Strings.filePreviewModeSource()
            allowExternalResources -> Strings.filePreviewExternalAllowed()
            else -> Strings.filePreviewExternalBlocked()
        }

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        blurBlocked = {
            if (!showSource) {
                true
            } else {
                scrollableBlurBlocked(
                    usesLazyList = wrapLines,
                    listState = listState,
                    verticalScroll = verticalScrollState,
                    horizontalScroll = horizontalScrollState,
                )
            }
        },
        blurExtraKey = {
            if (!showSource) {
                state to showSource
            } else {
                Triple(
                    state,
                    wrapLines,
                    scrollableBlurPositionKey(
                        usesLazyList = wrapLines,
                        listState = listState,
                        verticalScroll = verticalScrollState,
                        horizontalScroll = horizontalScrollState,
                    ),
                )
            }
        },
        actions = {
            if (ready != null) {
                IconActionButton(
                    icon = if (showSource) ZetaIcons.Globe else ZetaIcons.Code,
                    contentDescription =
                        if (showSource) Strings.filePreviewSwitchToPreview()
                        else Strings.filePreviewSwitchToSource(),
                    onClick = { showSource = !showSource },
                )
            }
            HtmlPreviewTopBarMenu(
                target = target,
                ready = ready,
                showSource = showSource,
                wrapLines = wrapLines,
                allowExternalResources = allowExternalResources,
                onToggleExternal = {
                    val next = !allowExternalResources
                    allowExternalResources = next
                    allowExternalFlag.set(next)
                    webViewRef?.let { wv ->
                        wv.settings.mixedContentMode =
                            if (next) WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
                            else WebSettings.MIXED_CONTENT_NEVER_ALLOW
                        wv.reload()
                    }
                    context.showToast(
                        if (next) Strings.filePreviewExternalAllowed()
                        else Strings.filePreviewExternalBlocked(),
                    )
                },
                onToggleWrap = { setWrapLines(!wrapLines) },
                onSaveLocal = { file, text ->
                    val name =
                        FileExport.safeDownloadName(
                                target.path.ifBlank { pageTitle },
                                fallback = "index.html",
                            )
                            .let { if (it.contains('.')) it else "$it.html" }
                    if (file != null && file.isFile) {
                        exporter?.saveLocalFile(file, name, "text/html")
                    } else if (text != null) {
                        exporter?.saveText(text, name, "text/html")
                    }
                },
                onOpenOther = { file, text ->
                    val name =
                        FileExport.safeDownloadName(
                                target.path.ifBlank { pageTitle },
                                fallback = "index.html",
                            )
                            .let { if (it.contains('.')) it else "$it.html" }
                    if (file != null && file.isFile) {
                        exporter?.openLocalWithOtherApp(file, "text/html")
                    } else if (text != null) {
                        exporter?.openTextWithOtherApp(
                            "${target.backend}:${target.path}:$pageTitle",
                            text,
                            name,
                            "text/html",
                        )
                    }
                },
                onShare = { file, text ->
                    val name =
                        FileExport.safeDownloadName(
                                target.path.ifBlank { pageTitle },
                                fallback = "index.html",
                            )
                            .let { if (it.contains('.')) it else "$it.html" }
                    if (file != null && file.isFile) {
                        exporter?.shareLocalFile(file, "text/html", pageTitle)
                    } else if (text != null) {
                        exporter?.shareTextAsFile(
                            "${target.backend}:${target.path}:$pageTitle",
                            text,
                            name,
                            "text/html",
                            pageTitle,
                        )
                    }
                },
            )
        },
    ) { scope ->
        when (val current = state) {
            HtmlPreviewState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is HtmlPreviewState.Failed ->
                PageMessage(
                    message = Strings.filePreviewLoadFailed(current.reason),
                    modifier = Modifier.padding(scope.contentPadding),
                ) {
                    ButtonBar(
                        ButtonBarAction(Strings.commonRetry(), role = ButtonRole.Primary) {
                            retryKey += 1
                        },
                    )
                }
            is HtmlPreviewState.Ready -> {
                if (showSource) {
                    if (current.sourceText.isEmpty()) {
                        PageMessage(
                            message = Strings.filePreviewSourceEmpty(),
                            modifier = Modifier.padding(scope.contentPadding),
                        )
                    } else {
                        val truncatedNote =
                            if (current.sourceTruncated) {
                                Strings.fileReadTruncated(
                                    com.dzshzx.zeta.core.formatBytes(current.totalBytes),
                                )
                            } else {
                                null
                            }
                        ArtifactPlainTextBody(
                            lines = current.sourceLines,
                            truncated = truncatedNote,
                            scope = scope,
                            padding = documentPadding(scope.contentPadding),
                            wrapLines = wrapLines,
                            listState = listState,
                            verticalScrollState = verticalScrollState,
                            horizontalScrollState = horizontalScrollState,
                        )
                    }
                } else {
                    val topOffset =
                        (scope.contentPadding.calculateTopPadding() - 12.dp).coerceAtLeast(0.dp)
                    val bottomOffset = scope.contentPadding.calculateBottomPadding()
                    Box(Modifier.fillMaxSize().padding(top = topOffset, bottom = bottomOffset)) {
                        SandboxedHtmlWebView(
                            htmlBytes = current.htmlBytes,
                            htmlFilePath = target.path,
                            backend = target.backend,
                            hub = hub,
                            allowExternalFlag = allowExternalFlag,
                            onWebViewReady = { webViewRef = it },
                            onWebViewDisposed = { webViewRef = null },
                        )
                    }
                }
            }
        }
    }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun SandboxedHtmlWebView(
    htmlBytes: ByteArray,
    htmlFilePath: String,
    backend: String,
    hub: HubBridge?,
    allowExternalFlag: AtomicBoolean,
    onWebViewReady: (WebView) -> Unit,
    onWebViewDisposed: () -> Unit,
) {
    val context = LocalContext.current
    val webViewHolder = remember { arrayOfNulls<WebView>(1) }

    DisposableEffect(Unit) {
        onDispose {
            val wv = webViewHolder[0]
            webViewHolder[0] = null
            onWebViewDisposed()
            if (wv != null) {
                (wv.parent as? ViewGroup)?.removeView(wv)
                wv.stopLoading()
                wv.loadUrl("about:blank")
                wv.clearHistory()
                wv.removeAllViews()
                wv.destroy()
            }
        }
    }

    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { ctx ->
            WebView(ctx).apply {
                webViewHolder[0] = this
                configureSandboxedSettings(this, allowExternalFlag.get())
                CookieManager.getInstance().setAcceptThirdPartyCookies(this, false)
                webViewClient =
                    createSandboxedClient(
                        context = ctx,
                        htmlBytes = htmlBytes,
                        htmlFilePath = htmlFilePath,
                        backend = backend,
                        hub = hub,
                        allowExternalFlag = allowExternalFlag,
                    )
                onWebViewReady(this)
                loadUrl(HtmlPreviewPolicy.ENTRY_URL)
            }
        },
        update = { wv ->
            wv.settings.mixedContentMode =
                if (allowExternalFlag.get()) WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
                else WebSettings.MIXED_CONTENT_NEVER_ALLOW
        },
    )
}

@Suppress("DEPRECATION")
@SuppressLint("SetJavaScriptEnabled")
private fun configureSandboxedSettings(webView: WebView, allowExternal: Boolean) {
    webView.settings.apply {
        allowFileAccess = false
        allowContentAccess = false
        allowFileAccessFromFileURLs = false
        allowUniversalAccessFromFileURLs = false
        javaScriptEnabled = true
        domStorageEnabled = false
        databaseEnabled = false
        setSupportMultipleWindows(false)
        javaScriptCanOpenWindowsAutomatically = false
        setGeolocationEnabled(false)
        setSupportZoom(true)
        builtInZoomControls = true
        displayZoomControls = false
        useWideViewPort = true
        loadWithOverviewMode = true
        isAlgorithmicDarkeningAllowed = true
        mixedContentMode =
            if (allowExternal) WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
            else WebSettings.MIXED_CONTENT_NEVER_ALLOW
    }
}

private fun createSandboxedClient(
    context: Context,
    htmlBytes: ByteArray,
    htmlFilePath: String,
    backend: String,
    hub: HubBridge?,
    allowExternalFlag: AtomicBoolean,
): WebViewClient =
    object : WebViewClient() {
        override fun shouldInterceptRequest(
            view: WebView?,
            request: WebResourceRequest?,
        ): WebResourceResponse? {
            val req = request ?: return forbiddenResponse()
            val decision =
                HtmlPreviewPolicy.decideRequest(
                    url = req.url?.toString().orEmpty(),
                    method = req.method.orEmpty(),
                    htmlFilePath = htmlFilePath,
                    allowExternal = allowExternalFlag.get(),
                )
            return when (decision) {
                HtmlPreviewPolicy.RequestDecision.ServeMainHtml ->
                    WebResourceResponse(
                        "text/html",
                        "utf-8",
                        200,
                        "OK",
                        emptyMap(),
                        ByteArrayInputStream(htmlBytes),
                    )
                is HtmlPreviewPolicy.RequestDecision.ServeAsset -> {
                    val files = hub?.files ?: return notFoundResponse()
                    val assetFile =
                        PreviewFileCache.getOrDownload(
                                context = context,
                                files = files,
                                backend = backend,
                                path = decision.hostPath,
                                limitBytes = MAX_PREVIEW_FILE_BYTES,
                            )
                            .getOrNull() ?: return notFoundResponse()
                    val stream =
                        runCatching { assetFile.inputStream().buffered() }.getOrNull()
                            ?: return notFoundResponse()
                    val encoding = if (isTextualMime(decision.mime)) "utf-8" else null
                    WebResourceResponse(decision.mime, encoding, 200, "OK", emptyMap(), stream)
                }
                HtmlPreviewPolicy.RequestDecision.PassThrough -> null
                HtmlPreviewPolicy.RequestDecision.BlockForbidden -> forbiddenResponse()
            }
        }

        override fun shouldOverrideUrlLoading(
            view: WebView?,
            request: WebResourceRequest?,
        ): Boolean {
            val req = request ?: return true
            val url = req.url?.toString().orEmpty()
            if (!req.isForMainFrame) {
                val sub =
                    HtmlPreviewPolicy.decideRequest(
                        url = url,
                        method = req.method.orEmpty(),
                        htmlFilePath = htmlFilePath,
                        allowExternal = allowExternalFlag.get(),
                    )
                return sub == HtmlPreviewPolicy.RequestDecision.BlockForbidden
            }
            return when (val nav = HtmlPreviewPolicy.decideNavigation(url)) {
                HtmlPreviewPolicy.NavigationDecision.AllowInWebView -> false
                is HtmlPreviewPolicy.NavigationDecision.OpenExternalBrowser -> {
                    try {
                        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(nav.url))
                        if (context !is android.app.Activity) {
                            intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                        context.startActivity(intent)
                    } catch (_: Throwable) {}
                    true
                }
                HtmlPreviewPolicy.NavigationDecision.BlockNavigation -> true
            }
        }
    }

private fun forbiddenResponse(): WebResourceResponse =
    WebResourceResponse(
        "text/plain",
        "utf-8",
        403,
        "Forbidden",
        emptyMap(),
        ByteArrayInputStream(ByteArray(0)),
    )

private fun notFoundResponse(): WebResourceResponse =
    WebResourceResponse(
        "text/plain",
        "utf-8",
        404,
        "Not Found",
        emptyMap(),
        ByteArrayInputStream(ByteArray(0)),
    )

private fun isTextualMime(mime: String): Boolean =
    mime.startsWith("text/") ||
        mime == "image/svg+xml" ||
        mime == "application/json" ||
        mime == "application/javascript"

@Composable
private fun HtmlPreviewTopBarMenu(
    target: HtmlPreviewTarget,
    ready: HtmlPreviewState.Ready?,
    showSource: Boolean,
    wrapLines: Boolean,
    allowExternalResources: Boolean,
    onToggleExternal: () -> Unit,
    onToggleWrap: () -> Unit,
    onSaveLocal: (File?, String?) -> Unit,
    onOpenOther: (File?, String?) -> Unit,
    onShare: (File?, String?) -> Unit,
) {
    val context = LocalContext.current
    val items = buildList {
        add(
            MenuItem(
                text = Strings.filePreviewExternalResources(),
                icon = ZetaIcons.Globe,
                selected = allowExternalResources,
                onClick = onToggleExternal,
            ),
        )
        if (showSource && ready != null) {
            add(
                MenuItem(
                    text = Strings.markdownCopyAll(),
                    icon = MiuixSymbolIcons.Copy,
                    onClick = { copyText(context, "html", ready.sourceText) },
                ),
            )
            add(
                MenuItem(
                    text = Strings.markdownWrapLines(),
                    icon = ZetaIcons.WrapText,
                    selected = wrapLines,
                    onClick = onToggleWrap,
                ),
            )
        }
        if (target.path.isNotBlank()) {
            add(
                MenuItem(
                    text = Strings.chatCopyFilePath(),
                    icon = MiuixSymbolIcons.Copy,
                    onClick = { copyText(context, "path", target.path) },
                ),
            )
        }
        if (ready != null) {
            add(
                MenuItem(
                    text = Strings.fileSaveToDevice(),
                    icon = MiuixSymbolIcons.Download,
                    onClick = { onSaveLocal(ready.cacheFile, ready.sourceText) },
                ),
            )
            add(
                MenuItem(
                    text = Strings.fileOpenWithOtherApp(),
                    icon = MiuixSymbolIcons.File,
                    onClick = { onOpenOther(ready.cacheFile, ready.sourceText) },
                ),
            )
            add(
                MenuItem(
                    text = Strings.chatShare(),
                    icon = MiuixSymbolIcons.Share,
                    onClick = { onShare(ready.cacheFile, ready.sourceText) },
                ),
            )
        }
    }
    if (items.isNotEmpty()) TopBarMoreMenu(listOf(MenuEntry(items = items)))
}

private fun loadHtmlPreview(
    context: Context,
    hub: HubBridge?,
    target: HtmlPreviewTarget,
): HtmlPreviewState {
    var downloadError: Throwable? = null
    val downloadedFile =
        if (target.path.isNotBlank() && hub != null) {
            PreviewFileCache.getOrDownload(
                    context = context,
                    files = hub.files,
                    backend = target.backend,
                    path = target.path,
                    mtime = target.mtime,
                    size = target.size,
                    limitBytes = MAX_PREVIEW_FILE_BYTES,
                )
                .onFailure { downloadError = it }
                .getOrNull()
        } else {
            null
        }

    val htmlBytes: ByteArray
    val cacheFile: File?
    if (downloadedFile != null && downloadedFile.isFile) {
        htmlBytes = downloadedFile.readBytes()
        cacheFile = downloadedFile
    } else {
        val fallback = target.fallbackReadText?.let { runCatching(it).getOrNull() }
        if (fallback == null) {
            val reason =
                downloadError?.message?.takeIf { it.isNotBlank() }
                    ?: downloadError?.javaClass?.simpleName
                    ?: Strings.sshNoResponse()
            return HtmlPreviewState.Failed(reason)
        }
        htmlBytes = fallback.toByteArray(Charsets.UTF_8)
        cacheFile = writeFallbackHtmlCache(context, target, htmlBytes)
    }

    val truncated = htmlBytes.size > MAX_HTML_SOURCE_CHARS
    val sourceText =
        if (!truncated) {
            String(htmlBytes, Charsets.UTF_8)
        } else {
            String(htmlBytes, 0, MAX_HTML_SOURCE_CHARS, Charsets.UTF_8)
        }
    val lines = sourceText.lines().chunked(TEXT_CHUNK_LINES) { it.joinToString("\n") }
    return HtmlPreviewState.Ready(
        htmlBytes = htmlBytes,
        cacheFile = cacheFile,
        sourceText = sourceText,
        sourceLines = lines,
        sourceTruncated = truncated,
        totalBytes = htmlBytes.size.toLong(),
    )
}

private fun writeFallbackHtmlCache(
    context: Context,
    target: HtmlPreviewTarget,
    bytes: ByteArray,
): File? = runCatching {
    val dir = PreviewFileCache.cacheDir(context).apply { mkdirs() }
    val seed = "${target.backend}\u0000${target.path}\u0000${target.title}"
    val digest =
        MessageDigest.getInstance("SHA-256")
            .digest(seed.toByteArray(Charsets.UTF_8))
            .take(12)
            .joinToString("") { "%02x".format(it) }
    val file = File(dir, "html_$digest.html")
    file.writeBytes(bytes)
    file
}
    .getOrNull()
