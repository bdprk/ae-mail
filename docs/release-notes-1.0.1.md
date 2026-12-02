# AE Mail 1.0.1 发布说明

发布日期：2026-12-02

1.0.1 是首个带应用内更新的公开版本。它仍然是一个 Windows 原生邮件客户端：Go + MyGo 自绘界面，不使用 WebView2，IMAP/SMTP 直连邮件服务商，邮件只保存在本机。

## 本版变化

- 设置页“检查更新”可直接下载、校验并安装新版本，完成后自动重启。
- 更新包使用 Ed25519 签名；签名不匹配或下载被篡改会被拒绝。
- 支持增量更新：1.0.0 → 1.0.1 只下载约 17 KB。
- 修复移除全部账户后深色主题在下次启动时丢失。
- 公开下载与更新源迁移到 GitHub Releases。

## 安装

1. 从 https://github.com/trevv731-hue/ae-mail/releases/tag/v1.0.1 下载 `ae-mail-setup-1.0.1-amd64.exe`。
2. 首次启动按引导添加邮箱。QQ / 163 请在网页端开启 IMAP/SMTP 后使用授权码；不需要扫码，也不会读取浏览器 Cookie。
3. 安装位置：`%LOCALAPPDATA%\Programs\AE Mail`。

卸载不会删除 `%APPDATA%\AE Mail` 和 Windows 凭据管理器中的密码；彻底清除请先在设置中移除账户，再删除该目录。

## 校验

- 文件：`ae-mail-setup-1.0.1-amd64.exe`
- 大小：6,354,084 字节
- SHA-256：`02AD683244117E3180F70D7F26027F7587130DB07BB8D24EB38FB3302504951F`
- 签名：未做 Windows Authenticode 签名，SmartScreen 会在首次运行时提示；取得公开信任的代码签名证书后按 `docs/release.md` 签名并重新发布校验值。
- 发布校验：`SHA256SUMS` 另附 `SHA256SUMS.sig`（Ed25519），可用发布页的 `mygo-update.pub` 验证，与应用更新使用的是同一把密钥。

## 已知限制

- 收到的附件只显示，不能下载或打开；转发不会自动携带原附件。
- HTML 邮件按纯文本显示，不加载远程内容。
- 搜索只覆盖本地缓存，不搜索服务器全量邮箱。
- 暂无会话线程聚合与服务端过滤器。
- Gmail / Outlook OAuth 需要自备 client id；Gmail 的受限 scope 需 Google 验证。未验证前可使用应用专用密码。
- 安装包外壳（NSIS）没有版本资源，安装后的 `AE Mail.exe` 版本信息完整。

## 隐私

不收集邮件内容、联系人、附件或使用行为；无遥测、无广告、无中转服务器。完整说明见 https://github.com/trevv731-hue/ae-mail/blob/main/privacy.md 。
