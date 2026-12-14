package mail

import (
	"errors"
	"strings"
)

// AuthHint describes, in user-facing terms, what a failed sign-in means and
// what the user can do about it. The zero value is "no specific hint".
type AuthHint struct {
	// Kind is a stable identifier an app can branch on: auth, blocked,
	// oauth-required, oauth-expired, rate-limit, locked, tls, network, unknown.
	Kind string
	// Summary is a one-line Chinese explanation.
	Summary string
	// Steps lists concrete actions, in order.
	Steps []string
	// Link is a page where the user can enable access or create a credential;
	// empty when there is no single obvious page.
	Link string
	// LinkLabel is the button text for Link.
	LinkLabel string
}

// ErrAuth is the sentinel wrapped by every authentication failure, so a caller
// can tell "wrong credential or blocked access" apart from network trouble
// without matching server text.
var ErrAuth = errors.New("mail: authentication failed")

// AuthHintFor is the compatibility name for DiagnoseError.
func AuthHintFor(account Account, err error) (AuthHint, bool) {
	return DiagnoseError(account, err)
}

// DiagnoseError turns a sign-in or sync failure into guidance for the account's
// provider. Thunderbird shows the same kind of provider-specific explanation
// instead of the raw IMAP tag, which is what makes a failed login actionable.
func DiagnoseError(account Account, err error) (AuthHint, bool) {
	if err == nil {
		return AuthHint{}, false
	}
	msg := strings.ToLower(err.Error())
	provider := accountProviderKey(account)

	if errors.Is(err, ErrInvalidAccount) {
		if strings.Contains(msg, "oauth") {
			hint := providerAuthHint(provider, msg)
			if hint.Kind == "auth" {
				hint.Kind = "oauth-required"
			}
			return hint, true
		}
		return AuthHint{
			Kind:    "invalid",
			Summary: "账户设置不完整，服务器地址或用户名还不能用来登录。",
			Steps: []string{
				"检查 IMAP 服务器地址和端口是否填写",
				"检查用户名是否为完整邮箱地址",
				"如果使用 OAuth，请重新点击账号登录完成授权",
			},
		}, true
	}

	if strings.Contains(msg, "unsafe login") {
		return AuthHint{
			Kind:    "blocked",
			Summary: "网易邮箱把这次连接判定为「不安全登录」，已经阻止收信。",
			Steps: []string{
				"在浏览器打开邮箱网页版，按提示确认本次登录",
				"确认 设置 → POP3/SMTP/IMAP 中的 IMAP 服务已开启",
				"重新生成客户端授权码，填在密码框（不是登录密码）",
				"AE Mail 已自动发送 IMAP ID；若仍失败，请先在网页版完成安全验证再重试",
			},
			Link:      "https://mail.163.com",
			LinkLabel: "打开网易邮箱",
		}, true
	}
	if strings.Contains(msg, "too many") || strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "try again later") || strings.Contains(msg, "exceeded the limit") {
		return AuthHint{
			Kind:    "rate-limit",
			Summary: "登录尝试过于频繁，服务器暂时拒绝了连接。",
			Steps: []string{
				"等待 10–15 分钟再试",
				"先确认密码或授权码正确，避免再次触发限制",
				"如果是公司邮箱，请联系管理员确认账号未被锁定",
			},
		}, true
	}
	if strings.Contains(msg, "account is locked") || strings.Contains(msg, "account locked") ||
		strings.Contains(msg, "account is disabled") || strings.Contains(msg, "account disabled") ||
		strings.Contains(msg, "suspended") {
		return AuthHint{
			Kind:    "locked",
			Summary: "邮箱账号已被服务商锁定或停用。",
			Steps: []string{
				"在浏览器登录邮箱网页版，按提示解除限制",
				"公司或学校邮箱请联系管理员",
				"解锁后回到这里重新登录",
			},
		}, true
	}

	if isAuthError(err) && strings.EqualFold(account.Auth, "oauth2") {
		// With OAuth the password is an access token, so "invalid
		// credentials" means the token or its scopes, never a mistyped
		// password. Say so instead of sending the user to app passwords.
		switch provider {
		case "gmail":
			return AuthHint{
				Kind:    "oauth-expired",
				Summary: "Google 拒绝了这次的 OAuth 令牌，不是密码问题。",
				Steps: []string{
					"点「重新登录」，再走一次 Google 账号授权",
					"确认 OAuth 客户端已启用 Gmail API，并带 https://mail.google.com/ 权限",
					"如果客户端还是「测试」状态，把这个邮箱加入测试用户",
				},
				Link:      "https://myaccount.google.com/permissions",
				LinkLabel: "查看 Google 授权",
			}, true
		case "outlook":
			return AuthHint{
				Kind:    "oauth-expired",
				Summary: "Microsoft 拒绝了这次的 OAuth 令牌，需要重新授权。",
				Steps: []string{
					"点「重新登录」再走一次 Microsoft 账号授权",
					"确认 Entra 应用允许 IMAP.AccessAsUser.All 与 SMTP.Send",
				},
				Link:      "https://account.live.com/consent/Manage",
				LinkLabel: "管理 Microsoft 授权",
			}, true
		}
	}

	if isAuthError(err) {
		return providerAuthHint(provider, msg), true
	}

	if strings.Contains(msg, "certificate") || strings.Contains(msg, "x509") ||
		strings.Contains(msg, "tls") || strings.Contains(msg, "ssl") ||
		strings.Contains(msg, "handshake") {
		if provider == "custom" || provider == "" {
			return AuthHint{
				Kind:    "tls",
				Summary: "安全连接没有建立成功，通常不是密码问题。",
				Steps: []string{
					"确认端口与加密方式匹配：993/465 用 SSL/TLS，143/587 用 STARTTLS",
					"公司邮箱如果使用自签名证书，请让管理员提供正确的服务器地址",
					"换一个网络（例如手机热点）再试一次",
				},
			}, true
		}
	}
	if strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "no such host") || strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "network is unreachable") || strings.Contains(msg, "connectex") ||
		strings.Contains(msg, "dial tcp") || strings.Contains(msg, "connection reset") {
		return AuthHint{
			Kind:    "network",
			Summary: "连不上邮件服务器，请检查网络、代理或防火墙。",
			Steps: []string{
				"确认电脑可以正常上网",
				"如果开了代理或 VPN，先关闭再试",
				"公司网络可能封了 993/465 端口，换一个网络试试",
			},
		}, true
	}
	return AuthHint{
		Kind:    "unknown",
		Summary: "登录没有成功，服务器返回了未识别的错误。",
		Steps: []string{
			"确认邮箱地址、密码或授权码是否正确",
			"在浏览器登录邮箱网页版，确认账号可以正常使用",
			"尝试「手动配置」并核对 IMAP/SMTP 地址与端口",
		},
	}, true
}

