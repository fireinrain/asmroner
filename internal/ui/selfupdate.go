package ui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fireinrain/asmroner/internal/selfupdate"
)

type selfUpdateMsg struct {
	latest  string
	newer   bool
	updated bool
	err     error
}

func selfUpdateCmd(proxy string, checkOnly, force bool) tea.Cmd {
	return func() tea.Msg {
		client, err := selfupdate.NewClient(proxy)
		if err != nil {
			return selfUpdateMsg{err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		release, newer, err := selfupdate.Check(ctx, client)
		if err != nil {
			return selfUpdateMsg{err: err}
		}
		latest := strings.TrimPrefix(release.TagName, "v")
		if checkOnly || (!force && !newer) {
			return selfUpdateMsg{latest: latest, newer: newer}
		}
		if _, err := selfupdate.Apply(ctx, client, release); err != nil {
			return selfUpdateMsg{err: err}
		}
		return selfUpdateMsg{latest: latest, newer: true, updated: true}
	}
}

func (m *Model) handleSelfUpdate(msg selfUpdateMsg) tea.Cmd {
	if msg.err != nil {
		m.setToast("更新失败：" + describeErr(msg.err))
		return nil
	}
	switch {
	case msg.updated:
		m.setStatus("已更新到 v" + msg.latest + "，重启后生效")
	case msg.newer:
		m.setStatus("发现新版本 v" + msg.latest + "，执行 :update 安装")
	default:
		m.setStatus("已是最新版本 v" + msg.latest)
	}
	return nil
}

func (m *Model) versionLine() string {
	return fmt.Sprintf("asmroner v%s · %s %s/%s · github.com/%s",
		selfupdate.Version, runtime.Version(), runtime.GOOS, runtime.GOARCH, selfupdate.Repo)
}
