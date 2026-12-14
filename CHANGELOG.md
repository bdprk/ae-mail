# Changelog

## 1.2.0（未发布）

- **QQ 邮箱扫码登录**：登录页填 QQ 地址后出现“扫码登录 QQ 邮箱”。手机 QQ
  扫码确认后，客户端用网页会话自动开启 POP3/IMAP/SMTP 服务并把 16 位授权码
  填进登录流程；授权码仍会经过一次真实 IMAP 校验才写账户。二维码过期自动
  刷新两次，失败按原因给中文提示，控制台拿不到码时退回手动粘贴。
- **Gmail 直接用 Google 账号登录**：Google OAuth 客户端按“设置里保存的 →
  构建时注入/环境变量 → 数据目录里的 `client_secret.json` /
  `google-oauth.json`”解析，配好一次以后 Gmail 登录按钮默认走 Google 授权，
  不再要求每次手打客户端 ID。新增客户端文件支持 Google Console 原样下载的
  JSON、`impersonate_thunderbird` 与自定义 UA。
- **OAuth 失败可读**：`invalid_client`、`redirect_uri_mismatch`、
  `access_denied`、`invalid_grant`、`invalid_scope` 等错误翻译成具体处理
  步骤，不再只甩一段原始报文。
- 新增测试：QQ 扫码全链路 mock（ptqrshow → 66/67/0 → sid → 授权码）、
  授权码解析、OAuth 客户端文件优先级、QQ 卡片与 Gmail 按钮渲染。

## 1.1.9

- **正文切换有过渡**：切换「纯文本 / 富文本」时正文淡入并轻微上移，不再
  瞬换；切回同样适用。
- **搜索结果有过渡**：搜索输入使结果集变化（数量或搜索态改变）时列表淡入
  上移，连续输入且结果不变时不重播，避免闪烁。
- 两项都走现有 motion token，系统减弱动效时只保留淡入。

## 1.1.8

- **选择胶囊**：侧边栏文件夹与列表分段筛选改为共用一个滑动胶囊，切换时
  胶囊前缘先走、后缘跟进，移动中按速度轻微拉伸，到位后恢复；桌面时长
  300ms（手机 450ms 的三分之二），曲线 `cubic-bezier(.32,.72,0,1)`。
  系统开启「减少动效」时直接落位，不做位移。
- **侧边栏重绘**：文件夹行改为自绘，保留树语义与点击、上下键、Home/End
  选择；悬停只加深文字，不再叠第二层高亮；选中行加粗并落在胶囊上。
- **排印收敛**：列表标题与阅读标题统一 18px 加粗；浅色主文字 `#181818`、
  次要文字 `#6A6A6A`；空阅读区去掉说明性副标题。
- 新增测试：分段筛选点击、文件夹点击、胶囊拉伸参数。

## 1.1.7

- **废纸篓可以清空了**：废纸篓里的「删除」现在是永久删除（服务器标记
  `\Deleted` 后 EXPUNGE），不再是「移动到废纸篓」原地打转；列表标题栏新增
  「清空废纸篓」，确认后整箱清空；批量选中后删除同样永久删除。
- **批量操作更好找**：列表标题栏新增「全选 / 取消全选」；消息右键菜单新增
  「选择 / 取消选择 / 全选 / 删除」（废纸篓里是「永久删除」）；右键打开
  菜单不会再清掉已选中的多选，批量栏随选择即时出现。
- **断线自动重试**：IMAP 连接在服务器认证前被网络或代理断开（EOF、
  connection reset、timeout、connection refused）时自动重试，最多 3 次，
  间隔 400 / 800 ms；密码或授权码错误绝不重试，避免把账号锁掉。
- 新增测试：内存 IMAP 服务器上的永久删除与清空文件夹、缓存清空、
  废纸篓 UI 与全选、瞬时连接错误判定。

## 1.1.6

- **动效**：按 Modern AI Design Library 的 motion token（120 / 180 / 200 ms，
  `cubic-bezier(0.2, 0, 0, 1)`）加了一层克制的动效，界面不再一切即换：
  - 切换文件夹/筛选，列表标题与行淡入并上移 4–6 px；
  - 打开邮件，阅读区标题与正文分别淡入上移 6 / 8 px；
  - 消息行、附件卡片、会话卡片悬停上浮 1 px；阅读工具栏、批量操作栏、
    标题栏按钮的悬停底色改为渐变；
  - 侧边栏状态点颜色渐变，状态文字轻微上移淡入；
  - 错误横幅、撤销栏、批量栏、发送倒计时栏出现时淡入上移；
  - 登录与设置步骤切换、撰写窗口表单出现时淡入。
  - 系统开启「减少动效」时位移类动效自动关闭，只保留淡入。

## 1.1.5

- **右键取到的链接对了**：阅读器以前每一帧都重建富文本文档，编辑器把
  光标、选区和「按下的链接」存在文档里，重建让它们每次都被重置到文末，
  于是右键「打开链接」总是邮件里的最后一个链接（比如页脚的 Privacy
  Statement）。现在按「邮件 + 内容」缓存文档，右键落在哪个链接上就取
  哪个，菜单里的目标地址也随之正确。
