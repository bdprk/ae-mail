# AE Mail

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/ae-mail)

AE Mail is a quiet, local-first desktop mail client for Windows, built with Go
and [MyGo](https://github.com/egoist/mygo). It uses native MyGo UI rather than a
bundled browser, keeps mail on the device, and talks IMAP and SMTP directly to
the user's mail provider.

Website and Windows download: https://aemail.bdprk.com

## What it does

- Conversation view groups replies into one row by `Message-ID`,
  `In-Reply-To`, and `References`; the reading pane can open any earlier
  message in the thread.
- Quick reply at the bottom of the reader: type one line, press Enter, and the
  reply keeps the thread headers. Network failures fall back to the outbox.
- Multiple accounts with a unified inbox, per-account badges, and account
  switching.
- One-step sign-in: enter the mailbox address and password, and AE Mail
  discovers the server settings and connects immediately. A manual server form
  appears only when discovery fails.
- Thunderbird-style automatic server discovery: provider presets, Mozilla
  autoconfig, the Thunderbird ISPDB, Microsoft Autodiscover, DNS SRV records,
  and common host-name probing.
- IMAP folders, message list, native reading, local search, and lazy body
  loading. The reader gives the subject the full width, keeps sender and date
  on their own row, and places reply/archive actions underneath. HTML mail is
  rendered as native rich text with headings, lists, links, and inline images;
  remote images load automatically by default and can be turned off in
  Settings.
- Received attachments can be opened in the default app or saved to disk;
  inline images are shown in place.
- A local SQLite cache with FTS5 search, so folders and recent mail open
  offline; unread counts and flags survive restarts.
- Drafts saved locally, a persistent outbox with retry/backoff, and undo for
  moving messages.
- Compose, reply, reply-all, forward, attachments, and SMTP delivery, with a
  five-second undo-send window backed by the persistent outbox.
- Gmail-style keyboard shortcuts (J/K, C, R, A, F, E, Shift+3, S, /) and
  hover archive/delete actions on message rows.
- Multi-select in the message list with bulk read/unread, star, archive,
  delete, and move actions. Link context menus copy the link target.
- QQ Mail and Foxmail sign in with a QR code: scan with mobile QQ and AE Mail
  switches the IMAP/SMTP service on and fills the 16-character authorization
  code automatically. 163, 126, and yeah.net still take the authorization code
  directly (the value users normally call the "client password").
- Gmail signs in with a Google account once an OAuth client is available: the
  client comes from Settings, a build-time/env value, or a `client_secret.json`
  dropped next to `accounts.json`. Without one, the app-password shortcut is
  still there.
- Native light, dark, and follow-system themes, Chinese UI, and a custom-drawn
  title bar whose minimize, maximize, and close buttons scale correctly at
  100%, 125%, and 150% display scaling.
- Signed in-app updates from GitHub Releases, with delta downloads, signature
  verification before installation, and automatic relaunch.
- One running instance; launching again focuses the existing window.

## Requirements

- Windows 10/11 (x64 or arm64) for the packaged app.
- Go 1.27.3 or newer to build from source.
- No Bun, Node, Chromium, or WebView2 is needed for the native UI build.

## Build

```sh
go tool mygo dev
GOFLAGS=-tags=mygo_nowebview go tool mygo build
```

`mygo build` writes the executable and the Windows installer under
`build/windows-amd64/`. The `mygo_nowebview` tag leaves the WebView2 runtime
out of the app because AE Mail never renders mail in a browser engine.

### Web build

```sh
go tool mygo build -platform web
```

This writes a browser build to `build/web/`: `index.html`, `wasm_exec.js`, the `.wasm` bundle and the icon. Browsers cannot open IMAP or SMTP sockets, so the web build talks JMAP (`internal/jmap`) to the mail server that serves the page, at the same origin's `/jmap/` (Stalwart speaks JMAP natively). Sign-in is the mailbox address and password; accounts and preferences live in `localStorage`, passwords in `sessionStorage`, and the local cache is kept in memory for the tab because browsers have no SQLite. Deploy `build/web/` under `/mail/` on the mail server; the admin panel links to it from its sidebar.

Build products stay under `build/` and are not tracked. Source code and releases
live in the same repository, `github.com/bdprk/ae-mail`; installers, delta
packages, and the signed update feed are attached to GitHub Releases, never
committed to the source tree.

## Sign-in

The sign-in page asks for the mailbox address and the password (or provider
authorization code). There is no provider picker and no prefilled address.
Server settings are discovered in the background through the same chain
Thunderbird uses: provider presets, the domain's autoconfig and well-known
files, the Thunderbird ISPDB, MX records, DNS SRV records, and finally common
host names. A failed discovery opens the manual IMAP/SMTP form with the reason.

Login also follows Thunderbird's fallback strategy. For each discovered server
it tries the full address and its local part as the username, the IMAP LOGIN
command, the SASL mechanisms the server advertises (PLAIN, LOGIN, CRAM-MD5),
and the paired implicit-TLS/STARTTLS port (993 <-> 143, 465 <-> 587 for SMTP).
Attempts are classified: a wrong password stops at once, a mechanism mismatch
moves on to another mechanism, and a locked or rate-limited account stops the
search. The settings that actually worked are saved back to the account.

Failures show provider-specific guidance instead of a generic "login failed":
Gmail app passwords, Outlook/Microsoft 365 OAuth, QQ/163/126 authorization
codes, Alibaba and Exmail admin switches, and the 163 IMAP `ID` requirement.
The error banner can reopen the account in a "sign in again" view, so a changed
password or authorization code does not require deleting the account.

Gmail and Outlook default to account authorization, like Thunderbird. Outlook
has no password field because Microsoft retired basic authentication; AE Mail
ships Microsoft's own public desktop client ID, so Outlook sign-in works
without any registration. Gmail without a configured OAuth client automatically
uses the app-password path: enable 2-Step Verification, generate a 16-character
app password, and sign in—no OAuth client needed. Once a Google OAuth client ID
is saved in Settings, Gmail switches to the browser authorization flow.

Thunderbird ships its own OAuth client IDs registered with Google and
Microsoft. AE Mail cannot reuse Google's (there is no public Gmail client),
so it asks for the user's own desktop client once. For Microsoft, AE Mail
uses the built-in public client and only asks for a custom ID if the user
wants one.

## Provider notes

- Gmail: `imap.gmail.com:993` (SSL), `smtp.gmail.com:465` (SSL). Use OAuth or
  an app password.
- Outlook / Microsoft 365: `outlook.office365.com:993` (SSL),
  `smtp.office365.com:587` (STARTTLS). OAuth is the reliable path.
- QQ Mail / Foxmail: `imap.qq.com:993` (SSL), `smtp.qq.com:465` (SSL). Enable
  IMAP/SMTP in the QQ Mail web settings and generate the 16-character
  authorization code. The code is entered in the password field; the QQ login
  password itself is not accepted for IMAP.
- 163 / 126 / yeah.net: use the client authorization code. AE Mail sends the
  IMAP `ID` command after login, which NetEase requires to avoid
  `Unsafe Login`. VIP mailboxes (`vip.163.com`, `vip.126.com`) use
  `imap.vip.163.com` / `imap.vip.126.com`, not the free-mail hosts.
- Zoho Mail: `imap.zoho.com` globally, `imap.zoho.com.cn` in China,
  `imap.zoho.eu` in Europe, and `imappro.zoho.com` for paid organization
  accounts on a custom domain.
- Yahoo! JAPAN (`yahoo.co.jp`) uses `imap.mail.yahoo.co.jp`; it is a different
  service from the global Yahoo hosts.
- iCloud, Yahoo, and Fastmail: use an app-specific password.
- Alibaba Mail: personal accounts use `imap.aliyun.com`; enterprise accounts use
  `imap.qiye.aliyun.com` and must have IMAP/SMTP enabled by the administrator.
  Third-party clients are disabled by default for many Alibaba accounts.
- Exmail (Tencent): `imap.exmail.qq.com`; the administrator must enable IMAP/SMTP
  for the organization.

## Data and privacy

- Account configuration is stored in `accounts.json` in the app's user-data
  directory. Passwords and authorization codes are stored in the Windows
  Credential Manager through `mygo.Secrets`; OAuth refresh tokens are stored
  there too. OAuth access tokens stay in memory. OAuth client IDs and the
  Google client secret are stored in `accounts.json` (user-only permissions) so
  the app can start the browser flow; use a desktop OAuth client whose secret
  is not treated as confidential.
- Mail is cached in `cache\ae-mail.db` (SQLite, FTS5 index) for offline reading
  and search. Drafts and queued outgoing mail live in `cache\drafts` and
  `cache\outbox`.
- Mail is fetched directly from the provider. AE Mail has no server, no
  telemetry, and no analytics.
- No mail body is rendered by a browser engine. HTML-only messages are
  converted to readable text for the native reader.
- Removing an account in Settings deletes its local cache and its Credential
  Manager entry. Uninstalling leaves `%APPDATA%\AE Mail` and saved credentials
  untouched; remove accounts first, or clear both manually.

## Known limits

- Forwarding carries attachments whose bytes have already been downloaded; a
  cached message may need its attachments opened once first.
- Remote images load automatically by default (use Settings to require a
  click); there is still no WebView2 and no script execution.
- Search covers the local cache (FTS5), not the full server mailbox.
- Conversation threads cover cached messages; server-side filters are not
  implemented.
- Gmail OAuth needs client IDs plus Google verification for public use;
  Outlook.com personal accounts require OAuth and a Microsoft client ID.
  Gmail app passwords work without either.

## Project layout

```text
app.go / sidebar / maillist / reading / compose / setup   native UI
discovery.go                                              UI-facing discovery
mail_bridge.go                                            UI <-> engine models
persistence.go                                            accounts and secrets
oauth_config.go                                           OAuth client configuration
internal/mail/                                            IMAP, SMTP, MIME, discovery
internal/oauth/                                           Google/Microsoft desktop OAuth
tools/icon/                                               application icon generator
```

## Status

AE Mail 1.1.1 is a working native client: one-step account sign-in, automatic
server discovery, IMAP sync, local cache and search, conversation view, quick
reply, a full-width reader header, rich native reading with automatic remote
images, drafting, outbox delivery, SMTP sending, attachments when composing,
unified inbox, the NSIS installer, and signed in-app updates from GitHub
Releases are in place.
Downloads and the update feed live at https://github.com/bdprk/ae-mail.

The installer is not signed with a publicly trusted code-signing certificate
yet, so Windows SmartScreen will warn on first launch; verify the SHA-256 on
the release page. Updates themselves are Ed25519-signed and rejected if
tampered with. Remaining open work: forwarding original attachments, Google
OAuth sign-in, and a final visual pass on the rich mail reader.

