package com.dzshzx.zeta.ui.chat

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.webkit.RenderProcessGoneDetail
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
import com.dzshzx.zeta.core.BoundedTextRead
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.resolveHtmlAssetPath
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.utf8Prefix
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.applySandboxedWebViewDefaults
import com.dzshzx.zeta.ui.components.destroySandboxedWebView
import com.dzshzx.zeta.ui.components.forbiddenWebResponse
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.markdown.safeLinkUrl
import java.io.ByteArrayInputStream
import java.io.File
import java.net.URI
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
    val localFile: File? = null,
    val fallbackReadText: (() -> BoundedTextRead?)? = null,
)

/** 纯策略判断模块：隔离 WebView 虚拟域资源解析、外部网络请求拦截与外链跳转判定，便于 JVM 单元测试。 */
object HtmlPreviewPolicy {
    const val VIRTUAL_HOST = "zeta-preview.local"
    const val VIRTUAL_DOC_PREFIX = "/__zeta_doc__/"
    const val ENTRY_URL = "https://$VIRTUAL_HOST$VIRTUAL_DOC_PREFIX"

    /** 默认只读放行的常用公共前端库与字体 CDN 主机名白名单（仅 HTTPS GET）。 */
    val ALLOWED_CDN_HOSTS: Set<String> =
        setOf(
            "cdn.jsdelivr.net",
            "cdnjs.cloudflare.com",
            "unpkg.com",
            "www.gstatic.com",
            "fonts.googleapis.com",
            "fonts.gstatic.com",
        )

    private val ALLOWED_CDN_ORIGINS: String = ALLOWED_CDN_HOSTS.joinToString(" ") { "https://$it" }

    val strictHTMLCSP: String =
        "default-src 'self' data: blob:; " +
            "script-src 'self' 'unsafe-inline' 'unsafe-eval' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "style-src 'self' 'unsafe-inline' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "img-src 'self' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "font-src 'self' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "media-src 'self' data: blob:; " +
            "connect-src 'self' data: blob:; " +
            "worker-src 'self' blob:; " +
            "frame-src 'self' data: blob:; " +
            "object-src 'none'; " +
            "base-uri 'self'"

    const val relaxedHTMLCSP: String =
        "default-src 'self' http: https: data: blob:; " +
            "script-src 'self' 'unsafe-inline' 'unsafe-eval' http: https: data: blob:; " +
            "style-src 'self' 'unsafe-inline' http: https: data: blob:; " +
            "img-src 'self' http: https: data: blob:; " +
            "font-src 'self' http: https: data: blob:; " +
            "media-src 'self' http: https: data: blob:; " +
            "connect-src 'self' http: https: data: blob:; " +
            "worker-src 'self' blob:; " +
            "frame-src 'self' http: https: data: blob:; " +
            "object-src 'none'; " +
            "base-uri 'self'"

    const val strictSVGCSP: String =
        "default-src 'none'; " +
            "style-src 'self' 'unsafe-inline' data:; " +
            "img-src 'self' data: blob:; " +
            "font-src 'self' data:; " +
            "script-src 'none'; " +
            "object-src 'none'; " +
            "base-uri 'none'"

    fun htmlCsp(allowExternal: Boolean): String =
        if (allowExternal) relaxedHTMLCSP else strictHTMLCSP

    fun responseHeadersFor(
        decision: RequestDecision,
        allowExternal: Boolean,
    ): Map<String, String> {
        val csp =
            when (decision) {
                RequestDecision.ServeMainHtml -> htmlCsp(allowExternal)
                is RequestDecision.ServeAsset ->
                    if (decision.mime.startsWith("image/svg", ignoreCase = true)) strictSVGCSP
                    else htmlCsp(allowExternal)
                RequestDecision.PassThrough,
                RequestDecision.BlockForbidden -> return emptyMap()
            }
        return mapOf(
            "Content-Security-Policy" to csp,
            "X-Content-Type-Options" to "nosniff",
            "Referrer-Policy" to "no-referrer",
            "Cache-Control" to "no-store",
        )
    }

    fun isAllowedCdnRequest(url: String, method: String): Boolean {
        if (!method.equals("GET", ignoreCase = true)) return false
        val parsed = runCatching { URI(url.trim()) }.getOrNull() ?: return false
        if (!parsed.scheme.equals("https", ignoreCase = true)) return false
        if (parsed.rawUserInfo != null) return false
        if (parsed.port != -1 && parsed.port != 443) return false
        val host = parsed.host?.lowercase().orEmpty()
        return host in ALLOWED_CDN_HOSTS
    }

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
            if (
                scheme != "https" ||
                    !method.equals("GET", ignoreCase = true) ||
                    parsed.rawUserInfo != null ||
                    parsed.port != -1
            ) {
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

        if (allowExternal) return RequestDecision.PassThrough
        if (isAllowedCdnRequest(trimmed, method)) return RequestDecision.PassThrough
        return RequestDecision.BlockForbidden
    }

