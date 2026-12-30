package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/bmatcuk/doublestar/v4"
	"github.com/charlievieth/fastwalk"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	piDefaultMaxLines     = 2000
	piDefaultMaxBytes     = 50 * 1024
	piGrepMaxLineLength   = 500
	piGrepDefaultLimit    = 100
	piFindDefaultLimit    = 1000
	piLsDefaultLimit      = 500
	piMaxImageDim         = 2000
	piMaxImageBase64      = 3 * 1024 * 1024 // below agent maxToolImageBase64 (4 MiB)
	piMaxImageFileBytes   = 32 << 20
	piImageHeaderSniffLen = 4100
	maxImagePixels        = 32_000_000
	piMaxGrepFileBytes    = 32 << 20
)

type piTruncation struct {
	Content               string `json:"content"`
	Truncated             bool   `json:"truncated"`
	TruncatedBy           string `json:"truncatedBy,omitempty"`
	TotalLines            int    `json:"totalLines"`
	TotalBytes            int    `json:"totalBytes"`
	OutputLines           int    `json:"outputLines"`
	OutputBytes           int    `json:"outputBytes"`
	LastLinePartial       bool   `json:"lastLinePartial"`
	FirstLineExceedsLimit bool   `json:"firstLineExceedsLimit,omitempty"`
	MaxLines              int    `json:"maxLines"`
	MaxBytes              int    `json:"maxBytes"`
}

func piFormatSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1fKB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1fMB", float64(n)/(1024*1024))
}

func piSplitLinesForCounting(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	if strings.HasSuffix(content, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func piTruncateHead(content string, maxLines, maxBytes int) piTruncation {
	lines := piSplitLinesForCounting(content)
	totalBytes := len(content)
	totalLines := len(lines)
	res := piTruncation{
		Content:    content,
		TotalLines: totalLines,
		TotalBytes: totalBytes,
		MaxLines:   maxLines,
		MaxBytes:   maxBytes,
	}
	if totalLines <= maxLines && totalBytes <= maxBytes {
		res.OutputLines = totalLines
		res.OutputBytes = totalBytes
		return res
	}
	if totalLines == 0 {
		return res
	}
	res.Truncated = true
	if len(lines[0]) > maxBytes {
		res.TruncatedBy = "bytes"
		res.FirstLineExceedsLimit = true
		return res
	}
	kept := make([]string, 0, min(len(lines), maxLines))
	used := 0
	by := "lines"
	for i := 0; i < len(lines) && i < maxLines; i++ {
		lineBytes := len(lines[i])
		if i > 0 {
			lineBytes++
		}
		if used+lineBytes > maxBytes {
			by = "bytes"
			break
		}
		kept = append(kept, lines[i])
		used += lineBytes
	}
	res.TruncatedBy = by
	res.Content = strings.Join(kept, "\n")
	res.OutputLines = len(kept)
	res.OutputBytes = len(res.Content)
	return res
}

func piTruncateTail(content string, maxLines, maxBytes int) piTruncation {
	lines := piSplitLinesForCounting(content)
	totalBytes := len(content)
	totalLines := len(lines)
	res := piTruncation{
		Content:    content,
		TotalLines: totalLines,
		TotalBytes: totalBytes,
		MaxLines:   maxLines,
		MaxBytes:   maxBytes,
	}
	if totalLines <= maxLines && totalBytes <= maxBytes {
		res.OutputLines = totalLines
		res.OutputBytes = totalBytes
		return res
	}
	kept := make([]string, 0, min(len(lines), maxLines))
	used := 0
	by := "lines"
	partial := false
	isBlank := func(s string) bool { return strings.TrimSpace(s) == "" }
	allBlank := func(arr []string) bool {
		for _, s := range arr {
			if !isBlank(s) {
				return false
			}
		}
		return true
	}
	for i := len(lines) - 1; i >= 0 && len(kept) < maxLines; i-- {
		line := lines[i]
		lineBytes := len(line)
		if len(kept) > 0 {
			lineBytes++
		}
		if used+lineBytes > maxBytes {
			by = "bytes"
			remain := maxBytes - used
			if len(kept) > 0 {
				remain--
			}
			if len(kept) == 0 || (!isBlank(line) && allBlank(kept) && remain > 0) {
				truncLine := sliceTailUTF8(line, remain)
				kept = append([]string{truncLine}, kept...)
				used += lineBytes - len(line) + len(truncLine)
				partial = true
			}
			break
		}
		kept = append([]string{line}, kept...)
		used += lineBytes
	}
	if len(kept) >= maxLines && used <= maxBytes {
		by = "lines"
	}
	res.Truncated = true
	res.TruncatedBy = by
	res.Content = strings.Join(kept, "\n")
	res.OutputLines = len(kept)
	res.OutputBytes = len(res.Content)
	res.LastLinePartial = partial
	return res
}

func piDetectImageMIME(b []byte) string {
	if len(b) >= 4 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff && b[3] != 0xf7 {
		return "image/jpeg"
	}
	if len(b) >= 16 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) &&
		binary.BigEndian.Uint32(b[8:12]) == 13 && string(b[12:16]) == "IHDR" && !piIsAnimatedPNG(b) {
		return "image/png"
	}
	if len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a") {
		return "image/gif"
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "image/webp"
	}
	if len(b) >= 30 && string(b[:2]) == "BM" && piIsValidBMP(b) {
		return "image/bmp"
	}
	return ""
}

func piIsAnimatedPNG(b []byte) bool {
	offset := 8
	for offset+8 <= len(b) {
		length := binary.BigEndian.Uint32(b[offset : offset+4])
		kind := string(b[offset+4 : offset+8])
		if kind == "acTL" {
			return true
		}
		if kind == "IDAT" {
			return false
		}
		next := int64(offset) + 12 + int64(length)
		if next <= int64(offset) || next > int64(len(b)) {
			return false
		}
		offset = int(next)
	}
	return false
}

