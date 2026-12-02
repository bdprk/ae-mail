// Command devseed fills the local cache with sample messages so the UI can be
// exercised without a live mail server. It is a development tool only.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"ae-mail/internal/mail"
	"ae-mail/internal/store"
)

func main() {
	dir := flag.String("db", "", "cache directory (the one holding ae-mail.db)")
	account := flag.String("account", "test@example.com", "account id to seed")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "missing -db")
		os.Exit(2)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, *dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open:", err)
		os.Exit(1)
	}
	defer st.Close()

	now := time.Now()
	type seed struct {
		uid     uint32
		from    [2]string
		subject string
		preview string
		body    string
		seen    bool
		flagged bool
		age     time.Duration
	}
	items := []seed{
		{101, [2]string{"GitHub", "notifications@github.com"}, "构建失败：ae-mail / build (windows)", "工作流 build 在 main 分支失败，点击查看日志。", "你好 trevv：\n\n工作流 build 在 main 分支的提交 3f2a91c 上失败。\n\n失败步骤：go test ./...\n日志摘要：internal/store 测试超时。\n\n请尽快处理。\n\n— GitHub Actions", false, false, 25 * time.Minute},
		{102, [2]string{"林可", "linke@studio.example.com"}, "设计稿评审会议纪要（周四）", "附件是本周评审的结论，主界面间距统一到 12。", "各位：\n\n周四评审结论如下：\n1. 主界面左右留白统一 12，列表行高 76。\n2. 阅读区标题字号 24，正文 15。\n3. 侧栏分组标题保持 12 号灰色。\n\n有异议请在明天中午前回复。\n\n林可", true, false, 3 * time.Hour},
		{103, [2]string{"京东", "order@jd.example.com"}, "你的订单已发货", "订单 8827301 已由顺丰发出，预计明天送达。", "尊敬的用户：\n\n您的订单 8827301 已发货。\n承运商：顺丰速运\n运单号：SF1234567890\n预计送达：明天 18:00 前\n\n感谢您的购买。", true, false, 26 * time.Hour},
		{104, [2]string{"AE Mail", "hello@ae-mail.example.com"}, "欢迎使用 AE Mail", "三步完成配置：添加账户、同步、开始写信。", "欢迎使用 AE Mail。\n\n这是一款原生 Windows 邮件客户端：\n· 直接连接 IMAP / SMTP，不经过任何中转；\n· 邮件缓存在本机，离线也能查看；\n· 不使用 WebView，界面全部原生绘制。\n\n在设置里可以添加你的第一个账户。", true, true, 50 * time.Hour},
		{105, [2]string{"财务部", "finance@corp.example.com"}, "季度预算表 v2 请确认", "预算表已按上周会议调整，请在本周五前确认。", "各位负责人：\n\nQ4 预算表 v2 已更新：\n· 市场费用下调 8%\n· 研发人力上调 5%\n· 差旅维持不变\n\n请在周五 18:00 前回复确认。\n\n财务部", false, false, 5 * time.Hour},
		{106, [2]string{"王砚", "wangyan@corp.example.com"}, "Re: 项目排期与依赖", "后端接口周三前给到，前端可以先按 mock 开发。", "收到，排期没问题。\n\n后端接口周三前给到第一版，前端可以先按 mock 开发，联调放在周四下午。\n\n王砚", true, false, 8 * time.Hour},
	}

	var summaries []mail.MessageSummary
	for _, it := range items {
		summaries = append(summaries, mail.MessageSummary{
			UID:       it.uid,
			MessageID: fmt.Sprintf("<seed-%d@example.com>", it.uid),
			From:      mail.Address{Name: it.from[0], Email: it.from[1]},
			To:        []mail.Address{{Name: "测试账户", Email: *account}},
			Subject:   it.subject,
			Preview:   it.preview,
			Date:      now.Add(-it.age),
			Size:      2048,
			Seen:      it.seen,
			Flagged:   it.flagged,
		})
	}
	if err := st.SaveSummaries(ctx, *account, "inbox", summaries); err != nil {
		fmt.Fprintln(os.Stderr, "save:", err)
		os.Exit(1)
	}
	for _, it := range items {
		if err := st.SaveBody(ctx, *account, "inbox", it.uid, it.body, ""); err != nil {
			fmt.Fprintln(os.Stderr, "body:", err)
			os.Exit(1)
		}
	}
	// SaveBody marks messages seen; restore the intended flags afterwards.
	for _, it := range items {
		if err := st.SetSeen(ctx, *account, "inbox", it.uid, it.seen); err != nil {
			fmt.Fprintln(os.Stderr, "seen:", err)
			os.Exit(1)
		}
		if it.flagged {
			if err := st.SetFlagged(ctx, *account, "inbox", it.uid, true); err != nil {
				fmt.Fprintln(os.Stderr, "flag:", err)
				os.Exit(1)
			}
		}
	}
	n, _ := st.CountUnread(ctx, *account)
	fmt.Printf("seeded %d messages, unread=%d, fts=%v\n", len(items), n, st.FTS())
}
