# QQ 邮箱扫码登录 / Gmail 账号登录

这一页写给维护者，说明 AE Mail 里两条“懒人登录”链路怎么工作、配置在哪、
失败时先看哪里。两条链路都不需要用户理解 IMAP。

## 1. QQ 邮箱：扫码 → 自动生成授权码

QQ 邮箱不收 QQ 密码，也不收“邮箱独立密码”，只收 16 位**客户端授权码**，
而且要先在网页版打开 POP3/IMAP/SMTP 服务才会出现这个码。手动流程是：
网页版 → 设置 → 账号 → 开启服务 → 生成授权码 → 复制 → 粘贴。

AE Mail 把这一串折叠成一次扫码：

```
[手机 QQ 扫码]
      │
      ▼
ssl.ptlogin2.qq.com/ptqrshow        取二维码 PNG + qrsig Cookie
      │
      ▼  每 2 秒
ssl.ptlogin2.qq.com/ptqrlogin       ptqrtoken = hash33(qrsig)
      │                             66 未扫 / 67 已扫 / 65 过期 / 0 成功
      ▼
/cgi-bin/login                      旧的跳转，能带 sid 就直接用
      │  没有 sid 时
      ▼
wx.mail.qq.com/login/login           auth_type=3 + p_uin/p_skey 换新网页版会话
      │                             （返回 {"head":{"location":"…sid=…"}}）
      ▼
设置页 → 控制台接口                  开 IMAP/SMTP + 取出 16 位授权码
      │
      ▼
IMAP/SMTP LOGIN 校验                 成功后才写入账户
```

代码位置：

- `internal/qqmail/qqmail.go`：二维码、轮询、Cookie、sid。
- `internal/qqmail/settings.go`：控制台调用与授权码解析。
- `qq_login.go`：界面卡片、轮询循环、成功后把授权码交给原来的登录流程。

### 设计要点

- `hash33` 是 `e += (e<<5) + byte`，最后 `& 0x7fffffff`，实现和网页一致。
- 新版网页版（`wx.mail.qq.com`）不再靠旧跳转发 sid，所以扫码成功后会先用
  `p_uin` + `p_skey` 调 `login/login?auth_type=3`，读它返回的
  `head.location`；旧跳转仍然优先，哪条先拿到 sid 用哪条。
- 二维码 65（过期）自动刷新最多两次，之后让用户手动点“刷新二维码”。
- 设置页先被渲染一次，页面里链接到的 `/cgi-bin/...` 接口会被自动提取出来
  优先尝试（名字里带 pwd/auth/setting/imap/pop/security 的），再退回 5 种
  历史参数组合，只接受
  真正解析出 16 位码（同时含字母和数字）的响应；全部失败就返回
  `ErrNeedsManual`，界面改成“打开 QQ 邮箱设置，手动粘贴”，不会假装成功。
- 授权码拿到后仍然走 `mail.Login` 做一次真实 IMAP 校验；校验失败不会写
  账户，失败原因走原有的诊断提示。
- 二维码只对 `qq.com / foxmail.com / vip.qq.com`（provider `qq`）显示；
  腾讯企业邮、163 等仍走各自的手动授权码链路。

### 常见失败

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| 获取二维码失败：HTTP 403 | 当前网络/代理被腾讯风控 | 关代理、换网络，再点刷新 |
| 二维码反复过期 | 手机端没确认或网络慢 | 点刷新后尽快扫 |
| 已扫码但控制台没给授权码 | 控制台参数变更或需要短信验证 | 走“打开 QQ 邮箱设置”手动粘贴 |
| 授权码 16 位校验失败 | 解析到了别的字段 | 看 `consoleMessage` 返回的原文，补一条正则 |

## 2. Gmail：直接用 Google 账号登录

Gmail 的 IMAP 只认两种凭据：应用专用密码，或 OAuth2 access token。
OAuth 需要 Google 侧的客户端凭据，所以“能不能直接点 Google 登录”取决于本机
有没有可用的客户端。优先级：

1. 设置里保存的客户端（`accounts.json` 的 `oauth_google_client_id/secret`）。
2. 构建时注入或环境变量：
   ```sh
   -ldflags "-X ae-mail.GoogleClientID=xxx -X ae-mail.GoogleClientSecret=yyy"
   # 或
   set AE_GOOGLE_CLIENT_ID=xxx & set AE_GOOGLE_CLIENT_SECRET=yyy
   # 或直接写进 internal/oauth 的内置变量
   -X ae-mail/internal/oauth.BuiltinGoogleClientID=xxx
   -X ae-mail/internal/oauth.BuiltinGoogleClientSecret=yyy
   ```
3. 数据目录里的 `client_secret.json`（Google Cloud Console 下载的原样文件）
   或 `google-oauth.json`：
   ```json
   {
     "client_id": "xxx.apps.googleusercontent.com",
     "client_secret": "GOCSPX-xxx",
     "impersonate_thunderbird": true,
     "user_agent": "Mozilla/5.0 ... Thunderbird/128.0"
   }
   ```
   `impersonate_thunderbird` 会让 token 请求带上 Thunderbird 的 UA，用于
   客户端的注册方就是某个桌面邮件客户端的情形。

数据目录 = `accounts.json` 所在目录，Windows 上是
`%APPDATA%\AE Mail`（或 `%LOCALAPPDATA%` 下的应用数据目录，以 `mygo.App.Path`
解析结果为准）。

### Google Cloud 一次配置

1. 新建项目 → 启用 **Gmail API**。
2. OAuth 同意屏幕：External，发布状态保持 **Testing**，把要登录的邮箱加进
   **Test users**（最多 100 个，个人使用足够，不需要验证）。
3. 凭据 → 创建凭据 → OAuth 客户端 ID → 类型选 **桌面应用**。
4. 下载 JSON，改名为 `client_secret.json`，放进数据目录，重启 AE Mail。
5. 回到登录页，地址填 Gmail，按钮会变成“使用 Google 账号登录”。

`https://mail.google.com/` 是 restricted scope：公开分发给陌生人需要 Google
验证 + CASA 评估；只给自己/测试用户用不需要。回环重定向
（`http://127.0.0.1:<随机端口>`）是桌面应用类型自带的，不用登记。

### 失败提示对照

`oauthFailureText` 会把 Google 的原始错误翻译成一句人话：

- `invalid_client` / `deleted_client`：客户端 ID 或密钥不对/已删除，或类型不是桌面应用。
- `redirect_uri_mismatch`：客户端类型不对。
- `access_denied`：同意页被拒，或“未验证应用”没点高级→继续。
- `invalid_grant`：授权码过期/复用，重点一次登录。
- `invalid_scope` / `restricted`：没开 Gmail API 或没加 `https://mail.google.com/`。
- 超时：浏览器里没走完最后一步。

## 3. 验证

```sh
go test ./...           # 包含 qqmail 的二维码/授权码解析与整套扫码 mock
go vet ./...
GOFLAGS=-tags=mygo_nowwebview go tool mygo build -skip-installer
```

`internal/qqmail/qqmail_test.go` 用 `httptest` 把 ptqrshow → 66 → 67 → 0 →
sid → 授权码整条链路跑了一遍；`google_login_test.go` 覆盖客户端文件优先级、
内置配置和错误文案。

真实二维码接口在部分网络会直接回 403（腾讯风控），这属于网络环境问题，
不在客户端逻辑里绕。