    fun decideSubframeNavigation(
        url: String,
        method: String,
        htmlFilePath: String,
        allowExternal: Boolean,
    ): NavigationDecision {
        return when (
            decideRequest(
                url = url,
                method = method,
                htmlFilePath = htmlFilePath,
                allowExternal = allowExternal,
            )
        ) {
            RequestDecision.ServeMainHtml,
            is RequestDecision.ServeAsset -> NavigationDecision.AllowInWebView
            // 放行的请求里，没开外部资源时的公共库只供页面引用，不能当子框架打开。
            RequestDecision.PassThrough ->
                if (allowExternal || !isAllowedCdnRequest(url.trim(), method)) {
                    NavigationDecision.AllowInWebView
                } else {
                    NavigationDecision.BlockNavigation
                }
            RequestDecision.BlockForbidden -> NavigationDecision.BlockNavigation
        }
    }

    fun decideNavigation(url: String, userGesture: Boolean): NavigationDecision {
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
        if (!userGesture) return NavigationDecision.BlockNavigation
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

internal fun wrapHtmlFragmentIfNeeded(
    raw: String,
    dark: Boolean,
): String {
    if (hasFullHtmlDocument(raw)) return raw
    val scheme = if (dark) "dark" else "light"
    val bg = if (dark) "#121212" else "#ffffff"
    val fg = if (dark) "#ececec" else "#1a1a1a"
    val muted = if (dark) "#a0a0a0" else "#666666"
    val border = if (dark) "#2c2c2e" else "#e5e5ea"
    return buildString(raw.length + 320) {
        append("<!doctype html>\n<html>\n<head>\n")
        append("<meta charset=\"utf-8\">\n")
        append("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
        append("<style>:root{color-scheme:")
        append(scheme)
        append(";--bg:")
        append(bg)
        append(";--fg:")
        append(fg)
        append(";--muted:")
        append(muted)
        append(";--border:")
        append(border)
        append(";}html,body{margin:0;padding:12px;background:")
        append(bg)
        append(";color:")
        append(fg)
        append(
            ";font-family:system-ui,-apple-system,sans-serif;box-sizing:border-box;}img,svg,canvas{max-width:100%;height:auto;}</style>\n",
        )
        append("</head>\n<body>\n")
        append(raw)
        append("\n</body>\n</html>")
    }
}

private val FullHtmlDocumentRegex =
    Regex(
        """(?i)^\uFEFF?\s*(?:<!--[\s\S]*?-->\s*)*(?:<\?xml[\s\S]*?\?>\s*)*(?:<!doctype\s+html\b|<html(?=[\s>]))""",
    )

private const val FULL_DOCUMENT_PROBE_BYTES = 16 * 1024

private fun hasFullHtmlDocument(raw: String): Boolean {
    return FullHtmlDocumentRegex.containsMatchIn(raw.take(4096))
}

private sealed interface HtmlPreviewState {
    data object Loading : HtmlPreviewState

    data class Failed(val reason: String) : HtmlPreviewState

    class Ready(
        val htmlBytes: ByteArray,
        val cacheFile: File,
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

    val dark = top.yukonga.miuix.kmp.theme.MiuixTheme.colorScheme.isDark
    val state by
        produceState<HtmlPreviewState>(
            HtmlPreviewState.Loading,
            target.backend,
            target.path,
            target.mtime,
            target.size,
            target.localFile,
            dark,
            retryKey,
        ) {
            value = HtmlPreviewState.Loading
            value = withContext(Dispatchers.IO) { loadHtmlPreview(context, hub, target, dark) }
        }

    var rendererGone by remember(state) { mutableStateOf(false) }
    val ready = state as? HtmlPreviewState.Ready
    val listState = rememberLazyListState()
    val horizontalScrollState = rememberScrollState()
    val scrolled by
        remember(ready, showSource, listState) {
            androidx.compose.runtime.derivedStateOf {
                ready != null && showSource && listState.canScrollBackward
            }
        }

    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val name =
        remember(target.path, pageTitle) {
            FileExport.safeDownloadName(target.path.ifBlank { pageTitle }, fallback = "index.html")
                .let { if (it.contains('.')) it else "$it.html" }
        }
    val subtitle =
        when {
            ready == null -> ""
            showSource -> Strings.filePreviewModeSource()
            allowExternalResources -> Strings.filePreviewExternalAllowed()
            else -> Strings.filePreviewExternalCdnOnly()
        }

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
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
            FilePreviewMenu {
                toggle(
                    Strings.filePreviewExternalResources(),
                    ZetaIcons.Globe,
                    allowExternalResources,
                ) {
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
                }
                if (showSource && ready != null) {
                    copyAll("html", ready.sourceText)
                    wrapToggle(wrapLines) { setWrapLines(!wrapLines) }
                }
                copyPath(target.path)
                if (ready != null) {
                    val file = ready.cacheFile
                    export(
                        onSaveLocal = { exporter?.saveLocalFile(file, name, "text/html") },
                        onOpenOther = { exporter?.openLocalWithOtherApp(file, "text/html") },
                        onShare = { exporter?.shareLocalFile(file, "text/html", pageTitle) },
                    )
                }
            }
        },
    ) { scope ->
        when (val current = state) {
            HtmlPreviewState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is HtmlPreviewState.Failed ->
                FilePreviewFailure(
                    message = Strings.filePreviewLoadFailed(current.reason),
                    modifier = Modifier.padding(scope.contentPadding),
                    onRetry = { retryKey += 1 },
                )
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
                            horizontalScrollState = horizontalScrollState,
                            languageHint = "html",
                        )
                    }
                } else if (rendererGone) {
                    FilePreviewFailure(
                        message = Strings.filePreviewRendererGone(),
                        modifier = Modifier.padding(scope.contentPadding),
                        onRetry = { retryKey += 1 },
                    )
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
                            onRendererGone = { rendererGone = true },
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
    onRendererGone: () -> Unit,
) {
    val context = LocalContext.current
    val webViewHolder = remember { arrayOfNulls<WebView>(1) }

    DisposableEffect(Unit) {
        onDispose {
            val wv = webViewHolder[0]
            webViewHolder[0] = null
            onWebViewDisposed()
            destroySandboxedWebView(wv)
        }
    }

    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { ctx ->
            WebView(ctx).apply {
                webViewHolder[0] = this
                configureSandboxedSettings(this, allowExternalFlag.get())
                webViewClient =
                    createSandboxedClient(
                        context = ctx,
                        htmlBytes = htmlBytes,
                        htmlFilePath = htmlFilePath,
                        backend = backend,
                        hub = hub,
                        allowExternalFlag = allowExternalFlag,
                        onRendererGone = onRendererGone,
                    )
                onWebViewReady(this)
                loadUrl(HtmlPreviewPolicy.ENTRY_URL)
            }
        },
    )
}

@SuppressLint("SetJavaScriptEnabled")
private fun configureSandboxedSettings(webView: WebView, allowExternal: Boolean) {
    applySandboxedWebViewDefaults(webView, allowMixedContent = allowExternal)
    webView.settings.apply {
        setSupportZoom(true)
        builtInZoomControls = true
        displayZoomControls = false
        useWideViewPort = true
        loadWithOverviewMode = true
        isAlgorithmicDarkeningAllowed = true
    }
}

private fun createSandboxedClient(
    context: Context,
    htmlBytes: ByteArray,
    htmlFilePath: String,
    backend: String,
    hub: HubBridge?,
    allowExternalFlag: AtomicBoolean,
    onRendererGone: () -> Unit,
): WebViewClient =
    object : WebViewClient() {
        // 不处理的话，渲染进程崩溃或被系统回收时整个应用会跟着退出；WebView 随页面换成失败提示一起销毁
        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            onRendererGone()
            return true
        }

