# 发版与密钥运维

正式版（`com.dzshzx.zeta`）只经 GitHub Actions（`.github/workflows/release.yml`）发布纯 `vX.Y.Z` tag；本机不构建正式版、不打 tag。资产与 `update.json` 结构见 `tools/release/package.go`（以后只增字段不改旧字段）。

## 发版命令

在运维仓 `fleet-state` 执行（始终发远端 `master` 最新提交）：

```sh
tools/rollout/rollout release Zeta                  # 升 patch；用户要求才加 --bump minor
tools/rollout/rollout release Zeta --gate           # 发版前先跑全量检查
tools/rollout/rollout release Zeta --dry-run        # 仅验证构建、签名与核对，不打 tag/发布
```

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
- **核对 Release**：`gh release download vX.Y.Z --repo dzshzx/Zeta --dir <空目录> --pattern 'Zeta-v*.apk' --pattern 'Zeta-v*.apk.sha256' --pattern update.json && go -C tools/release run . check-download -dir <空目录>`。
- **模拟器试测应用内更新**：测试版可用 `vd prefs-set updateDevManifest=http://10.0.2.2:<端口>/update.json updateDevCert=<调试证书SHA256>`（`BuildConfig.TEST_BUILD` 守门，正式版 R8 裁剪）。