func providerAuthHint(provider, msg string) AuthHint {
	switch provider {
	case "gmail":
		if strings.Contains(msg, "application-specific password") ||
			strings.Contains(msg, "web login required") ||
			strings.Contains(msg, "please log in with your web browser") {
			return AuthHint{
				Kind:    "app-password",
				Summary: "Gmail 拒绝了普通密码，需要应用专用密码。",
				Steps: []string{
					"在 Google 账号中开启两步验证",
					"生成 16 位应用专用密码，粘贴到密码框",
					"或在登录页点击「使用 Google 账号登录」",
				},
				Link:      "https://myaccount.google.com/apppasswords",
				LinkLabel: "生成应用专用密码",
			}
		}
		return AuthHint{
			Kind:    "app-password",
			Summary: "Gmail 不接受账号密码直连，需要应用专用密码或 Google 账号授权。",
			Steps: []string{
				"在 Google 账号中开启两步验证",
				"生成 16 位应用专用密码，粘贴到密码框",
				"或在登录页点击「使用 Google 账号登录」",
			},
			Link:      "https://myaccount.google.com/apppasswords",
			LinkLabel: "生成应用专用密码",
		}
	case "outlook":
		return AuthHint{
			Kind:    "oauth-required",
			Summary: "Microsoft 已停用 Outlook 的基本认证，必须使用 Microsoft 账号授权。",
			Steps: []string{
				"在登录页点击「使用 Microsoft 账号登录」",
				"应用密码已不再可用，普通密码也无法绕过",
				"公司或学校账号需要管理员允许 IMAP 和 OAuth",
				"确认已在 Outlook 网页版开启 POP/IMAP",
			},
			Link:      "https://support.microsoft.com/zh-cn/support/known-issues/modern-authentication-methods-now-needed-to-continue-syncing-outlook-email-in-non-microsoft-email-ap",
			LinkLabel: "了解 Microsoft 的要求",
		}
	case "qq":
		return AuthHint{
			Kind:    "auth-code",
			Summary: "QQ 邮箱需要 16 位客户端授权码，QQ 登录密码不能用于 IMAP/SMTP。",
			Steps: []string{
				"在 QQ 邮箱网页版进入 设置 → 账号",
				"开启 IMAP/SMTP 服务并按提示完成短信验证",
				"生成 16 位授权码，粘贴到密码框",
			},
			Link:      "https://mail.qq.com",
			LinkLabel: "打开 QQ 邮箱设置",
		}
	case "163", "126", "yeah", "188":
		return AuthHint{
			Kind:    "auth-code",
			Summary: "网易邮箱需要使用客户端授权码，不能填写网页登录密码。",
			Steps: []string{
				"在网易邮箱网页版进入 设置 → POP3/SMTP/IMAP",
				"开启 IMAP/SMTP 服务并生成客户端授权码",
				"把授权码粘贴到密码框",
			},
			Link:      "https://mail.163.com",
			LinkLabel: "打开网易邮箱设置",
		}
	case "aliyun", "aliyun-qiye":
		return AuthHint{
			Kind:    "admin-required",
			Summary: "阿里邮箱默认禁止第三方客户端登录，需要先开通权限。",
			Steps: []string{
				"由邮箱管理员开启「第三方客户端登录权限」",
				"确认账号已开启 IMAP/SMTP 服务",
				"在网页版设置「第三方客户端安全密码」，用它登录",
			},
			Link:      "https://help.aliyun.com/zh/document_detail/438661.html",
			LinkLabel: "查看阿里邮箱设置",
		}
	case "exmail":
		return AuthHint{
			Kind:    "admin-required",
			Summary: "腾讯企业邮需要管理员开启 IMAP/SMTP 服务。",
			Steps: []string{
				"让管理员在管理后台开启 IMAP/SMTP",
				"使用登录密码或客户端专用密码",
				"确认账号没有被限制第三方客户端登录",
			},
			Link:      "https://exmail.qq.com",
			LinkLabel: "打开腾讯企业邮",
		}
	case "139":
		return AuthHint{
			Kind:    "auth-code",
			Summary: "139 邮箱默认关闭 IMAP，需要先在网页版开启服务。",
			Steps: []string{
				"在 139 邮箱网页版进入 设置 → 邮箱协议设置",
				"开启 IMAP/SMTP 服务",
				"如果账号使用授权码，请填授权码而不是登录密码",
			},
			Link:      "https://mail.10086.cn",
			LinkLabel: "打开 139 邮箱",
		}
	case "189":
		return AuthHint{
			Kind:    "auth-code",
			Summary: "189 邮箱需要先在网页版开启 IMAP/SMTP 服务。",
			Steps: []string{
				"在 189 邮箱网页版进入设置，开启 IMAP/SMTP",
				"确认使用的是客户端授权码（如有）",
			},
		}
	case "icloud":
		return AuthHint{
			Kind:    "app-password",
			Summary: "iCloud 邮箱需要使用 Apple ID 应用专用密码。",
			Steps: []string{
				"在 Apple ID 安全设置中生成应用专用密码",
				"把生成的密码粘贴到密码框",
			},
			Link:      "https://appleid.apple.com",
			LinkLabel: "打开 Apple ID",
		}
	case "yahoo":
		return AuthHint{
			Kind:    "app-password",
			Summary: "Yahoo 邮箱需要使用应用密码。",
			Steps: []string{
				"在 Yahoo 账号安全设置中生成应用密码",
				"把生成的密码粘贴到密码框",
			},
			Link:      "https://login.yahoo.com/account/security",
			LinkLabel: "生成 Yahoo 应用密码",
		}
	case "yahoo-jp":
		return AuthHint{
			Kind:    "app-password",
			Summary: "Yahoo! JAPAN 邮箱需要使用应用密码，并在网页版允许客户端访问。",
			Steps: []string{
				"在 Yahoo! JAPAN 网页版设置中允许 IMAP/POP/SMTP",
				"如果开启了两步验证，请生成应用密码",
				"把应用密码粘贴到密码框",
			},
			Link:      "https://account.edit.yahoo.co.jp/security",
			LinkLabel: "打开 Yahoo! JAPAN 安全设置",
		}
	case "fastmail":
		return AuthHint{
			Kind:    "app-password",
			Summary: "Fastmail 需要使用应用密码。",
			Steps: []string{
				"在 Fastmail 设置的 App Passwords 中生成一个密码",
				"把生成的密码粘贴到密码框",
			},
			Link:      "https://app.fastmail.com/settings/security/apps",
			LinkLabel: "生成 Fastmail 应用密码",
		}
	case "zoho":
		return AuthHint{
			Kind:    "app-password",
			Summary: "Zoho Mail 需要开启 IMAP 并使用应用专用密码。",
			Steps: []string{
				"在 Zoho 账号安全设置中开启 IMAP",
				"生成应用专用密码并粘贴到密码框",
			},
			Link:      "https://accounts.zoho.com/home#security",
			LinkLabel: "打开 Zoho 安全设置",
		}
	case "yandex":
		return AuthHint{
			Kind:    "app-password",
			Summary: "Yandex 邮箱需要使用应用密码。",
			Steps: []string{
				"在 Yandex ID 安全设置中创建应用密码",
				"把生成的密码粘贴到密码框",
			},
			Link:      "https://id.yandex.com/security/app-passwords",
			LinkLabel: "创建 Yandex 应用密码",
		}
	case "aol":
		return AuthHint{
			Kind:    "app-password",
			Summary: "AOL 邮箱需要使用应用密码。",
			Steps: []string{
				"在 AOL 账号安全设置中生成应用密码",
				"把生成的密码粘贴到密码框",
			},
			Link:      "https://login.aol.com/account/security",
			LinkLabel: "生成 AOL 应用密码",
		}
	case "gmx":
		return AuthHint{
			Kind:    "app-password",
			Summary: "GMX 需要开启 IMAP/POP3 并使用应用密码。",
			Steps: []string{
				"在 GMX 设置中开启 IMAP/POP3",
				"生成应用密码并粘贴到密码框",
			},
			Link:      "https://www.gmx.com",
			LinkLabel: "打开 GMX 设置",
		}
	case "mailru":
		return AuthHint{
			Kind:    "app-password",
			Summary: "Mail.ru 需要使用应用密码。",
			Steps: []string{
				"在 Mail.ru 账号安全设置中创建应用密码",
				"把生成的密码粘贴到密码框",
			},
			Link:      "https://account.mail.ru/security",
			LinkLabel: "创建 Mail.ru 应用密码",
		}
	}
	return AuthHint{
		Kind:    "auth",
		Summary: "服务器拒绝了登录，请检查账号、密码或授权码。",
		Steps: []string{
			"确认用户名填写的是完整邮箱地址",
			"确认服务商已开启 IMAP/SMTP",
			"如果服务商要求授权码或应用密码，请使用那个而不是登录密码",
			"公司邮箱请联系管理员确认账号未被限制",
		},
	}
}