        override fun shouldInterceptRequest(
            view: WebView?,
            request: WebResourceRequest?,
        ): WebResourceResponse? {
            val req = request ?: return forbiddenWebResponse()
            val allowExternal = allowExternalFlag.get()
            val decision =
                HtmlPreviewPolicy.decideRequest(
                    url = req.url?.toString().orEmpty(),
                    method = req.method.orEmpty(),
                    htmlFilePath = htmlFilePath,
                    allowExternal = allowExternal,
                )
            return when (decision) {
                HtmlPreviewPolicy.RequestDecision.ServeMainHtml ->
                    WebResourceResponse(
                        "text/html",
                        "utf-8",
                        200,
                        "OK",
                        HtmlPreviewPolicy.responseHeadersFor(decision, allowExternal),
                        ByteArrayInputStream(htmlBytes),
                    )
                is HtmlPreviewPolicy.RequestDecision.ServeAsset -> {
                    val files = hub?.files ?: return notFoundResponse()
                    val stream =
                        runCatching {
                            val dir = PreviewFileCache.cacheDir(context).apply { mkdirs() }
                            val file = File.createTempFile("asset-", ".tmp", dir)
                            try {
                                val bytes =
                                    files
                                        .download(
                                            backend,
                                            decision.hostPath,
                                            file,
                                            MAX_PREVIEW_FILE_BYTES,
                                            document = htmlFilePath,
                                        )
                                        .getOrThrow()
                                check(file.length() == bytes)
                                file.inputStream().buffered()
                            } finally {
                                // 打开的文件描述符保持有效，流关闭时回收文件。
                                file.delete()
                            }
                        }
                            .getOrNull() ?: return notFoundResponse()
                    val encoding = if (isTextualMime(decision.mime)) "utf-8" else null
                    WebResourceResponse(
                        decision.mime,
                        encoding,
                        200,
                        "OK",
                        HtmlPreviewPolicy.responseHeadersFor(decision, allowExternal),
                        stream,
                    )
                }
                HtmlPreviewPolicy.RequestDecision.PassThrough -> null
                HtmlPreviewPolicy.RequestDecision.BlockForbidden -> forbiddenWebResponse()
            }
        }