func piIsValidBMP(b []byte) bool {
	if len(b) < 30 {
		return false
	}
	declared := binary.LittleEndian.Uint32(b[2:6])
	pixelOffset := binary.LittleEndian.Uint32(b[10:14])
	dib := binary.LittleEndian.Uint32(b[14:18])
	if declared != 0 && declared < 26 {
		return false
	}
	if pixelOffset < 14+dib {
		return false
	}
	if declared != 0 && pixelOffset >= declared {
		return false
	}
	var planes, bpp uint16
	if dib == 12 {
		if len(b) < 26 {
			return false
		}
		planes = binary.LittleEndian.Uint16(b[22:24])
		bpp = binary.LittleEndian.Uint16(b[24:26])
	} else if dib >= 40 && dib <= 124 {
		planes = binary.LittleEndian.Uint16(b[26:28])
		bpp = binary.LittleEndian.Uint16(b[28:30])
	} else {
		return false
	}
	return planes == 1 && (bpp == 1 || bpp == 4 || bpp == 8 || bpp == 16 || bpp == 24 || bpp == 32)
}

func piEncodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func piEncodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func piScaleImage(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return src
	}
	scale := math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h))
	nw := max(1, int(math.Round(float64(w)*scale)))
	nh := max(1, int(math.Round(float64(h)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func piProcessImage(ctx context.Context, data []byte, mimeType string) (ai.Image, []string, bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return ai.Image{}, []string{"[Image omitted: could not decode image.]"}, false
	}
	if cfg.Width > maxImagePixels/cfg.Height {
		return ai.Image{}, []string{"[Image omitted: image dimensions exceed safe limit]"}, false
	}
	base64Fits := func(b []byte) bool { return base64.StdEncoding.EncodedLen(len(b)) <= piMaxImageBase64 }
	supportedDirect := mimeType == "image/png" || mimeType == "image/jpeg" || mimeType == "image/gif" || mimeType == "image/webp"
	if supportedDirect && cfg.Width <= piMaxImageDim && cfg.Height <= piMaxImageDim && base64Fits(data) {
		return ai.Image{MediaType: mimeType, Base64: base64.StdEncoding.EncodeToString(data)}, nil, true
	}
	if err := ctx.Err(); err != nil {
		return ai.Image{}, nil, false
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ai.Image{}, []string{"[Image omitted: could not convert to a supported inline image format.]"}, false
	}
	scaled := piScaleImage(src, piMaxImageDim, piMaxImageDim)
	pickSmallest := func(img image.Image, qualities []int) []byte {
		var best []byte
		if p, err := piEncodePNG(img); err == nil && base64Fits(p) {
			best = p
		}
		for _, q := range qualities {
			if err := ctx.Err(); err != nil {
				return nil
			}
			j, err := piEncodeJPEG(img, q)
			if err != nil || !base64Fits(j) {
				continue
			}
			if best == nil || len(j) < len(best) {
				best = j
			}
		}
		return best
	}
	encoded := pickSmallest(scaled, []int{85, 80, 70, 55, 40})
	maxDim := piMaxImageDim
	for len(encoded) == 0 && maxDim > 32 {
		maxDim /= 2
		scaled = piScaleImage(src, maxDim, maxDim)
		encoded = pickSmallest(scaled, []int{70, 50, 35})
	}
	if len(encoded) == 0 {
		return ai.Image{}, []string{"[Image omitted: could not be resized below the inline image size limit.]"}, false
	}
	outMime := "image/png"
	if len(encoded) > 2 && encoded[0] == 0xff && encoded[1] == 0xd8 {
		outMime = "image/jpeg"
	}
	var hints []string
	if outMime != mimeType {
		hints = append(hints, fmt.Sprintf("[Image converted from %s to %s.]", mimeType, outMime))
	}
	outW, outH := scaled.Bounds().Dx(), scaled.Bounds().Dy()
	if outW != cfg.Width || outH != cfg.Height {
		scale := float64(cfg.Width) / float64(outW)
		hints = append(hints, fmt.Sprintf("[Image: original %dx%d, displayed at %dx%d. Multiply coordinates by %.2f to map to original image.]", cfg.Width, cfg.Height, outW, outH, scale))
	}
	return ai.Image{MediaType: outMime, Base64: base64.StdEncoding.EncodeToString(encoded)}, hints, true
}

func piReadTextStream(ctx context.Context, r io.Reader, pathSpelling string, offset, limit *int) (string, *piTruncation, error) {
	startLine := 0
	if offset != nil && *offset > 0 {
		startLine = *offset - 1
	}
	startLineDisplay := startLine + 1
	maxInt := math.MaxInt
	endLine := maxInt
	if limit != nil {
		l := max(0, *limit)
		if l > maxInt-startLine {
			endLine = maxInt
		} else {
			endLine = startLine + l
		}
	}

	var (
		keptLines     []string
		keptBytes     int
		pastCap       bool
		selectedSlots int
		curLineBytes  int
		firstSelBytes int
		curLinePieces []byte
		totalNewlines int
	)

	appendSeg := func(seg []byte) {
		if totalNewlines >= startLine && totalNewlines < endLine && !pastCap && len(curLinePieces) <= piDefaultMaxBytes {
			remain := piDefaultMaxBytes + 1 - len(curLinePieces)
			if remain > len(seg) {
				remain = len(seg)
			}
			curLinePieces = append(curLinePieces, seg[:remain]...)
		}
	}

	finishSlot := func(slotIdx int, slotBytes int) {
		if slotIdx >= startLine && slotIdx < endLine {
			if selectedSlots == 0 {
				firstSelBytes = slotBytes
			}
			selectedSlots++
			if !pastCap {
				keptLines = append(keptLines, string(curLinePieces))
				keptBytes += slotBytes + 1
				if len(keptLines) > piDefaultMaxLines || keptBytes > piDefaultMaxBytes {
					pastCap = true
				}
			}
		}
		curLinePieces = nil
	}

	readerBuf := make([]byte, 32*1024)
	feedSegment := func(seg []byte) {
		curLineBytes += len(seg)
		appendSeg(seg)
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		n, rerr := r.Read(readerBuf)
		if n > 0 {
			chunk := readerBuf[:n]
			pos := 0
			for {
				idx := bytes.IndexByte(chunk[pos:], '\n')
				if idx < 0 {
					break
				}
				feedSegment(chunk[pos : pos+idx])
				finishSlot(totalNewlines, curLineBytes)
				curLineBytes = 0
				totalNewlines++
				pos += idx + 1
			}
			if pos < len(chunk) {
				feedSegment(chunk[pos:])
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				return "", nil, rerr
			}
			break
		}
	}
	finishSlot(totalNewlines, curLineBytes)
	totalFileLines := totalNewlines + 1

	if startLine >= totalFileLines {
		offVal := 0
		if offset != nil {
			offVal = *offset
		}
		return "", nil, fmt.Errorf("Offset %d is beyond end of file (%d lines total)", offVal, totalFileLines)
	}

	joined := strings.Join(keptLines, "\n")
	tr := piTruncateHead(joined, piDefaultMaxLines, piDefaultMaxBytes)
	if selectedSlots == 0 {
		tr.Content = ""
		tr.Truncated = false
		tr.OutputLines = 0
	}
	if tr.FirstLineExceedsLimit {
		return fmt.Sprintf("[Line %d is %s, exceeds %s limit. Use bash: sed -n '%dp' %s | head -c %d]",
			startLineDisplay, piFormatSize(firstSelBytes), piFormatSize(piDefaultMaxBytes), startLineDisplay, pathSpelling, piDefaultMaxBytes), &tr, nil
	}
	if tr.Truncated {
		endLineDisplay := startLineDisplay + tr.OutputLines - 1
		nextOffset := endLineDisplay + 1
		if tr.TruncatedBy == "lines" {
			return fmt.Sprintf("%s\n\n[Showing lines %d-%d of %d. Use offset=%d to continue.]", tr.Content, startLineDisplay, endLineDisplay, totalFileLines, nextOffset), &tr, nil
		}
		return fmt.Sprintf("%s\n\n[Showing lines %d-%d of %d (%s limit). Use offset=%d to continue.]", tr.Content, startLineDisplay, endLineDisplay, totalFileLines, piFormatSize(piDefaultMaxBytes), nextOffset), &tr, nil
	}
	if limit != nil {
		l := max(0, *limit)
		userLimited := min(startLine+l, totalFileLines) - startLine
		if startLine+userLimited < totalFileLines {
			remaining := totalFileLines - (startLine + userLimited)
			nextOffset := startLine + userLimited + 1
			return fmt.Sprintf("%s\n\n[%d more lines in file. Use offset=%d to continue.]", tr.Content, remaining, nextOffset), nil, nil
		}
	}
	return tr.Content, nil, nil
}

func piReadImageOutput(ctx context.Context, r io.Reader, shown string, mimeType string) (agent.ToolResult, error) {
	data, err := io.ReadAll(io.LimitReader(r, piMaxImageFileBytes+1))
	if err != nil {
		return agent.ToolResult{}, err
	}
	if len(data) > piMaxImageFileBytes {
		return agent.ToolResult{Text: fmt.Sprintf("Read image file %s [%s]\n[Image omitted: exceeds 32 MiB limit.]", shown, mimeType)}, nil
	}
	img, hints, ok := piProcessImage(ctx, data, mimeType)
	if !ok {
		return agent.ToolResult{Text: fmt.Sprintf("Read image file %s [%s]\n%s", shown, mimeType, strings.Join(hints, "\n"))}, nil
	}
	note := fmt.Sprintf("Read image file %s [%s]", shown, img.MediaType)
	if len(hints) > 0 {
		note += "\n" + strings.Join(hints, "\n")
	}
	return agent.ToolResult{
		Text:   note,
		Images: []ai.Image{img},
		StructuredContent: map[string]any{
			"type":     "image",
			"data":     img.Base64,
			"mimeType": img.MediaType,
			"note":     note,
		},
	}, nil
}

func piReadTool(allowDir bool, skillsDirs []string) agent.Tool {
	desc := fmt.Sprintf("Read the contents of a file. Supports text files and images (jpg, png, gif, webp, bmp). Images are sent as attachments. For text files, output is truncated to %d lines or %dKB (whichever is hit first). Use offset/limit for large files. When you need the full file, continue with offset until complete.",
		piDefaultMaxLines, piDefaultMaxBytes/1024)
	props := map[string]any{
		"path":   map[string]any{"type": "string", "description": "Path to the file to read (relative or absolute inside workspace)"},
		"offset": map[string]any{"type": "integer", "description": "Line number to start reading from (1-indexed)"},
		"limit":  map[string]any{"type": "integer", "description": "Maximum number of lines to read"},
	}
	t := agent.Tool{
		Schema: ai.Schema{
			Name:        "read",
			Description: desc,
			Parameters: map[string]any{
				"type":       "object",
				"properties": props,
				"required":   []string{"path"},
			},
		},
		Replay:     agent.Safe,
		Guidelines: []string{"Use read to examine files instead of cat or sed."},
	}
	run := func(ctx context.Context, root, raw string, rich bool) (agent.ToolResult, error) {
		if err := ctx.Err(); err != nil {
			return agent.ToolResult{}, err
		}
		var a struct {
			Path   string `json:"path"`
			Offset *int   `json:"offset"`
			Limit  *int   `json:"limit"`
		}
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return agent.ToolResult{}, err
		}
		if a.Path == "" {
			return agent.ToolResult{}, errors.New("missing path")
		}
		if strings.HasPrefix(a.Path, "@skills/") {
			s, err := openSkillFile(root, skillsDirs, a.Path)
			if err != nil {
				return agent.ToolResult{}, err
			}
			text, tr, err := piReadTextStream(ctx, strings.NewReader(s), a.Path, a.Offset, a.Limit)
			var details any
			if tr != nil {
				details = map[string]any{"truncation": tr}
			}
			return agent.ToolResult{Text: text, Details: details}, err
		}
		relPath, err := normalizeWorkspacePath(root, a.Path)
		if err != nil {
			return agent.ToolResult{}, err
		}
		relPath = filepath.Clean(relPath)
		r, err := os.OpenRoot(root)
		if err != nil {
			return agent.ToolResult{}, err
		}
		defer r.Close()
		info, err := r.Stat(relPath)
		if err != nil {
			return agent.ToolResult{}, err
		}
		if info.IsDir() {
			if !allowDir {
				return agent.ToolResult{}, errors.New("regular file required")
			}
			listed, err := listRootDir(r, relPath)
			return agent.ToolResult{Text: listed}, err
		}
		if !info.Mode().IsRegular() {
			return agent.ToolResult{}, errors.New("regular file required")
		}
		f, err := r.Open(relPath)
		if err != nil {
			return agent.ToolResult{}, err
		}
		defer f.Close()
		head := make([]byte, piImageHeaderSniffLen)
		n, rerr := io.ReadFull(f, head)
		if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
			return agent.ToolResult{}, rerr
		}
		head = head[:n]
		reader := io.MultiReader(bytes.NewReader(head), f)
		if mimeType := piDetectImageMIME(head); mimeType != "" {
			return piReadImageOutput(ctx, reader, a.Path, mimeType)
		}
		if isBinaryData(head) {
			return agent.ToolResult{}, errors.New("binary file cannot be read as UTF-8 text")
		}
		text, tr, err := piReadTextStream(ctx, reader, a.Path, a.Offset, a.Limit)
		var details any
		if tr != nil {
			details = map[string]any{"truncation": tr}
		}
		return agent.ToolResult{Text: text, Details: details, StructuredContent: text}, err
	}
	t.Execute = func(ctx context.Context, root, raw string) (string, error) {
		res, err := run(ctx, root, raw, false)
		return res.Text, err
	}
	t.ExecuteRich = func(ctx context.Context, root, raw string, _ ai.Emit) (agent.ToolResult, error) {
		return run(ctx, root, raw, true)
	}
	return t
}

