package com.dzshzx.zeta.ui.markdown

import android.annotation.SuppressLint
import android.content.Context
import android.util.Base64
import android.view.View
import android.webkit.JavascriptInterface
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.annotation.Keep
import androidx.collection.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.SvgDecoder
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.applySandboxedWebViewDefaults
import com.dzshzx.zeta.ui.components.destroySandboxedWebView
import com.dzshzx.zeta.ui.components.forbiddenWebResponse
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import java.security.MessageDigest
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 单张离线渲染完成的 Mermaid 图表位图与带主题背景的 SVG 导出字节。 */
@Immutable
internal class RenderedMermaidDiagram(
    val cacheKey: String,
    val bitmap: ImageBitmap,
    val exportBytes: ByteArray,
)

internal sealed interface MermaidRenderResult {
    data object Loading : MermaidRenderResult

    data class Ready(val diagram: RenderedMermaidDiagram) : MermaidRenderResult

    data class Failed(val reason: String, val transient: Boolean = false) : MermaidRenderResult
}

internal fun interface MermaidRenderer {
    suspend fun render(context: Context, code: String, dark: Boolean): MermaidRenderResult
}

/** 供离线渲染与测试替换的 Mermaid 渲染入口。 */
internal object MermaidEngine {
    internal const val VIRTUAL_HOST = "zeta-mermaid.local"
    internal const val ENTRY_URL = "https://$VIRTUAL_HOST/"
    internal const val SCRIPT_URL = "https://$VIRTUAL_HOST/mermaid.min.js"
    internal const val ASSET_PATH = "mermaid/mermaid.min.js"
    internal const val JS_BRIDGE_NAME = "ZetaMermaid"
    internal const val MIN_RASTER_EDGE_PX = 1024
    internal const val MAX_RASTER_EDGE_PX = 2048

    private const val CACHE_MAX_BYTES = 32 * 1024 * 1024
    private const val WEBVIEW_IDLE_RELEASE_MS = 30_000L

    /**
     * 按当前视口宽度计算 Mermaid SVG 栅格化边长（2x 像素密度且封顶于 [MIN_RASTER_EDGE_PX]..[MAX_RASTER_EDGE_PX]），避免窄屏过度分配
     * GPU 位图显存。
     */
    internal fun resolveRasterEdgePx(viewportWidthPx: Int): Int {
        if (viewportWidthPx <= 0) return MAX_RASTER_EDGE_PX
        return (viewportWidthPx * 2).coerceIn(MIN_RASTER_EDGE_PX, MAX_RASTER_EDGE_PX)
    }

    @Keep
    internal class ZetaMermaidBridge(
        private val pending: ConcurrentHashMap<String, CompletableDeferred<String>>,
    ) {
        @Keep
        @JavascriptInterface
        fun onRendered(requestId: String, resultJson: String) {
            pending.remove(requestId)?.complete(resultJson)
        }
    }

    @Volatile var overrideRenderer: MermaidRenderer? = null

