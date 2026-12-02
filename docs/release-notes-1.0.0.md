# AE Mail 1.0.0 发布说明

发布日期：2026-12-02

AE Mail 是一个 Windows 原生邮件客户端：Go + MyGo 自绘界面，不使用 WebView2，不内置浏览器；IMAP/SMTP 直连邮件服务商，邮件只保存在本机。

## 本次提供

- 多账户与统一收件箱，账户切换与未读数。
- 自动发现服务器：服务商预设、Mozilla autoconfig、Thunderbird ISPDB、Microsoft Autodiscover、DNS SRV 与常见主机名探测。
- IMAP 文件夹、邮件列表、原生阅读、懒加载正文。
- SQLite 本地缓存与 FTS5 全文搜索，离线可读；未读状态与旗标重启后保留。
- 本地草稿、持久化发件箱与失败重试；移动邮件可撤销。
- 撰写、回复、全部回复、转发、附件与 SMTP 发送。
- 原生浅色、深色、跟随系统主题；自绘标题栏，100% / 125% / 150% 缩放下按钮命中正确。
- 单实例运行，再次启动会聚焦已有窗口。
- NSIS 安装包，支持静默安装 `/S` 与静默卸载。

## 安装

1. 运行 `ae-mail-setup-1.0.0-amd64.exe`。
2. 首次启动按引导添加邮箱。QQ / 163 请在网页端开启 IMAP/SMTP 后使用授权码，不需要扫码，也不会读取浏览器 Cookie。
3. 安装位置：`%LOCALAPPDATA%\Programs\AE Mail`。

卸载不会删除 `%APPDATA%\AE Mail` 和 Windows 凭据管理器中的密码；彻底清除请先在设置中移除账户，再删除该目录。

## 校验

- 文件：`ae-mail-setup-1.0.0-amd64.exe`
- 大小：6,352,133 字节
- SHA-256：`6D0AED065EDCC776FB3C7F9B1FEDC62DD88990A94D6D9933298FEECC6B607251`
- 签名：未签名。Windows SmartScreen 会在首次运行时提示；取得代码签名证书后按 `docs/release.md` 签名并重新发布校验值。

## 已知限制

- 收到的附件只显示，不能下载或打开；转发不会自动携带原附件。
- HTML 邮件按纯文本显示，不加载远程内容。
- 搜索只覆盖本地缓存，不搜索服务器全量邮箱。
- 暂无会话线程聚合与服务端过滤器。
- Gmail / Outlook OAuth 需要自备 client id；Gmail 的受限 scope 需 Google 验证。未验证前可使用应用专用密码。
- 未签名，Windows SmartScreen 会在首次运行时提示。
- 安装包外壳（NSIS）没有版本资源，安装后的 `AE Mail.exe` 版本信息完整。

## 隐私

不收集邮件内容、联系人、附件或使用行为；无遥测、无广告、无中转服务器。完整说明见 `docs/privacy.md`（发布前需填写运营者与联系邮箱）。