func piStripLeadingDotSlash(p string) string {
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	return p
}

func piGlobMatch(pattern, relSlash, name string) (bool, error) {
	neg := strings.HasPrefix(pattern, "!")
	if neg {
		pattern = strings.TrimPrefix(pattern, "!")
	}
	pattern = piStripLeadingDotSlash(filepath.ToSlash(pattern))
	var (
		ok  bool
		err error
	)
	if strings.Contains(pattern, "/") {
		ok, err = doublestar.Match(pattern, relSlash)
	} else {
		ok, err = doublestar.Match(pattern, name)
	}
	if err != nil {
		return false, err
	}
	if neg {
		ok = !ok
	}
	return ok, nil
}

func piFindPatternMatch(pattern, relSlash, name string) (bool, error) {
	p := filepath.ToSlash(pattern)
	p = piStripLeadingDotSlash(p)
	if strings.Contains(p, "/") {
		return doublestar.Match(p, relSlash)
	}
	return doublestar.Match(p, name)
}

func resolveWorkspaceSearchTarget(root, p string, wantDir bool) (string, string, string, *os.Root, os.FileInfo, error) {
	if strings.TrimSpace(p) == "" {
		p = "."
	}
	rel, err := normalizeWorkspacePath(root, p)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	rel = filepath.Clean(rel)
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	info, err := r.Stat(rel)
	if err != nil {
		r.Close()
		if os.IsNotExist(err) {
			return "", "", "", nil, nil, fmt.Errorf("Path not found: %s", p)
		}
		return "", "", "", nil, nil, err
	}
	if wantDir && !info.IsDir() {
		r.Close()
		return "", "", "", nil, nil, fmt.Errorf("Not a directory: %s", p)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		r.Close()
		return "", "", "", nil, nil, err
	}
	searchAbs, err := filepath.EvalSymlinks(filepath.Join(realRoot, rel))
	if err != nil {
		r.Close()
		return "", "", "", nil, nil, err
	}
	if !isWithinRoot(realRoot, searchAbs) {
		r.Close()
		return "", "", "", nil, nil, errors.New("path must stay within workspace")
	}
	return rel, realRoot, searchAbs, r, info, nil
}

