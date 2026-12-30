package desktop

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/overlay"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo"
)

type composerState struct {
	actionEntries []durable.SessionActionEntry
	queued        []durable.Submission
}

func extractSkill(text string) (string, string) {
	if rest, ok := strings.CutPrefix(text, "@skill:"); ok {
		name, args, _ := strings.Cut(rest, " ")
		if name != "" && !strings.ContainsAny(name, "/\\\n\t") {
			return name, args
		}
	}
	return "", text
}

func (a *app) localText(en, zh string) string {
	if a.locale() == localeZhHans {
		return zh
	}
	return en
}

func (a *app) composerActions() []dcomp.ComposerAction {
	var items []dcomp.ComposerAction
	for _, x := range [][3]string{
		{"new", "New chat", "新建对话"}, {"resume", "Resume a session", "继续历史会话"},
		{"model", "Select model", "选择模型"}, {"thinking", "Reasoning effort", "推理强度"},
		{"skills", "Use a skill", "使用技能"}, {"templates", "Prompt templates", "提示词模板"}, {"followup", "Send after this task", "当前任务完成后发送"},
		{"queue", "Review queued messages", "查看排队消息"}, {"take", "Return queue to draft", "将排队消息取回草稿"},
		{"name", "Rename session", "重命名会话"}, {"session", "Session usage and cost", "会话用量与费用"},
		{"tree", "Switch history branch", "切换历史分支"}, {"fork", "Fork from a message", "从消息创建分支"},
		{"clone", "Duplicate session", "复制会话"}, {"compact", "Compact context", "压缩上下文"},
		{"copy", "Copy last response", "复制最后回复"}, {"import", "Import JSONL", "导入 JSONL"},
		{"export", "Export JSONL", "导出 JSONL"}, {"html", "Export HTML", "导出 HTML"},
		{"share", "Share conversation", "分享对话"}, {"terminal", "Open terminal", "打开终端"}, {"shell", "Run command in context", "运行命令并加入上下文"}, {"private-shell", "Run outside model context", "运行命令但不发给模型"},
		{"files", "Review changes", "审查文件变更"}, {"mcp", "Manage MCP", "管理 MCP"},
		{"providers", "Accounts and models", "账号与模型"}, {"trust", "Permissions", "权限设置"},
		{"reload", "Reload resources", "重新加载资源"}, {"hotkeys", "Keyboard shortcuts", "快捷键"},
		{"settings", "Settings", "设置"}, {"debug", "Copy diagnostics", "复制诊断信息"},
		{"quit", "Close window", "关闭窗口"}, {"find", "Find in conversation", "在对话中查找"},
		{"toggle-thinking", "Toggle thinking visibility", "切换思考过程显示"},
		{"expand-tools", "Expand tool outputs", "展开所有工具输出"}, {"collapse-tools", "Collapse tool outputs", "折叠所有工具输出"},
	} {
		items = append(items, dcomp.ComposerAction{ID: x[0], Label: a.localText(x[1], x[2]), Description: x[0]})
	}
	return items
}

