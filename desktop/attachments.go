package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

const maxPromptBytes = 128 << 10

type attachment struct{ name, body string }

type imageAttachment struct {
	name string
	data []byte
}

const (
	maxPromptImages     = 4
	maxPromptImageBytes = 10 << 20
)

func (a *app) addPastedImage(pngData []byte) error {
	if len(pngData) == 0 {
		return errors.New("no image on the clipboard")
	}
	if len(pngData) > maxPromptImageBytes {
		return errors.New("pasted image cannot exceed 10 MiB")
	}
	if _, err := png.Decode(bytes.NewReader(pngData)); err != nil {
		return errors.New("invalid image format on the clipboard")
	}
	for _, im := range a.images {
		if bytes.Equal(im.data, pngData) {
			return nil
		}
	}
	if len(a.images) >= maxPromptImages {
		return fmt.Errorf("at most %d images can be pasted", maxPromptImages)
	}
	a.images = append(a.images, imageAttachment{name: fmt.Sprintf("image-%d.png", len(a.images)+1), data: bytes.Clone(pngData)})
	return nil
}

func readAttachments(paths []string) ([]attachment, error) {
	return readAttachmentsBudget(paths, maxPromptBytes)
}

func readAttachmentsBudget(paths []string, budget int) ([]attachment, error) {
	var files []attachment
	remaining := budget
	for _, path := range paths {
		name := filepath.Base(path)
		stat, err := os.Lstat(path)
		if err != nil || !stat.Mode().IsRegular() {
			return nil, errors.New("only readable regular files can be attached")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s", name)
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(remaining)+1))
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("cannot read %s", name)
		}
		remaining -= len(data) + len(name) + 1
		if remaining < 0 {
			return nil, errors.New("attachments exceed 128 KiB total")
		}
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("%s is not a UTF-8 text file", name)
		}
		files = append(files, attachment{name, string(data)})
	}
	return files, nil
}

func promptText(text string, files []attachment) (string, error) {
	var b strings.Builder
	// Keep file contents out of the offline provider's command arguments.
	for _, f := range files {
		fmt.Fprintf(&b, "--- Attachment %q ---\n%s\n--- End of attachment ---\n\n", f.name, f.body)
	}
	b.WriteString(text)
	if b.Len() > maxPromptBytes {
		return "", errors.New("message and attachments cannot exceed 128 KiB total")
	}
	return b.String(), nil
}

func (a *app) clearDraft() {
	locs := []navLocation{a.currentDraftLocation(), a.location()}
	if a.snap.Session.ID != "" {
		locs = append(locs, navLocation{session: a.snap.Session.ID})
	}
	seen := map[navLocation]bool{}
	for _, loc := range locs {
		if loc.page != "" || seen[loc] {
			continue
		}
		seen[loc] = true
		delete(a.drafts, loc)
		a.draftStore.set(a.draftKey(loc), "")
	}
	a.applyDraftFields(draftState{})
	a.draftStore.flushSync()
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