func piLsTool() agent.Tool {
	schema := ai.Schema{
		Name:        "ls",
		Description: "List directory contents. Returns entries sorted alphabetically, with '/' suffix for directories. Includes dotfiles. Output is truncated to 500 entries or 50KB (whichever is hit first).",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":  map[string]any{"type": "string", "description": "Directory to list (default: current directory)"},
				"limit": map[string]any{"type": "integer", "description": "Maximum number of entries to return (default: 500)"},
			},
		},
	}
	run := func(ctx context.Context, root, raw string) (string, map[string]any, error) {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		var a struct {
			Path  string `json:"path"`
			Limit *int   `json:"limit"`
		}
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return "", nil, err
		}
		rel, _, _, r, info, err := resolveWorkspaceSearchTarget(root, a.Path, true)
		if err != nil {
			return "", nil, err
		}
		defer r.Close()
		if !info.IsDir() {
			return "", nil, fmt.Errorf("Not a directory: %s", a.Path)
		}
		d, err := r.Open(rel)
		if err != nil {
			return "", nil, err
		}
		entries, err := d.ReadDir(-1)
		d.Close()
		if err != nil {
			return "", nil, err
		}
		sort.Slice(entries, func(i, j int) bool {
			li, lj := strings.ToLower(entries[i].Name()), strings.ToLower(entries[j].Name())
			if li != lj {
				return li < lj
			}
			return entries[i].Name() < entries[j].Name()
		})
		limit := piLsDefaultLimit
		if a.Limit != nil {
			limit = max(1, *a.Limit)
		}
		results := make([]string, 0, min(len(entries), limit))
		entryLimitReached := false
		for _, ent := range entries {
			if err := ctx.Err(); err != nil {
				return "", nil, err
			}
			if len(results) >= limit {
				entryLimitReached = true
				break
			}
			fullRel := filepath.Join(rel, ent.Name())
			st, serr := r.Stat(fullRel)
			if serr != nil {
				continue
			}
			suffix := ""
			if st.IsDir() {
				suffix = "/"
			}
			results = append(results, ent.Name()+suffix)
		}
		if len(results) == 0 {
			return "(empty directory)", nil, nil
		}
		tr := piTruncateHead(strings.Join(results, "\n"), math.MaxInt, piDefaultMaxBytes)
		out := tr.Content
		var notices []string
		details := map[string]any{}
		if entryLimitReached {
			notices = append(notices, fmt.Sprintf("%d entries limit reached. Use limit=%d for more", limit, limit*2))
			details["entryLimitReached"] = limit
		}
		if tr.Truncated {
			notices = append(notices, fmt.Sprintf("%s limit reached", piFormatSize(piDefaultMaxBytes)))
			details["truncation"] = tr
		}
		if len(notices) > 0 {
			out += "\n\n[" + strings.Join(notices, ". ") + "]"
		}
		if len(details) == 0 {
			details = nil
		}
		return out, details, nil
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			out, _, err := run(ctx, root, raw)
			return out, err
		},
		ExecuteRich: func(ctx context.Context, root, raw string, _ ai.Emit) (agent.ToolResult, error) {
			out, details, err := run(ctx, root, raw)
			if err != nil {
				return agent.ToolResult{}, err
			}
			return agent.ToolResult{Text: out, Content: out, Details: details}, nil
		},
	}
}

