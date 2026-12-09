# 发版

> 本页说明怎样发版、正式版怎么签名、更新清单、出错后怎么办，以及怎样自己核对一个 Release。

Zeta 的正式版（包名 `com.dzshzx.zeta`）只经 GitHub Release 发布。每个 Release 对应一个纯 `vX.Y.Z` tag，资产是
签好名的 APK、它的校验和，以及应用内检查更新读的 `update.json`。构建、签名和发布都在 GitHub Actions 里做，本机不构建
正式版、不打 tag。

## 发版

发版只有一条命令：维护者运维仓（fleet-state）里的 `rollout release`，它派发 `.github/workflows/release.yml`、等运行结束，
报出最新的 Release。发的总是远端 `master` 的最新提交，不用在 Zeta 的哪个 checkout 里跑。

```sh
tools/rollout/rollout release Zeta                  # 升 patch；用户说了才加 --bump minor
tools/rollout/rollout release Zeta --gate           # 发版前先跑全量检查
tools/rollout/rollout release Zeta --dry-run        # 完整构建、签名、核对，写运行摘要；不打 tag、不发布
```

默认直接构建、发布；用户要求上线时直接执行 `rollout release Zeta`，需要发版前加跑全量检查时传 `--gate`，仅在需要提前验证流程是否走通时用 `--dry-run`。

## 版本号

版本从 git 推出（`tools/version.sh`），不手写。
已发布的 tag 不移动、不删除、不复用；发布后才发现问题时向前修，修好后发下一个 patch。

## 签名

正式版用正式发版密钥签名，只签 APK 签名方案 v3（关掉 v1、v2、v4），并带上签名 lineage `release/lineage.bin`。
v0.7.0 及更早的正式版是用调试密钥（证书 `CN=Android Debug`）签的；lineage 是旧证书给新证书的签名，系统据此认定
新证书接替旧证书，所以已装的旧版直接 `pm install -r` 覆盖升级，不用卸载，数据都在。

- **只签 v3**：minSdk 是 35，所有支持的系统都认 v3。v1、v2 不支持密钥轮换，开着它们时 apksigner 要用 lineage 里
  最老的那把私钥签它们，每次发版都得拿出旧私钥。只签 v3 时每次签名只要新密钥，旧私钥只在生成 lineage 时用一次。
- **v3.0 块**：apksigner 默认把轮换放到 Android 13（API 33）起才认的 v3.1 块，v3.0 块仍用旧密钥签；minSdk 35 不低于
  33，apksigner 直接把新证书和 lineage 写进 v3.0 块，不出 v3.1 块。
- **旧证书作废**：lineage 默认不给旧证书「回滚」能力，装过新签名的版本以后，只用旧证书签的包再也装不上来。
- AGP 的签名配置不支持 lineage，所以 release 构建出的是未签名包，由 `tools/release sign` 调 apksigner 签。

测试版（`com.dzshzx.zeta.dev`）和 debug 包仍用调试密钥签名，不参与发版。

## 生成正式发版密钥

只做一次，由维护者在自己的机器上做。旧私钥（调试密钥）只在第 2 步用到。工作目录用完删掉，口令不进 shell 历史。

```sh
umask 077
work=$(mktemp -d)
read -rs ZETA_RELEASE_STORE_PASSWORD && export ZETA_RELEASE_STORE_PASSWORD   # 新口令
read -rs OLD_PASS && export OLD_PASS                                         # 调试密钥库的口令
bt=$ANDROID_HOME/build-tools/37.0.0                                          # app/build.gradle.kts 的 buildToolsVersion

# 1. 新密钥：RSA 4096，有效期 50 年。PKCS12 的密钥口令就是密钥库口令
keytool -genkeypair -keystore "$work/zeta-release.p12" -storetype PKCS12 -storepass:env ZETA_RELEASE_STORE_PASSWORD \
  -alias zeta-release -keyalg RSA -keysize 4096 -validity 18250 -dname "CN=Zeta"

# 2. lineage：旧证书 → 新证书
"$bt/apksigner" rotate --out release/lineage.bin \
  --old-signer --ks <调试密钥库> --ks-key-alias <调试密钥的别名> --ks-pass env:OLD_PASS \
  --new-signer --ks "$work/zeta-release.p12" --ks-key-alias zeta-release --ks-pass env:ZETA_RELEASE_STORE_PASSWORD

# 3. 登记证书：打印出的第一行应与 release/signing-certs.txt 已登记的调试证书相同，把第二行追加到文件末尾
"$bt/apksigner" lineage --in release/lineage.bin --print-certs | sed -n 's/.*certificate SHA-256 digest: //p'
```

