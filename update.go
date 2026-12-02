package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"
)

// checkUpdates asks the signed update feed, when this build has one, and
// reports the answer in the About section. A newer version can then be
// downloaded and installed in place, without opening a browser.
func (a *app) checkUpdates() {
	if a.updateChecking || a.installingUpdate {
		return
	}
	a.updateChecking = true
	a.pendingUpdate = nil
	a.updateStatus = "正在检查…"
	a.win.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		up, err := mygo.Updater.Check(ctx)
		a.win.Update(func() {
			a.updateChecking = false
			switch {
			case errors.Is(err, mygo.ErrUpdatesDisabled):
				a.updateStatus = "当前版本 " + mygo.App.Version() + "，此构建未配置更新源"
			case err != nil:
				a.updateStatus = "检查失败：" + connectionError(err)
			case up == nil:
				a.updateStatus = "已是最新版本"
			default:
				a.pendingUpdate = up
				a.updateStatus = "发现新版本 " + up.Version
			}
			a.win.Invalidate()
		})
	}()
}

// installUpdate downloads the update found by checkUpdates, verifies its
// signature, replaces the installed app and relaunches it.
func (a *app) installUpdate() {
	up := a.pendingUpdate
	if up == nil || a.installingUpdate {
		return
	}
	a.installingUpdate = true
	a.updateStatus = "正在下载 " + up.Version + "…"
	a.win.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := up.Install(ctx, func(done, total int64) {
			if total <= 0 {
				return
			}
			pct := int(done * 100 / total)
			a.win.Update(func() {
				a.updateStatus = fmt.Sprintf("正在下载 %s… %d%%", up.Version, pct)
				a.win.Invalidate()
			})
		})
		if err != nil {
			a.win.Update(func() {
				a.installingUpdate = false
				a.updateStatus = "更新失败：" + connectionError(err)
				a.win.Invalidate()
			})
			return
		}
		a.win.Update(func() {
			a.updateStatus = "已安装 " + up.Version + "，正在重启…"
			a.win.Invalidate()
		})
		time.Sleep(600 * time.Millisecond)
		mygo.App.Relaunch()
	}()
}