func piFindTool() agent.Tool {
	schema := ai.Schema{
		Name:        "find",
		Description: "Search for files by glob pattern. Returns matching file paths relative to the search directory. Respects .gitignore. Output is truncated to 1000 results or 50KB (whichever is hit first).",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern": map[string]any{"type": "string", "description": "Glob pattern relative to the search directory, e.g. 'src/**/*.ts'. Without '/', e.g. '*.ts', it matches file names at any depth"},
				"path":    map[string]any{"type": "string", "description": "Directory to search in (default: current directory)"},
				"limit":   map[string]any{"type": "integer", "description": "Maximum number of results (default: 1000)"},
			},
			"required": []string{"pattern"},
		},
	}
	run := func(ctx context.Context, root, raw string) (string, map[string]any, error) {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		var a struct {
			Pattern string `json:"pattern"`
			Path    string `json:"path"`
			Limit   *int   `json:"limit"`
		}
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return "", nil, err
		}
		if a.Pattern == "" {
			return "", nil, errors.New("missing pattern")
		}
		limit := piFindDefaultLimit
		if a.Limit != nil {
			limit = max(1, *a.Limit)
		}
		rel, realRoot, searchAbs, r, _, err := resolveWorkspaceSearchTarget(root, a.Path, true)
		if err != nil {
			return "", nil, err
		}
		defer r.Close()
		gi := newGitIgnoreStack(realRoot)
		if rel != "." {
			d := filepath.ToSlash(rel)
			for d != "." && d != "" {
				gi.loadDir(realRoot, d)
				parent := filepath.ToSlash(filepath.Dir(d))
				if parent == d {
					break
				}
				d = parent
			}
		}

		pattern := a.Pattern
		if filepath.Separator != '/' {
			pattern = strings.ReplaceAll(pattern, "\\", "/")
		}
		pattern = piStripLeadingDotSlash(pattern)
		ignoreCase := pattern == strings.ToLower(pattern)
		isPathPattern := strings.Contains(pattern, "/")
		matchPattern := pattern

		errStopFind := errors.New("stop find walk")
		var results []string
		resultLimitReached := false
		var mu sync.Mutex
		conf := fastwalk.Config{Follow: false}
		walkErr := fastwalk.Walk(&conf, searchAbs, func(p string, d fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			mu.Lock()
			stopped := resultLimitReached
			mu.Unlock()
			if stopped {
				return errStopFind
			}
			if walkErr != nil {
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			relFull, rerr := filepath.Rel(realRoot, p)
			if rerr != nil {
				return nil
			}
			relFullSlash := filepath.ToSlash(relFull)
			if d.IsDir() {
				if d.Name() == ".git" {
					return fs.SkipDir
				}
				if relFullSlash != "." && gi.isIgnored(relFullSlash, true) {
					return fs.SkipDir
				}
				if relFullSlash != "." {
					gi.loadDir(realRoot, relFullSlash)
				}
			} else if gi.isIgnored(relFullSlash, false) {
				return nil
			}
			relToSearch, rerr := filepath.Rel(searchAbs, p)
			if rerr != nil || relToSearch == "." {
				return nil
			}
			relSlash := filepath.ToSlash(relToSearch)
			target := filepath.Base(relSlash)
			if isPathPattern {
				target = relSlash
			}
			ok, merr := piDoublestarSmartMatch(matchPattern, target, ignoreCase)
			if merr != nil {
				return merr
			}
			if !ok {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			if resultLimitReached {
				return errStopFind
			}
			if len(results) >= limit {
				resultLimitReached = true
				return errStopFind
			}
			outPath := relSlash
			if d.IsDir() {
				outPath += "/"
			}
			results = append(results, outPath)
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, errStopFind) {
			return "", nil, walkErr
		}
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		sort.Strings(results)
		if len(results) == 0 {
			return "No files found matching pattern", nil, nil
		}
		tr := piTruncateHead(strings.Join(results, "\n"), math.MaxInt, piDefaultMaxBytes)
		out := tr.Content
		var notices []string
		details := map[string]any{}
		if resultLimitReached {
			notices = append(notices, fmt.Sprintf("%d results limit reached. Use limit=%d for more, or refine pattern", limit, limit*2))
			details["resultLimitReached"] = limit
		}
		if tr.Truncated {
			notices = append(notices, fmt.Sprintf("%s limit reached", piFormatSize(piDefaultMaxBytes)))
			details["truncation"] = tr
		}
		if len(notices) > 0 {
			out += "\n\n[" + strings.Join(notices, ". ") + "]"
		}
		if len(details) == 0 {
			details = nil
		}
		return out, details, nil
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			out, _, err := run(ctx, root, raw)
			return out, err
		},
		ExecuteRich: func(ctx context.Context, root, raw string, _ ai.Emit) (agent.ToolResult, error) {
			out, details, err := run(ctx, root, raw)
			if err != nil {
				return agent.ToolResult{}, err
			}
			return agent.ToolResult{Text: out, Content: out, Details: details}, nil
		},
	}
}