4. 本地试签一次：在一份临时克隆里打上本地 tag、构建，用新密钥签名并核对（`-version-code` 是那个提交的
   `git rev-list --count HEAD`），确认通过后提交 `release/lineage.bin` 和 `release/signing-certs.txt`：

   ```sh
   go -C tools/release run . sign -apk <克隆>/app/build/outputs/apk/release/Zeta-vX.Y.Z.apk \
     -keystore "$work/zeta-release.p12" -alias zeta-release -out "$work/Zeta-vX.Y.Z.apk"
   go -C tools/release run . verify -apk "$work/Zeta-vX.Y.Z.apk" -version X.Y.Z -version-code N
   ```

5. 在 GitHub 上建 environment `release`，部署分支只放 `master`，再设四个 Secrets（见下节）：

   ```sh
   gh api -X PUT repos/dzshzx/Zeta/environments/release --input - <<'EOF'
   {"deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}}
   EOF
   gh api -X POST repos/dzshzx/Zeta/environments/release/deployment-branch-policies -f name=master -f type=branch
   base64 -w0 "$work/zeta-release.p12" | gh secret set ZETA_RELEASE_KEYSTORE_BASE64 --env release --repo dzshzx/Zeta
   printf %s zeta-release | gh secret set ZETA_RELEASE_KEY_ALIAS --env release --repo dzshzx/Zeta
   printf %s "$ZETA_RELEASE_STORE_PASSWORD" | gh secret set ZETA_RELEASE_STORE_PASSWORD --env release --repo dzshzx/Zeta
   printf %s "$ZETA_RELEASE_STORE_PASSWORD" | gh secret set ZETA_RELEASE_KEY_PASSWORD --env release --repo dzshzx/Zeta
   ```

6. 把 `zeta-release.p12` 和口令存进维护者的密码管理器，再 `rm -rf "$work"`。密钥丢了就再也发不出能覆盖升级的版本。

以后要再换密钥时，用 `apksigner rotate --in release/lineage.bin` 在现有 lineage 后面接上新证书，同样追加到
`release/signing-certs.txt`。

## 更新清单的签名

`update.json` 另有一把 Ed25519 密钥签名，和 APK 的签名密钥无关（做法见 `tools/release/updatesig.go`）。手机版不读这个签名：它装之前核对 APK 的签名证书，被换掉的清单指不到别的包。

生成（只做一次，私钥同时存进维护者的密码管理器）：

```sh
umask 077
work=$(mktemp -d)
openssl genpkey -algorithm ed25519 -out "$work/key.pem"
# Ed25519 的 PKCS8 DER 与公钥 DER 最后 32 字节分别是种子和公钥
openssl pkey -in "$work/key.pem" -outform DER | tail -c 32 | base64 -w0 | gh secret set ZETA_UPDATE_SIGNING_KEY --env release --repo dzshzx/Zeta
openssl pkey -in "$work/key.pem" -pubout -outform DER | tail -c 32 | base64 -w0 >release/update-signing.pub; echo >>release/update-signing.pub
```

再把 `signature.go` 的 `releaseKey` 改成 `release/update-signing.pub` 的内容，一起提交，最后 `rm -rf "$work"`。

换钥匙（私钥泄露或丢失时）：照上面重新生成，Secret、`release/update-signing.pub`、`releaseKey` 一起换掉后发版。
已装的桌面版内置的是旧公钥，验不过新清单，要手动下载一次新版的 MSI 装上，之后的应用内更新照常。

## GitHub 上的设置

- environment `release` 的 Secrets：

  | 名字 | 内容 |
  | --- | --- |
  | `ZETA_RELEASE_KEYSTORE_BASE64` | 密钥库文件（PKCS12）的 base64 |
  | `ZETA_RELEASE_KEY_ALIAS` | 密钥库里正式发版密钥的别名 |
  | `ZETA_RELEASE_STORE_PASSWORD` | 密钥库的口令 |
  | `ZETA_RELEASE_KEY_PASSWORD` | 密钥的口令（PKCS12 时与密钥库口令相同） |
  | `ZETA_UPDATE_SIGNING_KEY` | 签 `update.json` 的 Ed25519 私钥：32 字节种子的标准 base64（见「更新清单的签名」） |

## Release 的资产

