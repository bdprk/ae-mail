# AE Mail 1.0.4 发布说明

发布日期：2026-12-02

1.0.4 不改变界面和功能，只把下载与更新源迁移到 `bdprk/ae-mail-releases`。源码与产物继续分开：源码在 `bdprk/ae-mail`，安装包、增量包、校验和与更新清单只在该发布仓库。

## 本版变化

- 应用内更新源改为 `https://github.com/bdprk/ae-mail-releases/releases/latest/download/update-windows-amd64.json`。
- 安装包、完整更新包、增量包、`SHA256SUMS` 与 `SHA256SUMS.sig` 统一从 `bdprk/ae-mail-releases` 发布。
- 登录页和主界面与 1.0.3 相同：白色极简登录，只保留图标、标题、账号/密码、登录按钮和底部提醒。

## 安装

1. 从 https://github.com/bdprk/ae-mail-releases/releases/tag/v1.0.4 下载 `ae-mail-setup-1.0.4-amd64.exe`。
2. 首次启动直接填写邮箱账号和密码。QQ / 163 请先在网页端开启 IMAP/SMTP，再填写客户端授权码。
3. 安装位置：`%LOCALAPPDATA%\Programs\AE Mail`。

已经安装 1.0.3 的用户如果更新源仍指向旧仓库，需要手动安装一次 1.0.4；从 1.0.4 起恢复应用内更新。

卸载不会删除 `%APPDATA%\AE Mail` 和 Windows 凭据管理器中的密码；彻底清除请先在设置中移除账户，再删除该目录。

## 校验

- 文件：`ae-mail-setup-1.0.4-amd64.exe`
- 大小：6,217,203 字节
- SHA-256：`2766F9D81BFA89EF00956DD736D51C79AD5569A46ACE88498A02AA383F41795D`
- 签名：未做 Windows Authenticode 签名，SmartScreen 会在首次运行时提示；取得公开信任的代码签名证书后按 `docs/release.md` 签名并重新发布校验值。
- 发布校验：`SHA256SUMS` 另附 `SHA256SUMS.sig`（Ed25519），可用发布页的 `mygo-update.pub` 验证，与应用更新使用的是同一把密钥。

## 已知限制

- 收到的附件只显示，不能下载或打开；转发不会自动携带原附件。
- HTML 邮件按纯文本显示，不加载远程内容。
- 搜索只覆盖本地缓存，不搜索服务器全量邮箱。
- 暂无会话线程聚合与服务端过滤器。
- 当前登录页不提供 Gmail / Outlook OAuth 按钮；Gmail 请使用应用专用密码，Outlook 请使用密码或应用密码。
- 安装包外壳（NSIS）没有版本资源，安装后的 `AE Mail.exe` 版本信息完整。

## 隐私

不收集邮件内容、联系人、附件或使用行为；无遥测、无广告、无中转服务器。完整说明见 https://github.com/bdprk/ae-mail-releases/blob/main/privacy.md 。

