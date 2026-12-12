# 发版与密钥运维

正式版（`com.dzshzx.zeta`）只经 GitHub Actions（`.github/workflows/release.yml`）发布纯 `vX.Y.Z` tag；本机不构建正式版、不打 tag。资产与 `update.json` 结构见 `tools/release/package.go`（以后只增字段不改旧字段）。

## 发版命令

在任意目录执行，发的是远端 `master` 最新提交：

```sh
gh workflow run release.yml --repo dzshzx/Zeta --ref master -f bump=patch   # 用户要求才改成 bump=minor 或 major
```

按需在命令末尾加输入：

- `-f gate=true`：发版前先跑全量检查（`ci.yml`），没过就不发布。
- `-f dry_run=true`：只构建、签名并核对，不打 tag、不发布。
- `-f hosted_gate=true`：本机 runner 不在线时加。不加时构建等本机 runner 上线才开始。先用 `gh api repos/dzshzx/Zeta/actions/runners --jq '.runners[] | [.name, .status] | @tsv'` 查：有登记的 runner 且全部是 `offline` 才算不在线。

`gh workflow run` 打印这次运行的网址，末尾的数字是运行编号。日常发版只确认运行成功、版本号符合预期、附件齐全，不下载 APK 或 MSI。

```sh
gh run watch <运行编号> --repo dzshzx/Zeta --exit-status
gh release view --repo dzshzx/Zeta --json tagName,url,assets --jq '.tagName, .url, (.assets[] | [.name, .state, .size] | @tsv)'
```

附件应包含本版 APK 和 MSI、各自的 `.sha256`、`update.json` 和 `update.json.sig`、Linux amd64 和 arm64 两份 zeta-helper 压缩包。每个附件的状态应为 `uploaded`，大小应大于零。

运行失败时，用 `gh run view <运行编号> --repo dzshzx/Zeta --log-failed` 看失败的 job，修好后用同一条命令重跑。头提交上已有 tag 但 Release 没发布时，重跑沿用这个版本续发。两次发版按 `concurrency` 排队，同一个提交已发过版时第二次在 `version` 一步失败，不会重复发布。

已发布的 tag 不移动、不删除、不复用；发版后出问题向前修并发下一个 patch。

## 签名

- 正式版只签 APK Signature Scheme v3（禁用 v1/v2/v4，因 minSdk 35 且 v1/v2 轮换需每次携带旧私钥），附 `release/lineage.bin`（让 v0.7.0 及更早调试签名包可直接覆盖升级，且不给旧证书回滚权）。AGP 不支持 lineage，由 `go -C tools/release run . sign` 调 `apksigner` 签。

### 生成正式发版密钥

维护者本机一次性执行，口令用 `read -rs` 读入环境变量（不进 shell 历史与进程参数）：

1. 先设 `umask 077 && work=$(mktemp -d)`；用 `keytool -genkeypair -keystore "$work/zeta-release.p12" -storetype PKCS12 -storepass:env ZETA_RELEASE_STORE_PASSWORD -alias zeta-release -keyalg RSA -keysize 4096 -validity 18250 -dname "CN=Zeta"` 生成新密钥。
2. `apksigner rotate --out release/lineage.bin --old-signer ... --ks-pass env:OLD_PASS --new-signer ... --ks-pass env:ZETA_RELEASE_STORE_PASSWORD`（再轮换时加 `--in release/lineage.bin`）。
3. 将 `apksigner lineage --in release/lineage.bin --print-certs` 输出的新 SHA-256 追加到 `release/signing-certs.txt`。
4. 本地 `go -C tools/release run . sign` / `verify` 验证后提交 `release/lineage.bin` 与 `release/signing-certs.txt`。
5. 在 GitHub 上将 environment `release` 的部署分支限定为仅 `master`（`custom_branch_policies: true` + `deployment-branch-policies` 添加 `master`），更新 Secrets：`ZETA_RELEASE_KEYSTORE_BASE64`、`ZETA_RELEASE_KEY_ALIAS`、`ZETA_RELEASE_STORE_PASSWORD`、`ZETA_RELEASE_KEY_PASSWORD`；私钥与口令存密码管理器后立即 `rm -rf "$work"`。

## 更新清单的签名

- 桌面版依赖内置公钥验签 `update.json`（手机版靠 APK 证书验签不读它）。
- 生成/轮换：`umask 077 && work=$(mktemp -d)` 下用 `openssl genpkey -algorithm ed25519` 生成密钥；PKCS8 DER 尾 32 字节（`openssl pkey -outform DER | tail -c 32 | base64 -w0`）写入 Secret `ZETA_UPDATE_SIGNING_KEY`，公钥 DER 尾 32 字节（`openssl pkey -pubout -outform DER | tail -c 32 | base64 -w0`）同步更新 `release/update-signing.pub` 与 `windows/internal/update/signature.go` 的 `releaseKey`，完成后 `rm -rf "$work"`。换钥后已装旧桌面版需手动安装一次新 MSI。

## 排障与人工核对

- **签名/打包报证书或公钥不匹配**：Secret 与 `release/` 文件不是同一套；切勿只改仓内公钥了事（会破坏旧桌面版验签）。
- 仅在下载异常或发版流程变更后，按需下载受影响的安装包核验。核对 Android 版时单独使用空目录，里面不能放 MSI。

  ```sh
  gh release download vX.Y.Z --repo dzshzx/Zeta --dir <空目录> --pattern 'Zeta-v*.apk' --pattern 'Zeta-v*.apk.sha256' --pattern update.json && go -C tools/release run . check-download -dir <空目录>
  ```
- **模拟器试测应用内更新**：测试版可用 `vd prefs-set updateDevManifest=http://10.0.2.2:<端口>/update.json updateDevCert=<调试证书SHA256>`（`BuildConfig.TEST_BUILD` 守门，正式版 R8 裁剪）。