资产清单见 `tools/release/package.go` 的 `assetNames`。`update.json` 是一个 JSON 对象，最新版的固定地址是
`https://github.com/dzshzx/Zeta/releases/latest/download/update.json`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `versionCode` | 整数 | 包的 versionCode，比已装的大才是新版本 |
| `versionName` | 字符串 | `X.Y.Z` |
| `tag` | 字符串 | `vX.Y.Z` |
| `publishedAt` | 字符串 | 打包的时间，UTC，RFC 3339（`2026-11-21T08:00:00Z`） |
| `notes` | 字符串 | 更新说明：上一个正式版以来的提交标题，Markdown 列表，旧的在前 |
| `apk` | 字符串 | APK 的文件名 `Zeta-vX.Y.Z.apk` |
| `url` | 字符串 | APK 的下载地址 `https://github.com/dzshzx/Zeta/releases/download/vX.Y.Z/Zeta-vX.Y.Z.apk` |
| `size` | 整数 | APK 的字节数 |
| `sha256` | 字符串 | APK 的 SHA-256，小写十六进制 |
| `certificateSha256` | 字符串 | 签名证书的 SHA-256，小写十六进制 |
| `sourceCommit` | 字符串 | 构建所用的完整提交号 |
| `msi` | 字符串 | 桌面版 MSI 的文件名 `Zeta-vX.Y.Z.msi`（v0.7.5 及更早的清单没有这四项） |
| `msiUrl` | 字符串 | MSI 的下载地址 `https://github.com/dzshzx/Zeta/releases/download/vX.Y.Z/Zeta-vX.Y.Z.msi` |
| `msiSize` | 整数 | MSI 的字节数 |
| `msiSha256` | 字符串 | MSI 的 SHA-256，小写十六进制 |

以后加字段只加不改，读的一方不认识的字段就忽略。

## 应用内更新

正式版自己检查、下载和安装新版本，代码在 `app/src/main/kotlin/com/dzshzx/zeta/core/update/`（含读清单 `UpdateManifest` 与下载 `UpdateHttp`），界面在 `ui/settings/UpdateScreens.kt`。桌面版的见本节末尾。

在模拟器上试：测试版有两项调试覆盖，`updateDevManifest` 换清单地址，`updateDevCert` 换信任的证书（设成调试证书，
即 `release/signing-certs.txt` 的第一行，测试版也查）。只有测试版读它们（`BuildConfig.TEST_BUILD`），
正式版里读覆盖的分支被 R8 去掉。在工作站上起一个 HTTP 服务器，放 `update.json` 和一个调试密钥签名、versionCode
更大的测试版 APK（比如在临时克隆里加几个空提交再 `assembleDebug`），`url` 指向它；模拟器经 10.0.2.2 访问宿主。
设备脚本里：

```sh
vd prefs-set updateDevManifest=http://10.0.2.2:<端口>/update.json updateDevCert=<调试证书的 SHA-256>
vd launch
android "am start --display $DISPLAY_ID -n $PKG/com.dzshzx.zeta.ui.MainActivity --es com.dzshzx.zeta.extra.SETTINGS_PAGE Update"
```

打开的是「版本更新」页，点「更新」走一遍下载、核对、经 root 安装。收尾的 `vd stop` 把两项覆盖改回去。

### 桌面版

代码在 `windows/internal/update`（版本在 `hub/appversion`）：取清单和下载 `fetch.go`、`manifest.go`，状态和流程 `updater.go`，
装 MSI 的脚本 `install.go`；界面是设置里的「关于」（`windows/internal/ui/about`）。

## 出错后怎么办

- 签名一步报 lineage 或证书对不上：`release/lineage.bin`、`release/signing-certs.txt` 和 Secrets 里的密钥不是同一套，
  按上面「生成正式发版密钥」核对。
- 打包一步报 `ZETA_UPDATE_SIGNING_KEY` 与 `release/update-signing.pub` 不是一对：Secret 和仓里登记的公钥不是同一把，
  按「更新清单的签名」核对；不要只改公钥了事，已装的桌面版内置的是旧公钥。

## 自己核对一个 Release

```sh
gh release download vX.Y.Z --repo dzshzx/Zeta --dir <空目录> \
  --pattern 'Zeta-v*.apk' --pattern 'Zeta-v*.apk.sha256' --pattern update.json
go -C tools/release run . check-download -dir <那个目录>
```

不用本仓的工具时：`sha256sum -c Zeta-vX.Y.Z.apk.sha256`，再用 `apksigner verify --print-certs Zeta-vX.Y.Z.apk`
看签名证书的 SHA-256 是否是 `release/signing-certs.txt` 的最后一行。