func (a *app) invokeAction(id string) {
	switch id {
	case "find":
		a.openFindBar()
		return
	case "toggle-thinking":
		a.toggleThinking()
		return
	case "expand-tools":
		a.setToolsExpanded(true)
		return
	case "collapse-tools":
		a.setToolsExpanded(false)
		return
	}
	if a.busy || a.picking {
		return
	}
	s := a.snap.Session
	a.notice = ""
	switch id {
	case "new":
		a.newChat()
	case "resume":
		a.show("search")
	case "model", "thinking":
		if a.isActiveSession() {
			a.notice = a.localText("Wait for this turn to finish.", "请等待本轮结束。")
			break
		}
		if a.promptState.Open != nil {
			a.promptState.Query.Set("")
			a.promptState.Index.Set(-1)
			a.promptState.Open.Set(true)
		} else {
			a.show("model")
		}
	case "templates":
		a.loadRuntimeSettings(false)
		a.show("templates")
	case "skills":
		a.loadRuntimeSettings(false)
		if menu := &a.promptState.Mention; menu.Open != nil {
			menu.Query.Set("")
			menu.Index.Set(0)
			menu.Open.Set(true)
		}
	case "providers":
		a.settings("providers")
	case "settings":
		a.settings("general")
	case "trust":
		a.settings("security")
	case "hotkeys":
		a.settings("shortcuts")
	case "mcp":
		a.plugins.init()
		a.plugins.tabSig.Set(1)
		a.settings("plugins")
	case "reload":
		a.fileRefCache = nil
		a.loadRuntimeSettings(true)
		if a.c != nil {
			a.load(s.ID, "", nil)
		}
	case "terminal":
		a.openSideTab("terminal")
	case "files":
		a.openSideFilesList()
	case "quit":
		if a.window != nil {
			a.window.Close()
		}
	case "debug":
		a.copyToClipboard(fmt.Sprintf("Brus\n%s\nModel: %s\nStatus: %s\nTasks: %d\nEvents: %d", a.connection, s.Model, s.Status, len(a.snap.Tasks), a.snap.Sequence))
	default:
		if s.ID == "" {
			a.notice = a.localText("Open a session first.", "请先打开会话。")
			break
		}
		switch id {
		case "name":
			a.openRenameDialog(s)
		case "session":
			if !a.summaryOpen {
				a.toggleSummary()
			}
		case "copy":
			for i := len(a.snap.Entries) - 1; i >= 0; i-- {
				m := a.snap.Entries[i].Message
				if m.Role == "assistant" && m.Content != "" {
					a.copyToClipboard(m.Content)
					return
				}
			}
			a.notice = a.localText("No response to copy.", "暂无可复制的回复。")
		case "queue":
			a.queueAction("list", "", false)
		case "take":
			a.queueAction("take", "", false)
		case "tree", "fork":
			a.requestSession(durable.SessionActionRequest{Action: "tree"}, id)
		case "compact", "shell", "private-shell":
			a.show(id)
		case "clone":
			a.requestSession(durable.SessionActionRequest{Action: id, Title: s.Title + " · " + a.localText("Copy", "副本")}, id)
		case "share", "import", "export", "html":
			a.sessionFile(id)
		}
	}
	a.bump()
}

func (a *app) requestSession(req durable.SessionActionRequest, target string) {
	api, ok := a.c.(client.SessionActions)
	if !ok {
		a.notice = a.localText("Session actions unavailable.", "当前服务不支持会话操作。")
		a.bump()
		return
	}
	id, ctx, epoch := a.snap.Session.ID, a.ctx, a.epoch
	a.busy = true
	a.bump()
	a.runAsync(func() {
		res, err := api.SessionAction(ctx, id, req)
		a.postUI(func() {
			if epoch != a.epoch {
				return
			}
			a.busy = false
			if err != nil {
				a.notice = err.Error()
				return
			}
			switch req.Action {
			case "tree":
				a.actionEntries = res.Entries
				a.show(target)
			case "fork", "clone", "import":
				if req.Action == "fork" && res.Text != "" {
					a.storeDraft(navLocation{session: res.ID}, draftState{input: res.Text})
				}
				a.openSession(res.ID)
			case "compact":
				a.load(id, "", nil)
			}
		})
	})
}