        override fun shouldOverrideUrlLoading(
            view: WebView?,
            request: WebResourceRequest?,
        ): Boolean {
            val req = request ?: return true
            val url = req.url?.toString().orEmpty()
            if (!req.isForMainFrame) {
                return HtmlPreviewPolicy.decideSubframeNavigation(
                    url = url,
                    method = req.method.orEmpty(),
                    htmlFilePath = htmlFilePath,
                    allowExternal = allowExternalFlag.get(),
                ) == HtmlPreviewPolicy.NavigationDecision.BlockNavigation
            }
            return when (val nav = HtmlPreviewPolicy.decideNavigation(url, req.hasGesture())) {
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

private fun loadHtmlPreview(
    context: Context,
    hub: HubBridge?,
    target: HtmlPreviewTarget,
    dark: Boolean,
): HtmlPreviewState {
    var downloadError: Throwable? = null
    val downloadedFile =
        PreviewFileCache.localOrDownload(
                context = context,
                files = hub?.files?.takeIf { target.path.isNotBlank() },
                localFile = target.localFile,
                backend = target.backend,
                path = target.path,
                mtime = target.mtime,
                size = target.size,
            )
            ?.onFailure { downloadError = it }
            ?.getOrNull()

    val downloaded = downloadedFile?.let { file ->
        runCatching { file.readBytes() }.onFailure { downloadError = it }.getOrNull()
    }
    val rawHtmlBytes: ByteArray
    val cacheFile: File
    if (downloaded != null) {
        rawHtmlBytes = downloaded
        cacheFile = downloadedFile
    } else {
        val fallback =
            target.fallbackReadText?.let { runCatching(it).getOrNull() }
                ?: return HtmlPreviewState.Failed(
                    downloadError?.let(::errorReason) ?: Strings.sshNoResponse(),
                )
        rawHtmlBytes = fallback.text.toByteArray(Charsets.UTF_8)
        cacheFile =
            PreviewFileCache.newFile(PreviewFileCache.cacheDir(context), "preview-", ".html") {
                    it.writeBytes(rawHtmlBytes)
                }
                .getOrElse {
                    return HtmlPreviewState.Failed(it.message ?: Strings.chatSaveFailed())
                }
    }
    val sourceLimit = HubFileOps.DEFAULT_TEXT_READ_BYTES.toInt()
    val truncated = rawHtmlBytes.size > sourceLimit
    val sourceText = utf8Prefix(rawHtmlBytes, sourceLimit)
    // 完整网页直接用原字节；判断只看开头 4096 个字符，最多占 12 KiB。
    val renderBytes =
        if (hasFullHtmlDocument(utf8Prefix(rawHtmlBytes, FULL_DOCUMENT_PROBE_BYTES))) rawHtmlBytes
        else
            wrapHtmlFragmentIfNeeded(String(rawHtmlBytes, Charsets.UTF_8), dark)
                .toByteArray(Charsets.UTF_8)
    val lines = sourceText.lines()
    return HtmlPreviewState.Ready(
        htmlBytes = renderBytes,
        cacheFile = cacheFile,
        sourceText = sourceText,
        sourceLines = lines,
        sourceTruncated = truncated,
        totalBytes = rawHtmlBytes.size.toLong(),
    )
}