func piDoublestarSmartMatch(pattern, target string, ignoreCase bool) (bool, error) {
	ok, err := doublestar.Match(pattern, target)
	if err != nil || ok || !ignoreCase {
		return ok, err
	}
	return doublestar.Match(strings.ToLower(pattern), strings.ToLower(target))
}

func piTruncateLine(s string, maxChars int) (string, bool) {
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s, false
	}
	return string(runes[:maxChars]) + "... [truncated]", true
}

func piGrepTool() agent.Tool {
	schema := ai.Schema{
		Name: "grep",
		Description: fmt.Sprintf("Search file contents for a pattern. Returns matching lines with file paths and line numbers. Respects .gitignore. Output is truncated to %d matches or %dKB (whichever is hit first). Long lines are truncated to %d chars.",
			piGrepDefaultLimit, piDefaultMaxBytes/1024, piGrepMaxLineLength),
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern":    map[string]any{"type": "string", "description": "Search pattern (regex or literal string)"},
				"path":       map[string]any{"type": "string", "description": "Directory or file to search (default: current directory)"},
				"glob":       map[string]any{"type": "string", "description": "Filter files by glob pattern relative to path, e.g. 'src/**/*.ts'. Without '/', e.g. '*.ts', it matches file names at any depth"},
				"ignoreCase": map[string]any{"type": "boolean", "description": "Case-insensitive search (default: false)"},
				"literal":    map[string]any{"type": "boolean", "description": "Treat pattern as literal string instead of regex (default: false)"},
				"context":    map[string]any{"type": "integer", "description": "Number of lines to show before and after each match (default: 0)"},
				"limit":      map[string]any{"type": "integer", "description": "Maximum number of matches to return (default: 100)"},
			},
			"required": []string{"pattern"},
		},
	}
	run := func(ctx context.Context, root, raw string) (string, map[string]any, error) {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		var a struct {
			Pattern    *string `json:"pattern"`
			Query      *string `json:"query"`
			Path       string  `json:"path"`
			Glob       string  `json:"glob"`
			Include    string  `json:"include"`
			IgnoreCase bool    `json:"ignoreCase"`
			Literal    *bool   `json:"literal"`
			Regex      *bool   `json:"regex"`
			Context    int     `json:"context"`
			Limit      *int    `json:"limit"`
		}
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return "", nil, err
		}
		pattern := ""
		usedBrusQuery := false
		if a.Pattern != nil {
			pattern = *a.Pattern
		} else if a.Query != nil {
			pattern = *a.Query
			usedBrusQuery = true
		} else {
			return "", nil, errors.New("missing pattern")
		}
		literal := false
		if a.Literal != nil {
			literal = *a.Literal
		} else if a.Regex != nil {
			literal = !*a.Regex
		} else if usedBrusQuery {
			literal = true
		}
		contextValue := max(0, a.Context)
		effectiveLimit := piGrepDefaultLimit
		if a.Limit != nil {
			effectiveLimit = max(1, *a.Limit)
		}
		globFilter := a.Glob
		if globFilter == "" {
			globFilter = a.Include
		}
		if globFilter != "" {
			trimmed := globFilter
			if strings.HasPrefix(trimmed, "!") {
				trimmed = strings.TrimPrefix(trimmed, "!")
			}
			if !doublestar.ValidatePattern(piStripLeadingDotSlash(filepath.ToSlash(trimmed))) {
				return "", nil, errors.New("invalid glob filter")
			}
		}

		var re *regexp.Regexp
		literalNeedle := pattern
		if !literal {
			expr := pattern
			if a.IgnoreCase {
				expr = "(?i)" + expr
			}
			compiled, err := regexp.Compile(expr)
			if err != nil {
				return "", nil, fmt.Errorf("invalid regex: %w", err)
			}
			re = compiled
		} else if a.IgnoreCase {
			literalNeedle = strings.ToLower(pattern)
		}
		matchLine := func(line string) bool {
			if re != nil {
				return re.MatchString(line)
			}
			if a.IgnoreCase {
				return strings.Contains(strings.ToLower(line), literalNeedle)
			}
			return strings.Contains(line, literalNeedle)
		}

		rel, realRoot, searchAbs, r, info, err := resolveWorkspaceSearchTarget(root, a.Path, false)
		if err != nil {
			return "", nil, err
		}
		defer r.Close()
		isDirectory := info.IsDir()

		type fileEntry struct {
			openRel    string
			displayRel string
		}
		var files []fileEntry
		if info.Mode().IsRegular() {
			disp := filepath.Base(rel)
			files = append(files, fileEntry{openRel: rel, displayRel: disp})
		} else if isDirectory {
			gi := newGitIgnoreStack(realRoot)
			var filesMu sync.Mutex
			if rel != "." {
				d := filepath.ToSlash(rel)
				for d != "." && d != "" {
					gi.loadDir(realRoot, d)
					parent := filepath.ToSlash(filepath.Dir(d))
					if parent == d {
						break
					}
					d = parent
				}
			}
			conf := fastwalk.Config{Follow: false}
			walkErr := fastwalk.Walk(&conf, searchAbs, func(p string, d fs.DirEntry, walkErr error) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if walkErr != nil {
					return nil
				}
				if d.Type()&fs.ModeSymlink != 0 {
					return nil
				}
				relFull, rerr := filepath.Rel(realRoot, p)
				if rerr != nil {
					return nil
				}
				relFullSlash := filepath.ToSlash(relFull)
				if d.IsDir() {
					if d.Name() == ".git" {
						return fs.SkipDir
					}
					if relFullSlash != "." && gi.isIgnored(relFullSlash, true) {
						return fs.SkipDir
					}
					if relFullSlash != "." {
						gi.loadDir(realRoot, relFullSlash)
					}
					return nil
				}
				if !d.Type().IsRegular() || gi.isIgnored(relFullSlash, false) {
					return nil
				}
				relToSearch, rerr := filepath.Rel(searchAbs, p)
				if rerr != nil {
					return nil
				}
				relSlash := filepath.ToSlash(relToSearch)
				if globFilter != "" {
					ok, merr := piGlobMatch(globFilter, relSlash, d.Name())
					if merr != nil {
						return merr
					}
					if !ok {
						return nil
					}
				}
				filesMu.Lock()
				files = append(files, fileEntry{openRel: relFull, displayRel: relSlash})
				filesMu.Unlock()
				return nil
			})
			if walkErr != nil {
				return "", nil, walkErr
			}
			sort.Slice(files, func(i, j int) bool { return files[i].displayRel < files[j].displayRel })
		} else {
			return "", nil, errors.New("regular file or directory required")
		}

		type grepEvent struct {
			key     string
			disp    string
			lineNo  int
			text    string
			isMatch bool
		}
		var (
			outputLines     []string
			outputBytes     int
			outputLineCount int
			matchCount      int
			limitHit        bool
			trailingCtxEnd  int
			lastKey         string
			matchLimitReach bool
			linesTruncated  bool
			done            bool
		)
		pushLine := func(ev grepEvent, isMatch bool) {
			lastKey = ev.key
			text, clipped := piTruncateLine(ev.text, piGrepMaxLineLength)
			if clipped {
				linesTruncated = true
			}
			var line string
			if isMatch {
				line = fmt.Sprintf("%s:%d: %s", ev.disp, ev.lineNo, text)
			} else {
				line = fmt.Sprintf("%s-%d- %s", ev.disp, ev.lineNo, text)
			}
			if outputBytes-1 <= piDefaultMaxBytes {
				outputLines = append(outputLines, line)
			}
			outputBytes += len(line) + 1
			outputLineCount++
		}
		handleEvent := func(ev grepEvent) {
			if done {
				return
			}
			if !limitHit {
				pushLine(ev, ev.isMatch)
				if ev.isMatch {
					matchCount++
					if matchCount >= effectiveLimit {
						limitHit = true
						trailingCtxEnd = ev.lineNo + contextValue
					}
				}
				return
			}
			inWindow := ev.key == lastKey && ev.lineNo <= trailingCtxEnd
			if inWindow {
				pushLine(ev, false)
			}
			if ev.isMatch {
				matchLimitReach = true
			}
			if matchLimitReach && !(inWindow && ev.lineNo < trailingCtxEnd) {
				done = true
			}
		}

		for _, fe := range files {
			if done {
				break
			}
			if err := ctx.Err(); err != nil {
				return "", nil, err
			}
			f, oerr := r.Open(fe.openRel)
			if oerr != nil {
				continue
			}
			b, rerr := io.ReadAll(io.LimitReader(f, piMaxGrepFileBytes+1))
			f.Close()
			if rerr != nil || bytes.IndexByte(b, 0) >= 0 {
				continue
			}
			if len(b) > piMaxGrepFileBytes {
				cut := bytes.LastIndexByte(b[:piMaxGrepFileBytes], '\n')
				if cut < 0 {
					continue
				}
				b = b[:cut]
			}
			rawLines := strings.Split(string(b), "\n")
			if len(b) == 0 {
				rawLines = nil
			} else if b[len(b)-1] == '\n' {
				rawLines = rawLines[:len(rawLines)-1]
			}
			lines := make([]string, len(rawLines))
			matchedIdx := make([]int, 0)
			isMatchArr := make([]bool, len(rawLines))
			for i, ln := range rawLines {
				ln = strings.TrimSuffix(ln, "\r")
				lines[i] = ln
				if matchLine(ln) {
					isMatchArr[i] = true
					matchedIdx = append(matchedIdx, i)
				}
			}
			if len(matchedIdx) == 0 {
				continue
			}
			if contextValue == 0 {
				for _, idx := range matchedIdx {
					handleEvent(grepEvent{key: fe.openRel, disp: fe.displayRel, lineNo: idx + 1, text: lines[idx], isMatch: true})
					if done {
						break
					}
				}
				continue
			}
			windows := make([]lineWindow, 0, len(matchedIdx))
			for _, m := range matchedIdx {
				lo, hi := max(0, m-contextValue), min(len(lines)-1, m+contextValue)
				if len(windows) > 0 && lo <= windows[len(windows)-1].hi+1 {
					windows[len(windows)-1].hi = max(windows[len(windows)-1].hi, hi)
				} else {
					windows = append(windows, lineWindow{lo: lo, hi: hi})
				}
			}
			for _, w := range windows {
				for n := w.lo; n <= w.hi && !done; n++ {
					handleEvent(grepEvent{key: fe.openRel, disp: fe.displayRel, lineNo: n + 1, text: lines[n], isMatch: isMatchArr[n]})
				}
				if done {
					break
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		if matchCount == 0 {
			return "No matches found", nil, nil
		}
		rawOutput := strings.Join(outputLines, "\n")
		tr := piTruncateHead(rawOutput, math.MaxInt, piDefaultMaxBytes)
		out := tr.Content
		var notices []string
		details := map[string]any{}
		if matchLimitReach {
			notices = append(notices, fmt.Sprintf("%d matches limit reached. Use limit=%d for more, or refine pattern", effectiveLimit, effectiveLimit*2))
			details["matchLimitReached"] = effectiveLimit
		}
		if tr.Truncated {
			notices = append(notices, fmt.Sprintf("%s limit reached", piFormatSize(piDefaultMaxBytes)))
			details["truncation"] = tr
		}
		if linesTruncated {
			notices = append(notices, fmt.Sprintf("Some lines truncated to %d chars. Use read tool to see full lines", piGrepMaxLineLength))
			details["linesTruncated"] = true
		}
		if len(notices) > 0 {
			out += "\n\n[" + strings.Join(notices, ". ") + "]"
		}
		if len(details) == 0 {
			details = nil
		}
		return out, details, nil
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			out, _, err := run(ctx, root, raw)
			return out, err
		},
		ExecuteRich: func(ctx context.Context, root, raw string, _ ai.Emit) (agent.ToolResult, error) {
			out, details, err := run(ctx, root, raw)
			if err != nil {
				return agent.ToolResult{}, err
			}
			return agent.ToolResult{Text: out, Content: out, Details: details}, nil
		},
	}
}