func (a *app) actionOptions(kind, query string) (string, string, []overlay.CommandOption) {
	var rows []overlay.CommandOption
	add := func(label, hint string, run func()) {
		rows = append(rows, overlay.CommandOption{Title: label, Hint: hint, Run: run})
	}
	title := ""
	for _, item := range a.composerActions() {
		if item.ID == kind {
			title = item.Label
			break
		}
	}
	ph := a.localText("Filter messages", "筛选消息")
	switch kind {
	case "templates":
		ph = a.localText("Search templates", "搜索提示词模板")
		seen := map[string]bool{}
		for _, tmpl := range a.rt.view.Templates {
			if seen[tmpl.Name] || tmpl.Workspace != "" && tmpl.Workspace != a.currentWorkspaceName() {
				continue
			}
			seen[tmpl.Name] = true
			if !matches(tmpl.Name+" "+tmpl.Description, query) {
				continue
			}
			add(tmpl.Name, tmpl.Description, func() {
				a.input = applyTemplate(tmpl.Body, a.inputSig.Peek())
				setSig(a.inputSig, a.input)
			})
		}
	case "shell", "private-shell":
		ph = a.localText("Enter a shell command", "输入终端命令")
		if strings.TrimSpace(query) != "" {
			add(title, a.currentWorkspaceName(), func() { a.runShellCommand(query, kind == "shell") })
		}
	case "compact":
		ph = a.localText("Optional instructions", "补充压缩要求（可选）")
		add(title, "", func() { a.requestSession(durable.SessionActionRequest{Action: "compact", Text: query}, "") })
	case "tree", "fork":
		for _, e := range a.actionEntries {
			if kind == "fork" && e.Role != "user" {
				continue
			}
			if !matches(e.Role+" "+e.Text, query) {
				continue
			}
			text := strings.Join(strings.Fields(e.Text), " ")
			if text == "" {
				text = e.Role
			}
			chars := []rune(text)
			label := fmt.Sprintf("#%d %s", e.ID, string(chars[:min(70, len(chars))]))
			hint := fmt.Sprintf("%s ← #%d", e.Role, e.ParentID)
			add(label, hint, func() {
				session := a.snap.Session
				if kind == "fork" {
					a.requestSession(durable.SessionActionRequest{Action: "fork", EntryID: e.ID, Title: session.Title + " · " + a.localText("Fork", "分支")}, "")
					return
				}
				if tc, ok := a.c.(client.TreeClient); ok {
					a.load(session.ID, "", func(ctx context.Context) error { return tc.SwitchBranch(ctx, session.ID, e.ID) })
				}
			})
		}
	case "queue":
		for _, q := range a.queued {
			if !matches(q.Prompt, query) {
				continue
			}
			hint := a.localText("Follow-up", "后续任务")
			if q.Steer {
				hint = a.localText("Steering", "调整当前任务")
			}
			add(q.Prompt, hint+" · "+a.localText("Edit", "编辑"), func() { a.queueAction("take", q.Key, false) })
			add(a.localText("Move to front", "移到队首"), hint, func() { a.queueAction("first", q.Key, false) })
		}
	}
	return title, ph, rows
}

func (a *app) stopAndRecall() { a.queueAction("take", "", true) }

func (a *app) queueAction(action, key string, stop bool) {
	s := a.snap.Session
	if a.busy || s.ID == "" || a.c == nil {
		return
	}
	backend, ctx, epoch := a.c, a.ctx, a.epoch
	q, ok := backend.(client.QueueClient)
	if !ok && !stop {
		a.notice = a.localText("Queue unavailable.", "队列不可用。")
		a.bump()
		return
	}
	a.busy = true
	a.bump()
	a.runAsync(func() {
		var messages []durable.Submission
		var err error
		if ok {
			messages, err = q.QueuedInput(ctx, s.ID, durable.QueueRequest{Action: action, Key: key, Run: s.Run})
		}
		if stop {
			err = errors.Join(err, backend.Abort(ctx, s.Run))
		}
		a.postUI(func() {
			if epoch != a.epoch {
				return
			}
			a.busy = false
			if err != nil {
				a.notice = err.Error()
			}
			switch action {
			case "list":
				if err == nil {
					a.queued = messages
					a.show("queue")
				}
			case "first":
				if err == nil {
					a.queueAction("list", "", false)
				}
			case "take":
				var parts []string
				for _, m := range messages {
					parts = append(parts, m.Prompt)
					for _, im := range m.Images {
						data, e := base64.StdEncoding.DecodeString(im.Base64)
						if e == nil {
							a.images = append(a.images, imageAttachment{name: fmt.Sprintf("image-%d.%s", len(a.images)+1, strings.TrimPrefix(im.MediaType, "image/")), data: data})
						}
					}
				}
				if len(parts) > 0 {
					if a.input != "" {
						parts = append(parts, a.input)
					}
					a.input = strings.Join(parts, "\n\n")
					setSig(a.inputSig, a.input)
					a.rememberDraft(a.currentDraftLocation())
				}
			}
			a.bump()
		})
	})
}