    private val cache =
        object : LruCache<String, MermaidRenderResult>(CACHE_MAX_BYTES) {
            override fun sizeOf(key: String, value: MermaidRenderResult): Int {
                val ready = value as? MermaidRenderResult.Ready ?: return 1024
                val bmp = ready.diagram.bitmap
                val bitmapBytes = bmp.width.toLong() * bmp.height.toLong() * 4L
                val total = bitmapBytes + ready.diagram.exportBytes.size.toLong()
                return total.coerceIn(1024L, Int.MAX_VALUE.toLong()).toInt()
            }
        }
    private val renderMutex = Mutex()
    private val json = Json { ignoreUnknownKeys = true }
    private val idleScope by lazy { CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate) }
    private val pendingRenders = ConcurrentHashMap<String, CompletableDeferred<String>>()
    private val bridge = ZetaMermaidBridge(pendingRenders)
    private val requestSeq = AtomicLong(0L)

    @Volatile private var webView: WebView? = null
    private var readyDeferred: CompletableDeferred<Boolean>? = null
    private var idleReleaseJob: Job? = null

    internal fun harnessHtmlForTest(): String = HARNESS_HTML

    fun clearCache() {
        cache.evictAll()
    }

    /** 主动销毁离屏 WebView 实例并重置就绪态，避免长时间驻留内存或超时后死锁。 */
    internal fun resetWebViewOnMain() {
        idleReleaseJob?.cancel()
        idleReleaseJob = null
        val wv = webView
        webView = null
        readyDeferred?.complete(false)
        readyDeferred = null
        val snapshot = pendingRenders.keys.toList()
        for (reqId in snapshot) {
            pendingRenders.remove(reqId)?.cancel()
        }
        destroySandboxedWebView(wv)
    }

    private fun scheduleIdleRelease() {
        idleReleaseJob?.cancel()
        idleReleaseJob = idleScope.launch {
            delay(WEBVIEW_IDLE_RELEASE_MS)
            // 下一次渲染在锁内取消这个任务，拿到锁就说明期间没有新的渲染。
            renderMutex.withLock {
                idleReleaseJob = null
                resetWebViewOnMain()
            }
        }
    }

    fun cacheKey(
        code: String,
        dark: Boolean,
        backgroundArgb: Int = android.graphics.Color.WHITE,
        edgePx: Int = MAX_RASTER_EDGE_PX,
    ): String {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(if (dark) 1 else 0)
        digest.update((backgroundArgb ushr 24).toByte())
        digest.update((backgroundArgb ushr 16).toByte())
        digest.update((backgroundArgb ushr 8).toByte())
        digest.update(backgroundArgb.toByte())
        if (edgePx != MAX_RASTER_EDGE_PX) {
            digest.update((edgePx ushr 8).toByte())
            digest.update(edgePx.toByte())
        }
        digest.update(code.toByteArray(Charsets.UTF_8))
        return "mermaid:" + digest.digest().toHexString()
    }

    /** 已经渲染过的图，没有时为 null；供界面首帧直接显示。 */
    fun cached(
        code: String,
        dark: Boolean,
        backgroundArgb: Int,
        edgePx: Int = MAX_RASTER_EDGE_PX,
    ): MermaidRenderResult? =
        if (overrideRenderer != null) null
        else cache.get(cacheKey(code.trim(), dark, backgroundArgb, edgePx))

    suspend fun render(
        context: Context,
        code: String,
        dark: Boolean,
        backgroundArgb: Int = android.graphics.Color.WHITE,
        edgePx: Int = MAX_RASTER_EDGE_PX,
    ): MermaidRenderResult {
        val trimmed = code.trim()
        if (trimmed.isEmpty()) return MermaidRenderResult.Failed("empty")
        overrideRenderer?.let {
            return it.render(context, trimmed, dark)
        }
        val clampedEdge = edgePx.coerceIn(MIN_RASTER_EDGE_PX, MAX_RASTER_EDGE_PX)
        val key = cacheKey(trimmed, dark, backgroundArgb, clampedEdge)
        cache.get(key)?.let {
            return it
        }
        return renderOfflineWebView(
            context.applicationContext,
            key,
            trimmed,
            dark,
            backgroundArgb,
            clampedEdge,
        )
    }

    /** 判断沙盒 Mermaid WebView 请求的放行策略：仅放行虚拟域入口页与本地打包的 `mermaid.min.js`，其余全部 403 拦截。 */
    internal fun isAllowedAssetRequest(url: String): Boolean = url == ENTRY_URL || url == SCRIPT_URL

    /** 给深/浅色 Mermaid SVG 注入显式主题底色矩形，确保预览位图与导出 SVG 在任意主题下清晰可读。 */
    internal fun injectSvgBackground(svg: String, backgroundArgb: Int): String {
        val hex = String.format("#%06x", backgroundArgb and 0xFFFFFF)
        val openIdx = svg.indexOf("<svg", ignoreCase = true)
        if (openIdx < 0) return svg
        val gtIdx = svg.indexOf('>', openIdx)
        if (gtIdx < 0) return svg
        val bgRect =
            "<rect x=\"-500%\" y=\"-500%\" width=\"1000%\" height=\"1000%\" fill=\"$hex\"/>"
        return svg.substring(0, gtIdx + 1) + bgRect + svg.substring(gtIdx + 1)
    }

    private suspend fun renderOfflineWebView(
        appContext: Context,
        key: String,
        code: String,
        dark: Boolean,
        backgroundArgb: Int,
        edgePx: Int,
    ): MermaidRenderResult = renderMutex.withLock {
        cache.get(key)?.let {
            return@withLock it
        }
        idleReleaseJob?.cancel()
        idleReleaseJob = null
        val reqId = "m_${requestSeq.incrementAndGet()}"
        val deferred = CompletableDeferred<String>()
        pendingRenders[reqId] = deferred
        val svgOrError =
            try {
                withTimeoutOrNull(12_000L) {
                    val launched =
                        withContext(Dispatchers.Main) {
                            val wv = ensureWebView(appContext) ?: return@withContext false
                            val reqJson = JsonPrimitive(reqId).toString()
                            val codeJson = JsonPrimitive(code).toString()
                            val theme = if (dark) "dark" else "default"
                            val invokeJs =
                                "window.__zetaStartRender($reqJson, $codeJson, '$theme');"
                            wv.evaluateJavascript(invokeJs, null)
                            true
                        }
                    if (!launched) return@withTimeoutOrNull null
                    runCatching { deferred.await() }.getOrNull()
                }
            } finally {
                pendingRenders.remove(reqId)
                if (webView != null) {
                    scheduleIdleRelease()
                }
            }
        if (svgOrError == null) {
            withContext(Dispatchers.Main) { resetWebViewOnMain() }
            return@withLock MermaidRenderResult.Failed("timeout", transient = true)
        }

        val parsed =
            runCatching { json.parseToJsonElement(svgOrError) as? JsonObject }.getOrNull()
                ?: return@withLock MermaidRenderResult.Failed(
                    "invalid response",
                    transient = true,
                )
        val ok = (parsed["ok"] as? JsonPrimitive)?.booleanOrNull == true
        val result =
            if (!ok) {
                val err = (parsed["error"] as? JsonPrimitive)?.contentOrNull ?: "syntax error"
                MermaidRenderResult.Failed(err, transient = false)
            } else {
                val svg =
                    (parsed["svg"] as? JsonPrimitive)?.contentOrNull?.takeIf { it.isNotBlank() }
                if (svg == null) {
                    MermaidRenderResult.Failed("empty svg", transient = false)
                } else {
                    withContext(Dispatchers.Default) {
                        runCatching {
                            val themedSvg = injectSvgBackground(svg, backgroundArgb)
                            val svgBytes = themedSvg.toByteArray(Charsets.UTF_8)
                            val decoded =
                                SvgDecoder.decodeWithin(
                                    bytes = svgBytes,
                                    edge = edgePx,
                                    backgroundColor = backgroundArgb,
                                )
                            MermaidRenderResult.Ready(
                                RenderedMermaidDiagram(
                                    cacheKey = key,
                                    bitmap = decoded.bitmap.asImageBitmap(),
                                    exportBytes = svgBytes,
                                ),
                            )
                        }
                            .getOrElse { err ->
                                if (err is CancellationException) throw err
                                MermaidRenderResult.Failed(
                                    err.message ?: "decode failed",
                                    transient = false,
                                )
                            }
                    }
                }
            }
        // 不缓存瞬时超时失败，允许后续重试成功；在锁内写入缓存以保证并发相同图表第二次进锁直接命中。
        if (
            result is MermaidRenderResult.Ready ||
                (result is MermaidRenderResult.Failed && !result.transient)
        ) {
            cache.put(key, result)
        }
        result
    }

    @SuppressLint("SetJavaScriptEnabled")
    private suspend fun ensureWebView(appContext: Context): WebView? {
        webView?.let {
            return if (readyDeferred?.await() == true) it else null
        }
        val ready = CompletableDeferred<Boolean>()
        readyDeferred = ready
        val wv = runCatching {
            WebView(appContext).apply {
                setLayerType(View.LAYER_TYPE_SOFTWARE, null)
                layout(0, 0, 1080, 1080)
                applySandboxedWebViewDefaults(this, allowMixedContent = false)
                addJavascriptInterface(bridge, JS_BRIDGE_NAME)
                webViewClient =
                    object : WebViewClient() {
                        override fun shouldInterceptRequest(
                            view: WebView?,
                            request: WebResourceRequest?,
                        ): WebResourceResponse {
                            val url = request?.url?.toString().orEmpty()
                            if (!isAllowedAssetRequest(url)) return forbiddenWebResponse()
                            val entry = url == ENTRY_URL
                            return runCatching {
                                WebResourceResponse(
                                    if (entry) "text/html" else "text/javascript",
                                    "utf-8",
                                    200,
                                    "OK",
                                    emptyMap(),
                                    if (entry) HARNESS_HTML.byteInputStream()
                                    else appContext.assets.open(ASSET_PATH),
                                )
                            }
                                .getOrElse { forbiddenWebResponse() }
                        }

                        override fun shouldOverrideUrlLoading(
                            view: WebView?,
                            request: WebResourceRequest?,
                        ): Boolean = true

                        // 不处理的话，渲染进程崩溃或被系统回收时整个应用会跟着退出
                        override fun onRenderProcessGone(
                            view: WebView,
                            detail: RenderProcessGoneDetail,
                        ): Boolean {
                            if (view === webView) resetWebViewOnMain()
                            else destroySandboxedWebView(view)
                            return true
                        }

                        override fun onPageFinished(view: WebView?, url: String?) {
                            if (url == ENTRY_URL && view === webView) {
                                ready.complete(true)
                            }
                        }
                    }
                loadUrl(ENTRY_URL)
            }
        }
            .getOrNull()
        if (wv == null) {
            ready.complete(false)
            readyDeferred = null
            return null
        }
        webView = wv
        return if (ready.await()) wv else null
    }

    private const val HARNESS_HTML =
        """<!doctype html>
<html>
<head>
<meta charset="utf-8">
<script src="https://zeta-mermaid.local/mermaid.min.js"></script>
<script>
window.__zetaSeq = 0;
window.__zetaStartRender = function(reqId, code, theme) {
  var seq = ++window.__zetaSeq;
  var deliver = function(payload) {
    if (window.ZetaMermaid && window.ZetaMermaid.onRendered) {
      window.ZetaMermaid.onRendered(reqId, JSON.stringify(payload));
    }
  };
  try {
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      theme: theme,
      htmlLabels: false,
      flowchart: { htmlLabels: false }
    });
    mermaid.render("zeta_m_" + seq, code).then(function(res) {
      deliver({ ok: true, svg: res.svg });
    }).catch(function(err) {
      deliver({ ok: false, error: String(err && err.message || err) });
    });
  } catch (e) {
    deliver({ ok: false, error: String(e && e.message || e) });
  }
};
</script>
</head>
<body><div id="stage"></div></body>
</html>"""
}

