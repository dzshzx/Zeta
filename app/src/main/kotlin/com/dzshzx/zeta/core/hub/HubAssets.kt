package com.dzshzx.zeta.core.hub

import android.content.Context
import com.dzshzx.zeta.BuildConfig
import java.io.File
import java.io.InputStream
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.util.UUID

/**
 * 把 APK `assets/` 中供 `zeta-hub` 使用的外部资产（`zeta-helper`、`claude-switch` 双架构二进制与托管脚本
 * `zeta_host.sh`）按版本戳原子提取到应用私有目录 `files/hub-assets/`。
 *
 * `zeta-hub` 在 Android 上使用 `-tags "no_embed_assets no_mathtex"` 构建，不把资产编进二进制，启动 `init` 时经
 * `assets_dir` 直接读取这里提取出的目录；同一版本（版本戳一致且必需文件齐全）跳过重复拷贝。
 */
object HubAssets {
    /** 私有目录 `files/` 下存放提取资产的子目录名。 */
    const val DIR_NAME = "hub-assets"

    /** 记录当前已提取资产所属版本的标记文件名。 */
    const val STAMP_FILE = ".stamp"

    /** `zeta-hub` 运行期经 `hub/assets` 读取的标准资产清单。 */
    val DEFAULT_ASSETS: List<String> =
        listOf(
            "zeta-helper/linux-arm64",
            "zeta-helper/linux-amd64",
            "claude-switch/linux-arm64",
            "claude-switch/linux-amd64",
            "zeta_host.sh",
        )

    private val extractLock = Any()

    /** 把 APK `assets/` 中的必需资产提取到 `context.filesDir/hub-assets`，返回该目录。 */
    fun extract(context: Context): File =
        extract(
            targetDir = File(context.filesDir, DIR_NAME),
            stamp = appStamp(context),
            openAsset = { name -> context.assets.open(name) },
            assetNames = DEFAULT_ASSETS,
        )

    /** 把 [assetNames] 原子提取到 [targetDir]。当 [targetDir] 下的版本戳文件与 [stamp] 一致且所有目标文件均存在且非空时，跳过拷贝。 */
    fun extract(
        targetDir: File,
        stamp: String,
        openAsset: (String) -> InputStream,
        assetNames: List<String> = DEFAULT_ASSETS,
    ): File {
        require(stamp.isNotBlank()) { "HubAssets stamp must not be blank" }
        val validated = assetNames.map(::validateAssetName)
        synchronized(extractLock) {
            if (isUpToDate(targetDir, stamp, validated)) {
                return targetDir
            }
            if (!targetDir.exists() && !targetDir.mkdirs()) {
                error("failed to create hub assets dir: ${targetDir.path}")
            }
            for (name in validated) {
                val dest = File(targetDir, name)
                openAsset(name).use { input -> writeAtomically(dest, input) }
            }
            writeAtomically(
                File(targetDir, STAMP_FILE),
                stamp.toByteArray(Charsets.UTF_8).inputStream(),
            )
            return targetDir
        }
    }

    /** 当前安装 APK 的版本戳：结合版本号与安装更新时间，覆盖重装同提交 debug 包也能触发更新。 */
    fun appStamp(context: Context): String {
        val pkg = runCatching {
            context.packageManager.getPackageInfo(context.packageName, 0)
        }
            .getOrNull()
        val fallback = "${BuildConfig.VERSION_CODE}:${BuildConfig.VERSION_NAME}"
        if (pkg == null) return fallback
        return "${pkg.longVersionCode}:${pkg.versionName.orEmpty()}:${pkg.lastUpdateTime}"
    }

    private fun isUpToDate(targetDir: File, stamp: String, assetNames: List<String>): Boolean {
        val stampFile = File(targetDir, STAMP_FILE)
        if (!stampFile.isFile) return false
        val current = runCatching { stampFile.readText(Charsets.UTF_8).trim() }.getOrNull()
        if (current != stamp) return false
        return assetNames.all { name ->
            val file = File(targetDir, name)
            file.isFile && file.length() > 0L
        }
    }

    private fun validateAssetName(raw: String): String {
        val normalized = raw.trim()
        require(
            normalized.isNotEmpty() &&
                !normalized.startsWith("/") &&
                '\\' !in normalized &&
                normalized.split('/').none { it.isEmpty() || it == "." || it == ".." },
        ) {
            "invalid asset name: $raw"
        }
        return normalized
    }

    private fun writeAtomically(dest: File, input: InputStream) {
        val parent = dest.parentFile ?: error("missing parent dir for ${dest.path}")
        if (!parent.exists() && !parent.mkdirs()) {
            error("failed to create asset parent dir: ${parent.path}")
        }
        val tmp = File(parent, ".${dest.name}.tmp.${UUID.randomUUID()}")
        try {
            tmp.outputStream().use { out ->
                input.copyTo(out)
                out.flush()
            }
            moveReplacing(tmp, dest)
        } finally {
            if (tmp.exists()) tmp.delete()
        }
    }

    private fun moveReplacing(source: File, target: File) {
        runCatching {
            Files.move(
                source.toPath(),
                target.toPath(),
                StandardCopyOption.REPLACE_EXISTING,
                StandardCopyOption.ATOMIC_MOVE,
            )
        }
            .onFailure {
                Files.move(source.toPath(), target.toPath(), StandardCopyOption.REPLACE_EXISTING)
            }
    }
}