func piWriteTool() agent.Tool {
	t := writeToolWithSchema(
		"Write content to a file. Creates the file if it doesn't exist, overwrites if it does. Automatically creates parent directories.",
		[]string{"Use write only for new files or complete rewrites."},
		true,
	)
	delete(t.Schema.Parameters, "additionalProperties")
	return t
}

func piEditTool() agent.Tool {
	t := agent.Tool{
		Schema: ai.Schema{
			Name:        "edit",
			Description: "Edit a single file using exact text replacement. Every edits[].oldText must match a unique, non-overlapping region of the original file. If two changes affect the same block or nearby lines, merge them into one edit instead of emitting overlapping edits. Do not include large unchanged regions just to connect distant changes.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Path to the file to edit (relative or absolute)"},
					"edits": map[string]any{
						"type":        "array",
						"description": "One or more targeted replacements. Each edit is matched against the original file, not incrementally. Do not include overlapping or nested edits. If two changes touch the same block or nearby lines, merge them into one edit instead.",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"oldText": map[string]any{
									"type":        "string",
									"description": "Exact text for one targeted replacement. It must be unique in the original file and must not overlap with any other edits[].oldText in the same call.",
								},
								"newText": map[string]any{"type": "string", "description": "Replacement text for this targeted edit."},
							},
							"required": []string{"oldText", "newText"},
						},
					},
				},
				"required": []string{"path", "edits"},
			},
		},
		Replay: agent.Verify,
		Guidelines: []string{
			"Use edit for targeted changes. Batch changes to one file in a single call.",
			"Each edits[].oldText must exactly and uniquely match the original file. Keep matches short and non-overlapping; merge nearby changes without including large unchanged regions.",
		},
		PrepareArguments: func(_ string, parsed map[string]any) (map[string]any, error) {
			out := make(map[string]any, len(parsed)+1)
			for k, v := range parsed {
				out[k] = v
			}
			var list []any
			switch e := out["edits"].(type) {
			case []any:
				list = append(list, e...)
			case map[string]any:
				list = append(list, e)
			case string:
				trimmed := strings.TrimSpace(e)
				if trimmed != "" {
					var v any
					if err := json.Unmarshal([]byte(trimmed), &v); err == nil {
						switch x := v.(type) {
						case []any:
							list = append(list, x...)
						case map[string]any:
							list = append(list, x)
						}
					}
				}
			}
			oldText, hasOld := out["oldText"].(string)
			newText, hasNew := out["newText"].(string)
			if hasOld && hasNew {
				list = append(list, map[string]any{"oldText": oldText, "newText": newText})
				delete(out, "oldText")
				delete(out, "newText")
			}
			if len(list) > 0 {
				out["edits"] = list
			} else {
				delete(out, "edits")
			}
			return out, nil
		},
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			text, _, err := runEditFile(ctx, root, raw)
			return text, err
		},
		ExecuteRich: func(ctx context.Context, root, raw string, _ ai.Emit) (agent.ToolResult, error) {
			text, details, err := runEditFile(ctx, root, raw)
			if err != nil {
				return agent.ToolResult{}, err
			}
			return agent.ToolResult{Text: text, Content: text, Details: details}, nil
		},
	}
	return t
}