- **正文链接点击恢复**：同一个原因会让按下与抬起分处两个文档，展开到
  一半的点击被丢掉；文档跨帧复用后，图片按钮和文字链接都能一次点开。
- **超长链接可打开**：验证邮件按钮的链接常有 2900 字符以上，ShellExecute
  的 URL 长度上限会让它打不开；超过 2000 字符的链接改走系统 URL 协议
  处理器，短链接保持原路径，失败时再回退。
- 新增回归测试：文档跨帧复用、右键取指针下的链接、左键打开链接。

## 1.1.4

- **远程图片恢复加载**：本机 DNS 代理（Clash / mihomo / Surge / v2ray 的
  fake-ip 模式）会把每个域名都解析到 `198.18.0.0/15`；AE Mail 的 SSRF
  防护把这个网段当作保留地址拦下，于是所有远程图片都加载失败。现在会把
  这种「代理替身地址」认成域名本身并放行解析结果；URL 里直接写死的
  `198.18.x`、私网、回环与链路本地地址仍然拦截。
- **接受 `image/jpg`**：部分服务器（Oracle Cloud 的邮件头图）把 JPEG
  标成 `image/jpg`，现在与 `image/jpeg` 一样加载。
- 新增 fake-ip 解析与 `image/jpg` 的回归测试。

## 1.1.3

- **图片按钮可点**：邮件里的「Verify」按钮若是图片（`<a>` 包 `<img>`），
  整张图现在都能点开；MyGo 的 HTML 解析器会把图片变成附件并丢掉外层
  链接，AE Mail 按文档顺序把链接补回，两次遍历数量不一致时宁可不挂链接。
- **链接规范化**：href 里的换行、制表符、首尾空格、`<https://…>` 包装、
  `//host/…` 和 `www.host/…` 现在按浏览器的方式还原成可打开的地址，
  `javascript:` 等危险协议继续拦截。
- **右键取链接更准**：先取光标所在链接再取前一个字符，修掉了
  「右键打开的不是我点的那个」；菜单直接显示目标地址，打开失败会在
  状态栏提示，不再静默失败。
- **纯文本正文**：发件方折行的长链接自动拼接，句尾标点不再算进链接；
  切到「纯文本」时 HTML-only 邮件不再空白，改为从 HTML 提取文本。
- 新增链接处理单元测试，以及图片按钮、右键取链接、折行链接的回归测试。

## 1.1.2

- **Outlook 开箱即用**：内置 Microsoft 官方公开桌面客户端 ID
  (`d3590ed6-…`)，无需在 Entra 注册应用。填邮箱 → 点「使用 Microsoft
  账号登录」→ 浏览器授权即完成。用户自填的客户端 ID 仍然优先。
- **Gmail 零配置捷径**：未配置 OAuth 时自动走应用专用密码路径，显示
  「Gmail 捷径：应用专用密码」卡片和生成链接。配置了 OAuth 客户端 ID
  后才显示「使用 Google 账号登录」。
- 更新登录页文案：Outlook 已内置客户端，Gmail 推荐应用专用密码。

## 1.1.1

- Gmail and Outlook now default to account authorization on the sign-in page,
  like Thunderbird. Outlook hides the password field entirely; Gmail keeps an
  app-password fallback behind "改用应用专用密码".
- When no OAuth client is configured, the sign-in page opens a one-time inline
  card for the Google or Microsoft client ID, with the console link and the
  required redirect/API steps. The user no longer has to leave sign-in for
  Settings and come back.
- Clarified that Thunderbird ships its own registered OAuth clients; AE Mail
  cannot reuse those IDs, so it asks for the user's own desktop client once.
- Also rolls up the previously unreleased search operators (`from:`, `to:`,
  `subject:`, `has:`, `is:`), snooze/send later, stricter link and remote-image
  safety checks, and conversation cards, with their tests.

## 1.1.0

- Sign-in now follows Thunderbird's fallback strategy: it tries the address and
  its local part as the username, LOGIN plus the SASL mechanisms the server
  advertises (PLAIN, LOGIN, CRAM-MD5), and the paired implicit-TLS/STARTTLS
  ports (993 <-> 143, 465 <-> 587). The working combination is saved back to
  the account.
- Server discovery adds MX-record inference (including Google Workspace,
  Microsoft 365, Tencent Exmail, Alibaba Mail, Zoho, Yandex, Mail.ru, GMX and
  AOL hosters) and presets for 188, NetEase VIP 163/126, Alibaba
  personal/enterprise, Exmail, 139, 189, Zoho (global/China/EU/enterprise),
  Yahoo! JAPAN, Yandex, AOL, GMX and Mail.ru.
- Login failures are diagnosed per provider with numbered steps and links:
  Gmail app passwords, Outlook/Microsoft 365 OAuth, QQ/163/126 authorization
  codes, Alibaba/Exmail administrator switches, and 163's IMAP `ID`
  requirement. Bridge and TLS failures get their own messages.
