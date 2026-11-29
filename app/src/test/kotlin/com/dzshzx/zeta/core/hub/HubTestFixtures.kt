package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.TestHelper
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File

// hub 测试共用的夹具：zeta-hub 程序路径、假资产目录、真实 zeta-hub 客户端与主机公钥探测。

/** Gradle 测试任务编出的 `zeta-hub`（路径经 `zeta.programs.zeta-hub` 传入）。 */
internal fun hubBinary(): File =
    File(
        checkNotNull(System.getProperty("zeta.programs.zeta-hub")) {
            "测试任务没有传 zeta.programs.zeta-hub（见 app/build.gradle.kts）"
        },
    )

/** 在 [tempDir] 下提取一套假资产（每个文件都是打印自身名字的脚本），返回资产目录。 */
internal fun fakeHubAssets(tempDir: File, stamp: String): File =
    HubAssets.extract(
        targetDir = File(tempDir, HubAssets.DIR_NAME),
        stamp = stamp,
        openAsset = { name -> "#!/bin/sh\necho $name\n".toByteArray().inputStream() },
    )

/** 把 zeta-helper（[withClaudeSwitch] 时再加 claude-switch）两种架构的资产都指向本机构建的那一份。 */
internal fun realHelperAssets(withClaudeSwitch: Boolean = false): Map<String, String> = buildMap {
    val helper = TestHelper.binary.path
    put("zeta-helper/linux-amd64", helper)
    put("zeta-helper/linux-arm64", helper)
    if (withClaudeSwitch) {
        val switch = TestHelper.claudeSwitchBinary.path
        put("claude-switch/linux-amd64", switch)
        put("claude-switch/linux-arm64", switch)
    }
}

/** 用真实 `zeta-hub` 构造客户端：中文界面、UTC 时区、不跟踪运行中的会话。 */
internal fun realHubClient(
    key: SshKey,
    assetsDir: File,
    dir: File,
    device: String,
    assetFiles: Map<String, String> = emptyMap(),
    autoRestart: Boolean = true,
): ZetaHubClient =
    ZetaHubClient(
        ownKey = { key },
        keyStore = MemorySshKeyStore(),
        initConfig = {
            HubInitConfig(
                dir = dir.path,
                device = device,
                lang = "zh-Hans",
                assetsDir = assetsDir.path,
                assetFiles = assetFiles,
                timeZone = "UTC",
                trackRunning = false,
            )
        },
        autoRestart = autoRestart,
        program = ::hubBinary,
    )

/** 起一个临时 `zeta-hub` 探测 [target] 的主机公钥；[track] 登记这个客户端，供测试收尾时关掉。 */
internal fun probeHubHostKey(
    key: SshKey,
    assetsDir: File,
    tempDir: File,
    target: String,
    track: (ZetaHubClient) -> Unit,
): String {
    val probeClient =
        realHubClient(
                key = key,
                assetsDir = assetsDir,
                dir = File(tempDir, "probe-${System.nanoTime()}").apply { mkdirs() },
                device = "Pixel-Probe",
                autoRestart = false,
            )
            .also(track)
    val reply =
        probeClient.probeCandidates(
            target = target,
            command = "echo ok",
            linuxName = "zeta-test",
            timeZone = "UTC",
            trustedHostKeys = emptyList(),
        )
    val hostKey = checkNotNull(reply.hostKey) { "probe hostKey failed: ${reply.problem}" }
    probeClient.shutdown()
    return hostKey
}