func piBashTool(opts CoreOptions) agent.Tool {
	var bashOpts BashOptions
	if opts.Bash != nil {
		bashOpts = *opts.Bash
	}
	b := shellToolOptsMode("bash", piBashDescription(), true, bashOpts, true)
	delete(b.Schema.Parameters, "additionalProperties")
	b.Guidelines = []string{"Use bash to run shell commands for builds, tests, and git; output is tail-truncated to 2000 lines or 50KB."}
	b.Timeout = time.Duration(maxPiBashTimeoutSeconds*float64(time.Second)) + time.Minute
	return b
}

// PiBuiltins returns Pi Coding Agent's seven cross-platform built-in tools
// (read, write, edit, grep, find, ls, bash) with Brus workspace boundaries,
// size limits, and shell policies applied.
func PiBuiltins(opts CoreOptions) map[string]agent.Tool {
	return map[string]agent.Tool{
		"read":  piReadTool(false, opts.SkillsDirs),
		"write": piWriteTool(),
		"edit":  piEditTool(),
		"grep":  piGrepTool(),
		"find":  piFindTool(),
		"ls":    piLsTool(),
		"bash":  piBashTool(opts),
	}
}

// SafeAliases returns Brus tool-name aliases that preserve Brus policies and schemas:
// list (directory listing), glob (pattern search), and shell (Brus-gated shell execution).
func SafeAliases() map[string]agent.Tool {
	return map[string]agent.Tool{
		"list":  listTool(),
		"glob":  globTool(),
		"shell": Shell(),
	}
}
