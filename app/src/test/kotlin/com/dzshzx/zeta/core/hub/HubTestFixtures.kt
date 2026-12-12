package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.TestHelper
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File

internal fun hubBinary(): File =
    File(
        checkNotNull(System.getProperty("zeta.programs.zeta-hub")) {
            "测试任务没有传 zeta.programs.zeta-hub（见 app/build.gradle.kts）"
        },
    )

internal fun fakeHubAssets(tempDir: File, stamp: String): File =
    HubAssets.extract(
        targetDir = File(tempDir, HubAssets.DIR_NAME),
        stamp = stamp,
        openAsset = { name -> "#!/bin/sh\necho $name\n".toByteArray().inputStream() },
    )

internal fun realHelperAssets(): Map<String, String> = buildMap {
    val helper = TestHelper.binary.path
    put("zeta-helper/linux-amd64", helper)
    put("zeta-helper/linux-arm64", helper)
}

internal fun realHubClient(
    key: SshKey,
    assetsDir: File,
    dir: File,
    device: String,
    assetFiles: Map<String, String> = emptyMap(),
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
        program = ::hubBinary,
    )
