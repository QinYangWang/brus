package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

const maxPromptBytes = 128 << 10

type attachment struct{ name, body string }

func readAttachments(paths []string) ([]attachment, error) {
	var files []attachment
	remaining := maxPromptBytes
	for _, path := range paths {
		name := filepath.Base(path)
		stat, err := os.Lstat(path)
		if err != nil || !stat.Mode().IsRegular() {
			return nil, errors.New("只能添加可读取的普通文件")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("无法读取 %s", name)
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(remaining)+1))
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("无法读取 %s", name)
		}
		remaining -= len(data) + len(name) + 1
		if remaining < 0 {
			return nil, errors.New("附件总大小超过 128 KiB")
		}
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("%s 不是 UTF-8 文本文件", name)
		}
		files = append(files, attachment{name, string(data)})
	}
	return files, nil
}

func promptText(text string, files []attachment) (string, error) {
	var b strings.Builder
	// Keep file contents out of the offline provider's command arguments.
	for _, f := range files {
		fmt.Fprintf(&b, "--- 附件 %q ---\n%s\n--- 附件结束 ---\n\n", f.name, f.body)
	}
	b.WriteString(text)
	if b.Len() > maxPromptBytes {
		return "", errors.New("消息与附件合计不能超过 128 KiB")
	}
	return b.String(), nil
}

func (a *app) clearDraft() {
	a.draftID++
	a.input = ""
	a.files = nil
	if a.inputSig != nil {
		setSig(a.inputSig, "")
	}
}

func (a *app) attach() {
	if a.busy || a.picking {
		return
	}
	a.picking = true
	id := a.draftID
	a.notice = ""
	a.bump()
	win := a.window
	title := a.tr("attDialogTitle")
	msg := a.tr("attDialogMsg")
	openFailed := a.tr("attOpenFailed")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Multiple: true, Title: title, Message: msg})
		var files []attachment
		if err == nil {
			files, err = readAttachments(paths)
		} else {
			err = errors.New(openFailed)
		}
		if a.ctx.Err() != nil {
			return
		}
		a.dispatch(func() {
			a.picking = false
			if id != a.draftID {
				a.bump()
				return
			}
			if err != nil {
				a.notice = err.Error()
				a.bump()
				return
			}
			if len(files) == 0 {
				a.bump()
				return
			}
			all := append(a.files, files...)
			if _, e := promptText("", all); e != nil {
				a.notice = e.Error()
				a.bump()
				return
			}
			a.files = all
			a.bump()
		})
	}()
}