@Composable
internal fun MermaidBlockView(
    block: MarkdownCodeBlock,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    val bgArgb = colors.surface.toArgb()
    val style = scope.style
    val openViewer = LocalOpenImageViewer.current
    var showSource by rememberSaveable(block.start, block.code.hashCode()) { mutableStateOf(false) }
    // 查到的文字在图表源码里：切到源码才看得见
    val found = currentFindLocation(remember(block) { listOf(listOf(block)) })
    LaunchedEffect(found) { if (found != null) showSource = true }

    val density = LocalDensity.current
    val containerWidthPx = LocalWindowInfo.current.containerSize.width
    val fallbackWidthPx = with(density) { LocalConfiguration.current.screenWidthDp.dp.roundToPx() }
    val rasterEdgePx =
        MermaidEngine.resolveRasterEdgePx(
            if (containerWidthPx > 0) containerWidthPx else fallbackWidthPx,
        )

    val cached =
        remember(block.code, dark, bgArgb, rasterEdgePx) {
            MermaidEngine.cached(block.code, dark, bgArgb, rasterEdgePx)
        }
    val rendered by
        produceState<MermaidRenderResult>(
            MermaidRenderResult.Loading,
            block.code,
            dark,
            bgArgb,
            rasterEdgePx,
        ) {
            if (cached != null) return@produceState
            value = MermaidRenderResult.Loading
            value = MermaidEngine.render(context, block.code, dark, bgArgb, rasterEdgePx)
        }
    val renderState = cached ?: rendered

    // 语法错误或无法渲染时优雅回退为源码框
    if (renderState is MermaidRenderResult.Failed) {
        CodeBlockView(block, scope, modifier)
        return
    }

    if (showSource) {
        CodeBlockView(
            block = block,
            scope = scope,
            modifier = modifier,
            extraHeaderAction = {
                FlatIconButton(
                    icon = MiuixSymbolIcons.MindMap,
                    contentDescription = Strings.markdownMermaidShowDiagram(),
                    size = IconButtonSize.Small,
                    tint = style.secondaryColor,
                    maxTopBleed = 2.dp,
                ) {
                    showSource = false
                }
            },
        )
        return
    }

    Column(modifier.fillMaxWidth().nestedBlock()) {
        NestedCodeCardHeader(
            title = Strings.markdownMermaidTitle(),
            style = style,
            icon = MiuixSymbolIcons.MindMap,
        ) {
            Box(Modifier.width(48.dp), contentAlignment = Alignment.Center) {
                FlatIconButton(
                    icon = ZetaIcons.Code,
                    contentDescription = Strings.markdownMermaidShowSource(),
                    size = IconButtonSize.Small,
                    tint = style.secondaryColor,
                    maxTopBleed = 2.dp,
                ) {
                    showSource = true
                }
            }
            Box(Modifier.width(48.dp), contentAlignment = Alignment.Center) {
                CopyIconButton(
                    text = block.code,
                    size = IconButtonSize.Small,
                    tint = style.secondaryColor,
                    contentDescription = Strings.markdownCopyCode(),
                    maxTopBleed = 2.dp,
                )
            }
        }
        when (val current = renderState) {
            MermaidRenderResult.Loading -> {
                Box(
                    Modifier.fillMaxWidth().height(120.dp).padding(14.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    LoadingPlaceholder(fill = false)
                }
            }
            is MermaidRenderResult.Ready -> {
                val diagram = current.diagram
                val bmp = diagram.bitmap
                val ratio =
                    (bmp.width.toFloat() / bmp.height.coerceAtLeast(1)).coerceIn(0.45f, 3.2f)
                Box(
                    modifier =
                        Modifier.fillMaxWidth()
                            .clickable(enabled = openViewer != null, role = Role.Button) {
                                openViewer?.invoke(
                                    InlineImage(
                                        key = diagram.cacheKey,
                                        base64 =
                                            Base64.encodeToString(
                                                diagram.exportBytes,
                                                Base64.NO_WRAP,
                                            ),
                                    ),
                                )
                            }
                            .padding(12.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Image(
                        bitmap = bmp,
                        contentDescription = Strings.markdownMermaidTitle(),
                        contentScale = ContentScale.Fit,
                        modifier = Modifier.fillMaxWidth().aspectRatio(ratio),
                    )
                }
            }
            is MermaidRenderResult.Failed -> Unit
        }
    }
}
