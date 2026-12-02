# AE Mail 发布流程

本文是 Windows 公开分发清单。产品本身不含账户或邮件数据；测试账户只存在于开发机的 `%APPDATA%\AE Mail`。

源码与产物分开存放：源码在 `bdprk/ae-mail` 的 `main` 分支；构建产物不提交，安装包、校验和与更新清单放在同一仓库的 GitHub Releases。`build/` 不进入版本库。

## 1. 版本与元数据

`mygo.json`：

- `name`：AE Mail
- `identifier`：com.aemail.desktop
- `version`：每次发布递增（当前 1.1.1）
- `publisher` / `copyright`：安装包在“设置 > 应用”里显示的发布者与版权
- `icon`：默认读取 `resources/icon.png`（1024×1024）
- `updates`：GitHub Releases 更新源、Ed25519 公钥、`CHANGELOG.md`

## 2. 构建并发布

私钥只放在构建环境，不进入仓库：

```powershell
$env:GOFLAGS = '-tags=mygo_nowebview'
$env:MYGO_UPDATER_PRIVATE_KEY = (Get-Content "$env:APPDATA\mygo\update-keys\mygo-update.key" -Raw).Trim()
$env:GH_TOKEN = (gh auth token)
go tool mygo build -upload
```

`-upload` 会创建 `v<version>` 草稿发布，上传安装包、完整更新包、增量包、`update-windows-amd64.json` 与 `SHA256SUMS`。检查后发布：

```powershell
gh release edit v1.1.1 --repo bdprk/ae-mail --draft=false
```

产物：

- `build\windows-amd64\AE Mail.exe`
- `build\windows-amd64\ae-mail-setup-<version>-amd64.exe`
- `build\windows-amd64\ae-mail-<version>-windows-amd64.tar.gz`（更新包）
- `build\windows-amd64\ae-mail-<old>-to-<new>-windows-amd64.delta`（增量包）
- `build\windows-amd64\update-windows-amd64.json`（签名清单）

当前 1.1.1 构建：

- 安装包：6,820,391 字节
- SHA-256：`A04C477B0F7DA51FF7118CAB9CBF510E2ED98C4DED229E002AB9377C10E9E5CD`
- 完整更新包：`ae-mail-1.1.1-windows-amd64.tar.gz`，8,862,514 字节
- 增量包：`ae-mail-1.0.11-to-1.1.1-windows-amd64.delta`，1,337,817 字节
- 签名状态：未做 Windows Authenticode 签名（NotSigned）；更新清单 `update-windows-amd64.json` 使用 Ed25519 签名，公钥为 `mygo-update.pub`。
- 发布页：https://github.com/bdprk/ae-mail/releases/tag/v1.1.1
- 已实测：1.0.1 → 1.0.2 应用内检查更新、下载增量包、校验签名、替换安装并自动重启。
- 1.0.3 / 1.0.4 / 1.0.5 / 1.0.6 / 1.0.7 / 1.0.8 / 1.0.9 / 1.0.10 / 1.0.11 / 1.1.0 / 1.1.1 已在 `bdprk/ae-mail` 发布；1.1.1 已生成 1.0.11 → 1.1.1 增量包。

## 3. 代码签名

`scripts\sign-release.ps1` 会签名 exe 与安装包、校验签名并重写 `.sha256`：

```powershell
.\scripts\sign-release.ps1 -Thumbprint <证书指纹> -Version 1.0.4
```

证书必须在 `Cert:\CurrentUser\My` 中，带 Code Signing EKU 和私钥。公开分发需要 CA 签发的 OV/EV 证书或 Azure Trusted Signing；自签名证书只能验证签名流程，不能消除 SmartScreen 警告。签名后重新上传安装包并更新发布页的 SHA-256。

签名脚本已用临时自签名证书验证：`signtool sign` 成功写入签名，`signtool verify /pa` 因根证书不受信任而失败，符合预期；当前公开产物因此仍是 NotSigned。取得 CA 证书后执行同一脚本即可完成公开信任签名。

## 4. 自动更新

更新由 `mygo.json` 的 `updates` 驱动：

1. `go tool mygo keygen` 生成密钥对；公钥写入 `updates.publicKey`，私钥只放在构建环境和密码管理器中。
2. `go tool mygo build -upload` 生成并上传签名更新包与 `update-windows-amd64.json`。
3. 应用内“设置 > 关于 > 检查更新”读取 `https://github.com/bdprk/ae-mail/releases/latest/download/update-windows-amd64.json`；发现新版本后显示“下载并安装”，下载时优先使用增量包，安装前校验 Ed25519 签名，完成后自动重启。

密钥丢失会导致已安装的客户端无法接受后续更新；备份 `mygo-update.key`。

## 5. 发布前检查

- [x] `go test ./...` 全绿
- [x] `go vet ./...` 无输出
- [x] 100% / 125% / 150% 三档缩放下窗口控制按钮可点、无重复标题栏
- [x] 安装包静默安装、启动、单实例、静默卸载
- [x] 1.0.0 → 1.0.1 应用内增量更新与自动重启
- [x] 1.0.1 → 1.0.2 应用内增量更新与自动重启
- [x] 1.0.3 → 1.0.4 应用内增量更新与自动重启（此前版本）
- [x] 隐私政策填写运营者与联系渠道，并发布到仓库
- [ ] 安装包与可执行文件使用公开信任的证书签名（等待证书）