func (a *app) sessionFile(kind string) {
	api, ok := a.c.(client.SessionActions)
	if !ok || a.window == nil {
		return
	}
	win, session, ctx, epoch := a.window, a.snap.Session, a.ctx, a.epoch
	a.picking = true
	a.runAsync(func() {
		var err error
		var result durable.SessionActionResult
		defer func() {
			a.postUI(func() {
				a.picking = false
				if a.epoch != epoch {
					return
				}
				if err != nil {
					a.notice = err.Error()
					return
				}
				if kind == "import" && result.ID != "" {
					a.openSession(result.ID)
				}
				if kind == "share" && result.Text != "" {
					if e := win.Share(mygo.ShareOptions{Title: session.Title, Text: result.Text}); e != nil {
						a.notice = e.Error()
					}
				}
			})
		}()
		if kind == "import" {
			var paths []string
			paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "JSONL"})
			if err != nil || len(paths) == 0 {
				return
			}
			var f *os.File
			f, err = os.Open(paths[0])
			if err != nil {
				return
			}
			defer f.Close()
			var data []byte
			data, err = io.ReadAll(io.LimitReader(f, (20<<20)+1))
			if err != nil {
				return
			}
			if len(data) > 20<<20 {
				err = errors.New("JSONL exceeds 20 MiB")
				return
			}
			result, err = api.SessionAction(ctx, session.ID, durable.SessionActionRequest{Action: "import", Text: string(data)})
			return
		}
		format, ext := "export", ".jsonl"
		if kind == "html" {
			format, ext = "html", ".html"
		}
		var path string
		if kind != "share" {
			path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, DefaultPath: "brus-session" + ext})
			if err != nil || path == "" {
				return
			}
		}
		result, err = api.SessionAction(ctx, session.ID, durable.SessionActionRequest{Action: format})
		if err == nil && path != "" {
			err = os.WriteFile(path, []byte(result.Text), 0600)
		}
	})
}

func (a *app) runShellCommand(command string, include bool) bool {
	command = strings.TrimSpace(command)
	if command == "" {
		a.notice = a.localText("Enter a shell command.", "请输入终端命令。")
		a.bump()
		return false
	}
	if a.c == nil {
		a.notice = a.localText("Shell is unavailable while disconnected.", "未连接服务，无法运行终端命令。")
		a.bump()
		return false
	}
	if a.isActiveSession() || a.busy || a.picking {
		a.notice = a.localText("Wait for this task to finish.", "请等待当前任务结束。")
		a.bump()
		return false
	}
	id, backend := a.snap.Session.ID, a.c
	mode := "exclude"
	if include {
		mode = "include"
	}
	sub := durable.Submission{Key: rand.Text(), Command: mode, Prompt: command}
	var spec durable.Session
	if id == "" {
		profile := durable.SubmissionProfile{Mode: "trust"}
		if len(a.info.Models) > 0 {
			mi := a.model
			if mi < 0 || mi >= len(a.info.Models) {
				mi = 0
			}
			profile.Model = a.info.Models[mi]
			if a.mode >= 0 && a.mode < len(sessionModes) {
				profile.Mode = sessionModes[a.mode]
			}
			ei := a.effort
			if ei < 0 || ei >= len(dcomp.EffortLevels) {
				ei = 0
			}
			profile.Effort = dcomp.EffortLevels[ei]
		}
		ws := a.draftWorkspace()
		if ws == "" {
			a.notice = a.localText("Choose a workspace before running a shell command.", "请先选择工作区再运行终端命令。")
			a.bump()
			return false
		}
		title := []rune(command)
		spec = durable.Session{
			Workspace: ws,
			Model:     profile.Model,
			Effort:    profile.Effort,
			Mode:      profile.Mode,
			Title:     string(title[:min(25, len(title))]),
		}
	}
	a.openSideTab("output")
	a.loadRequestSession(id, "", func(ctx context.Context, sessionID *string) error {
		if *sessionID == "" {
			created, err := backend.Create(ctx, spec)
			if err != nil {
				return err
			}
			*sessionID = created
		}
		_, err := backend.Schedule(ctx, *sessionID, sub)
		return err
	}, false)
	return true
}