// accountProviderKey resolves the provider from the account, then from the
// server host, then from the address domain. This catches custom domains hosted
// by Gmail or Microsoft 365 whose Provider field is still "custom".
func accountProviderKey(account Account) string {
	provider := strings.ToLower(strings.TrimSpace(account.Provider))
	if provider == "163vip" || provider == "126vip" {
		// NetEase VIP shares the same authorization-code rules as 163/126.
		provider = "163"
	}
	if provider == "zoho-cn" || provider == "zoho-eu" || provider == "zoho-org" {
		provider = "zoho"
	}
	if provider != "" && provider != "custom" {
		return provider
	}
	host := strings.ToLower(strings.TrimSpace(account.IMAP.Host))
	switch {
	case strings.HasSuffix(host, "gmail.com"), strings.HasSuffix(host, "googlemail.com"):
		return "gmail"
	case strings.HasSuffix(host, "outlook.office365.com"), strings.HasSuffix(host, "outlook.com"),
		strings.HasSuffix(host, "hotmail.com"), strings.HasSuffix(host, "live.com"):
		return "outlook"
	case strings.HasSuffix(host, "imap.qq.com"), strings.HasSuffix(host, "exmail.qq.com"):
		return "qq"
	case strings.HasSuffix(host, "imap.163.com"), strings.HasSuffix(host, "imap.126.com"),
		strings.HasSuffix(host, "imap.yeah.net"), strings.HasSuffix(host, "imap.188.com"),
		strings.HasSuffix(host, "imap.vip.163.com"), strings.HasSuffix(host, "imap.vip.126.com"):
		return "163"
	case strings.HasSuffix(host, "imap.aliyun.com"), strings.HasSuffix(host, "imap.qiye.aliyun.com"):
		return "aliyun"
	}
	return providerForDomain(domainOfEmail(account.Email))
}