- The error banner offers "sign in again", which reopens the account with its
  saved settings and password prompt instead of requiring account deletion.
- Gmail and Outlook OAuth buttons appear when a client ID is saved in
  Settings -> OAuth sign-in. Outlook.com personal accounts need OAuth because
  Microsoft retired basic authentication; Gmail still accepts app passwords.
- Added unit tests for the login matrix, provider hints, MX discovery, and the
  sign-in UI.

## 1.0.11

- Remote images now load automatically when a message opens, so HTML mail
  shows its pictures without an extra click. A Settings switch,
  "自动显示图片", turns automatic loading off for users who prefer to opt in
  per message.
- While images are loading, the reader shows a quiet progress strip; a failed
  load shows a retry action instead of the global error banner. The preference
  is stored in `accounts.json`.
- Added a local HTTP test that verifies image URLs are replaced with data URIs
  and an integration test that verifies automatic loading runs on open.

## 1.0.10

- Fixed a remote-image bug where blocking an `<img>` with a remote URL left its
  `width`, `height`, and `style` attributes in the HTML, so they appeared as
  literal text in the reader. Blocking now removes the whole tag.
- The remote-image banner is laid out above the body instead of overlapping
  the first paragraph, and the body editor grows below it.
- Added regression tests for leaked image attributes and a screenshot fixture
  for a blocked remote image.

## 1.0.9

- Reader header redesign: the subject gets the full width, sender and date sit
  on their own row, and the action icons move to a third row. Long subjects
  now wrap in two or three lines instead of one word per line.
- The reader actions are compact 30 DIP icon buttons, and "move to folder" is
  an icon with a folder menu instead of a wide text button. The rich/plain
  toggle stays at the far right of the action row.
- Added a narrow-reader regression test that checks a long subject keeps at
  least 240 DIP of width at a 900 DIP window.

## 1.0.8

- Quick reply: a one-line reply box at the bottom of the reader; Enter sends,
  and the reply keeps the original `References` chain so it joins the same
  conversation in other clients.
- Transient quick-reply failures fall back to the outbox; permanent failures
  stay in the box with the original text, ready to edit or resend.
- The full reply, reply-all, and forward actions remain in the reader toolbar.

## 1.0.7

- Conversation view: replies are grouped into one row by `Message-ID`,
  `In-Reply-To`, and `References`, with a normalized-subject fallback for mail
  whose thread headers are missing.
- Each conversation row shows the latest sender, snippet, unread state,
  attachment marker, and message count; the reading pane offers a
  "conversation" menu to open any earlier message.
- Conversation view can be switched off in Settings; bulk actions still work
  on the rows the list shows.

## 1.0.6

- Five-second undo-send window: the message waits in the outbox and can be
  taken back before it leaves.
- Gmail-style keyboard shortcuts: J/K move, C compose, R reply, A reply all,
  F forward, E archive, Shift+3 delete, S star, / search.
- Hover archive and delete actions on message rows.
- Wider reading pane at the default window size.

## 1.0.5

- Rich native HTML mail reading with headings, lists, links, and inline
  `cid:` images; remote images load only after explicit consent.
- Link context menus can copy the target or open it in the browser; plain-text
  URLs are linkified too.
- Received attachments can be opened or saved; inline images render in place.
- Multi-select bulk actions: read/unread, star, archive, delete, and move.
- Window size is clamped to the work area and centered; the caption strip is
  verified at 100%, 125%, and 150% scaling.
- Attachment and link handling tests, bulk-selection tests, and richer visual
  screenshots.

## 1.0.4

- 更新源与下载迁移到 `bdprk/ae-mail`；安装包、增量包、校验和与更新清单统一从该仓库发布。
- 源码与产物分开：源码在 `bdprk/ae-mail`，安装包与更新包只放在该仓库的 Releases，`build/` 不进入版本库。
- 界面与功能与 1.0.3 相同。

## 1.0.3

- 登录页进一步精简：移除副标题、字段标签和卡片底色，只保留图标、标题、两个输入框、登录按钮和底部提示。
- 首次启动不再显示“取消”按钮；从设置添加账户时仍保留取消入口。

## 1.0.2

- 登录页改为极简的账号 + 密码，不再显示服务商选择，也不再预填邮箱地址。
- 服务器设置改为后台自动查找，登录成功后直接连接；查找失败时才提供手动填写。
- 登录页固定使用纯白浅色主题；全新安装默认浅色主题。
- 登录按钮在查找或连接期间显示“正在登录…”并暂时禁用。

## 1.0.1

- 应用内可直接下载、校验并安装更新，安装后自动重启。
- 更新包使用 Ed25519 签名，签名不匹配会被拒绝。
- 修复移除全部账户后深色主题在下次启动时丢失。
- 公开下载与更新源迁移到 GitHub Releases。

## 1.0.0

- 首个公开版本：多账户 IMAP/SMTP、自动发现、SQLite 缓存与 FTS5 搜索、草稿与发件箱、原生浅色/深色主题、自绘窗口控制、NSIS 安装包。

