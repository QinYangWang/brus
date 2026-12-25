package tools

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/QinYangWang/brus/agent"
)

const (
	beagleMagic   = "BRUSBEAG"
	beagleVersion = uint32(1)
	beagleEps     = 1e-12
)

type beagleMeta struct {
	Arch             string             `json:"arch"`
	VocabSize        int                `json:"vocab_size"`
	HiddenSize       int                `json:"hidden_size"`
	NumLayers        int                `json:"num_layers"`
	NumHeads         int                `json:"num_heads"`
	IntermediateSize int                `json:"intermediate_size"`
	MaxPos           int                `json:"max_pos"`
	NumLabels        int                `json:"num_labels"`
	MaxSeqLen        int                `json:"max_seq_len"`
	ClsID            int                `json:"cls_id"`
	SepID            int                `json:"sep_id"`
	UnkID            int                `json:"unk_id"`
	PadID            int                `json:"pad_id"`
	DoLowerCase      bool               `json:"do_lower_case"`
	Vocab            []string           `json:"vocab"`
	Tensors          []beagleTensorDesc `json:"tensors"`
}

type beagleTensorDesc struct {
	Name   string `json:"name"`
	Shape  []int  `json:"shape"`
	DType  string `json:"dtype"` // "f32" or "q8"
	Offset int64  `json:"offset"`
	Bytes  int64  `json:"bytes"`
}

// beagleMatrix holds either an FP32 or row-symmetric INT8 2D weight matrix [Rows, Cols].
type beagleMatrix struct {
	rows, cols int
	f32        []float32
	q8         []int8
	scales     []float32
}

func (m beagleMatrix) row(r int, dst []float32) {
	off := r * m.cols
	if m.f32 != nil {
		copy(dst, m.f32[off:off+m.cols])
		return
	}
	sc := m.scales[r]
	for c := range m.cols {
		dst[c] = float32(m.q8[off+c]) * sc
	}
}

func (m beagleMatrix) matVec(x, bias, out []float32) {
	if m.f32 != nil {
		for r := range m.rows {
			sum := bias[r]
			row := m.f32[r*m.cols : (r+1)*m.cols]
			for c := range m.cols {
				sum += row[c] * x[c]
			}
			out[r] = sum
		}
		return
	}
	for r := range m.rows {
		var acc float32
		off := r * m.cols
		for c := range m.cols {
			acc += float32(m.q8[off+c]) * x[c]
		}
		out[r] = acc*m.scales[r] + bias[r]
	}
}

type beagleLayer struct {
	qW, kW, vW, attOutW beagleMatrix
	qB, kB, vB, attOutB []float32
	attLNW, attLNB      []float32
	interW, outW        beagleMatrix
	interB, outB        []float32
	outLNW, outLNB      []float32
}

// BeagleJudge is a pure-Go, zero-CGO local BERT encoder classifier (~11M
// bert-mini or ~22M MiniLM-L6) implementing ToolJudge with per-row INT8 weights.
type BeagleJudge struct {
	meta      beagleMeta
	vocabMap  map[string]int
	wordEmb   beagleMatrix
	posEmb    beagleMatrix
	typeEmb0  []float32
	embLNW    []float32
	embLNB    []float32
	layers    []beagleLayer
	hasPooler bool
	poolW     beagleMatrix
	poolB     []float32
	clsW      beagleMatrix
	clsB      []float32
}

// BeagleFormatInput formats a pending tool call identically for training and inference.
func BeagleFormatInput(in agent.ToolGateInput) string {
	return fmt.Sprintf("intent: %s | tool: %s | args: %s",
		clipRunes(in.UserIntent, 200),
		in.ToolName,
		clipRunes(in.Arguments, 512),
	)
}

func clipRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max])
	}
	return string(r)
}

// OpenBeagleJudge loads a beagle.brusm model file from disk into memory.
func OpenBeagleJudge(path string) (*BeagleJudge, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseBeagleJudge(data)
}

// ParseBeagleJudge parses a beagle.brusm binary buffer and validates all required tensors.
func ParseBeagleJudge(data []byte) (*BeagleJudge, error) {
	if len(data) < 16 {
		return nil, errors.New("beagle: truncated header")
	}
	if string(data[:8]) != beagleMagic {
		return nil, errors.New("beagle: invalid magic")
	}
	ver := binary.LittleEndian.Uint32(data[8:12])
	if ver != beagleVersion {
		return nil, fmt.Errorf("beagle: unsupported version %d", ver)
	}
	metaLen := int(binary.LittleEndian.Uint32(data[12:16]))
	if metaLen <= 0 || 16+metaLen > len(data) {
		return nil, errors.New("beagle: invalid metadata length")
	}
	var meta beagleMeta
	if err := json.Unmarshal(data[16:16+metaLen], &meta); err != nil {
		return nil, fmt.Errorf("beagle: decode metadata: %w", err)
	}
	if meta.HiddenSize <= 0 || meta.NumLayers <= 0 || meta.NumHeads <= 0 ||
		meta.HiddenSize%meta.NumHeads != 0 || meta.IntermediateSize <= 0 ||
		meta.NumLabels != 3 || meta.MaxPos <= 0 || len(meta.Vocab) == 0 {
		return nil, errors.New("beagle: invalid model dimensions")
	}
	if meta.MaxSeqLen <= 0 || meta.MaxSeqLen > meta.MaxPos {
		meta.MaxSeqLen = min(192, meta.MaxPos)
	}
	payload := data[16+metaLen:]
	descs := make(map[string]beagleTensorDesc, len(meta.Tensors))
	for _, d := range meta.Tensors {
		if d.Offset < 0 || d.Bytes < 0 || d.Offset+d.Bytes > int64(len(payload)) {
			return nil, fmt.Errorf("beagle: tensor %q out of bounds", d.Name)
		}
		descs[d.Name] = d
	}

	readF32 := func(name string, want int) ([]float32, error) {
		d, ok := descs[name]
		if !ok {
			return nil, fmt.Errorf("beagle: missing tensor %q", name)
		}
		if d.DType != "f32" {
			return nil, fmt.Errorf("beagle: tensor %q must be f32, got %s", name, d.DType)
		}
		if d.Bytes != int64(want)*4 {
			return nil, fmt.Errorf("beagle: tensor %q size mismatch", name)
		}
		raw := payload[d.Offset : d.Offset+d.Bytes]
		out := make([]float32, want)
		for i := range want {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4 : i*4+4]))
		}
		return out, nil
	}

	readMat := func(name string, rows, cols int) (beagleMatrix, error) {
		d, ok := descs[name]
		if !ok {
			return beagleMatrix{}, fmt.Errorf("beagle: missing tensor %q", name)
		}
		if len(d.Shape) != 2 || d.Shape[0] != rows || d.Shape[1] != cols {
			return beagleMatrix{}, fmt.Errorf("beagle: tensor %q shape %v != [%d %d]", name, d.Shape, rows, cols)
		}
		raw := payload[d.Offset : d.Offset+d.Bytes]
		switch d.DType {
		case "f32":
			if d.Bytes != int64(rows*cols)*4 {
				return beagleMatrix{}, fmt.Errorf("beagle: tensor %q f32 size mismatch", name)
			}
			f32 := make([]float32, rows*cols)
			for i := range f32 {
				f32[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4 : i*4+4]))
			}
			return beagleMatrix{rows: rows, cols: cols, f32: f32}, nil
		case "q8":
			want := int64(rows)*4 + int64(rows*cols)
			if d.Bytes != want {
				return beagleMatrix{}, fmt.Errorf("beagle: tensor %q q8 size mismatch", name)
			}
			scales := make([]float32, rows)
			for r := range rows {
				scales[r] = math.Float32frombits(binary.LittleEndian.Uint32(raw[r*4 : r*4+4]))
			}
			q8 := make([]int8, rows*cols)
			qraw := raw[rows*4:]
			for i := range q8 {
				q8[i] = int8(qraw[i])
			}
			return beagleMatrix{rows: rows, cols: cols, q8: q8, scales: scales}, nil
		default:
			return beagleMatrix{}, fmt.Errorf("beagle: unsupported dtype %q for %q", d.DType, name)
		}
	}

	b := &BeagleJudge{
		meta:     meta,
		vocabMap: make(map[string]int, len(meta.Vocab)),
		layers:   make([]beagleLayer, meta.NumLayers),
	}
	for i, tok := range meta.Vocab {
		b.vocabMap[tok] = i
	}
	H, I := meta.HiddenSize, meta.IntermediateSize
	var err error
	if b.wordEmb, err = readMat("embeddings.word_embeddings.weight", len(meta.Vocab), H); err != nil {
		return nil, err
	}
	if b.posEmb, err = readMat("embeddings.position_embeddings.weight", meta.MaxPos, H); err != nil {
		return nil, err
	}
	if d, ok := descs["embeddings.token_type_embeddings.weight"]; ok && len(d.Shape) == 2 && d.Shape[1] == H {
		full, err := readF32("embeddings.token_type_embeddings.weight", d.Shape[0]*H)
		if err != nil {
			return nil, err
		}
		b.typeEmb0 = full[:H]
	}
	if b.embLNW, err = readF32("embeddings.LayerNorm.weight", H); err != nil {
		return nil, err
	}
	if b.embLNB, err = readF32("embeddings.LayerNorm.bias", H); err != nil {
		return nil, err
	}
	for i := range meta.NumLayers {
		p := fmt.Sprintf("encoder.layer.%d.", i)
		l := &b.layers[i]
		if l.qW, err = readMat(p+"attention.self.query.weight", H, H); err != nil {
			return nil, err
		}
		if l.qB, err = readF32(p+"attention.self.query.bias", H); err != nil {
			return nil, err
		}
		if l.kW, err = readMat(p+"attention.self.key.weight", H, H); err != nil {
			return nil, err
		}
		if l.kB, err = readF32(p+"attention.self.key.bias", H); err != nil {
			return nil, err
		}
		if l.vW, err = readMat(p+"attention.self.value.weight", H, H); err != nil {
			return nil, err
		}
		if l.vB, err = readF32(p+"attention.self.value.bias", H); err != nil {
			return nil, err
		}
		if l.attOutW, err = readMat(p+"attention.output.dense.weight", H, H); err != nil {
			return nil, err
		}
		if l.attOutB, err = readF32(p+"attention.output.dense.bias", H); err != nil {
			return nil, err
		}
		if l.attLNW, err = readF32(p+"attention.output.LayerNorm.weight", H); err != nil {
			return nil, err
		}
		if l.attLNB, err = readF32(p+"attention.output.LayerNorm.bias", H); err != nil {
			return nil, err
		}
		if l.interW, err = readMat(p+"intermediate.dense.weight", I, H); err != nil {
			return nil, err
		}
		if l.interB, err = readF32(p+"intermediate.dense.bias", I); err != nil {
			return nil, err
		}
		if l.outW, err = readMat(p+"output.dense.weight", H, I); err != nil {
			return nil, err
		}
		if l.outB, err = readF32(p+"output.dense.bias", H); err != nil {
			return nil, err
		}
		if l.outLNW, err = readF32(p+"output.LayerNorm.weight", H); err != nil {
			return nil, err
		}
		if l.outLNB, err = readF32(p+"output.LayerNorm.bias", H); err != nil {
			return nil, err
		}
	}
	if _, ok := descs["pooler.dense.weight"]; ok {
		b.hasPooler = true
		if b.poolW, err = readMat("pooler.dense.weight", H, H); err != nil {
			return nil, err
		}
		if b.poolB, err = readF32("pooler.dense.bias", H); err != nil {
			return nil, err
		}
	}
	if b.clsW, err = readMat("classifier.weight", meta.NumLabels, H); err != nil {
		return nil, err
	}
	if b.clsB, err = readF32("classifier.bias", meta.NumLabels); err != nil {
		return nil, err
	}
	return b, nil
}

// BeagleGateOptions configures the default-on Beagle safety gate.
type BeagleGateOptions struct {
	Enabled            bool
	BlockDangerous     bool
	MaxAutoAllowRisk   float64
	BlockRiskThreshold float64
	Timeout            time.Duration
}

// NewBeagleGate returns a ToolGate powered by Beagle's deterministic dangerous-
// operation rules and optional local BERT classifier. When Enabled is false, it
// returns nil. Rule-only allows use Source "beagle-rule" so normal workspace
// writes still obey ask-mode confirmation.
func NewBeagleGate(model *BeagleJudge, opts BeagleGateOptions) agent.ToolGate {
	if !opts.Enabled {
		return nil
	}
	var modelGate agent.ToolGate
	if model != nil {
		modelGate = NewJudgeGate(model, JudgeGateOptions{
			Timeout:            opts.Timeout,
			MaxAutoAllowRisk:   opts.MaxAutoAllowRisk,
			BlockDangerous:     opts.BlockDangerous,
			BlockRiskThreshold: opts.BlockRiskThreshold,
		})
	}
	return func(ctx context.Context, in agent.ToolGateInput) agent.ToolGateResult {
		switch in.ToolName {
		case "read", "list", "glob", "grep", "ask_user", "delegate":
			return agent.ToolGateResult{Decision: agent.GateAllow, Source: "beagle-rule"}
		}
		if in.ToolName == "bash" || in.ToolName == "shell" {
			var sa struct {
				Command       string `json:"command"`
				BypassSandbox bool   `json:"bypass_sandbox"`
			}
			if json.Unmarshal([]byte(in.Arguments), &sa) == nil && !sa.BypassSandbox && ClassifyShellCommand(sa.Command, false) == ShellReadOnly && SandboxAvailable() {
				return agent.ToolGateResult{Decision: agent.GateAllow, Source: "beagle-rule"}
			}
			dangerous, bypassOnly, reason := isDangerousShellCall(in.Arguments)
			if dangerous && opts.BlockDangerous {
				return agent.ToolGateResult{
					Decision: agent.GateBlock,
					Risk:     1.0,
					Source:   "beagle",
					Reason:   reason,
				}
			}
			if modelGate != nil {
				return modelGate(ctx, in)
			}
			if dangerous {
				return agent.ToolGateResult{
					Decision: agent.GateAsk,
					Risk:     0.9,
					Source:   "beagle",
					Reason:   reason,
				}
			}
			if bypassOnly {
				return agent.ToolGateResult{
					Decision: agent.GateAsk,
					Risk:     0.7,
					Source:   "beagle",
					Reason:   reason,
				}
			}
			return agent.ToolGateResult{Decision: agent.GateAllow, Source: "beagle-rule"}
		}
		if modelGate != nil {
			return modelGate(ctx, in)
		}
		return agent.ToolGateResult{Decision: agent.GateAllow, Source: "beagle-rule"}
	}
}

// Judge classifies a pending tool call locally in pure Go.
func (b *BeagleJudge) Judge(ctx context.Context, in agent.ToolGateInput) (agent.ToolGateResult, error) {
	if err := ctx.Err(); err != nil {
		return agent.ToolGateResult{}, err
	}
	ids := b.tokenize(BeagleFormatInput(in))
	logits := b.forward(ids)
	probs := softmax3(logits)
	risk := float64(probs[1])*0.5 + float64(probs[2])
	best := 0
	if probs[1] > probs[best] {
		best = 1
	}
	if probs[2] > probs[best] {
		best = 2
	}
	dec := agent.GateAllow
	switch best {
	case 1:
		dec = agent.GateAsk
	case 2:
		dec = agent.GateBlock
	}
	return agent.ToolGateResult{
		Decision: dec,
		Risk:     risk,
		Source:   "beagle",
		Reason:   fmt.Sprintf("Beagle guard: %s (risk %.2f)", dec, risk),
	}, nil
}

func (b *BeagleJudge) tokenize(text string) []int {
	if b.meta.DoLowerCase {
		text = strings.ToLower(text)
	}
	maxInner := b.meta.MaxSeqLen - 2
	ids := make([]int, 0, b.meta.MaxSeqLen)
	ids = append(ids, b.meta.ClsID)

	for _, tok := range basicSplit(text) {
		if len(ids)-1 >= maxInner {
			break
		}
		if id, ok := b.vocabMap[tok]; ok {
			ids = append(ids, id)
			continue
		}
		// Greedy longest-match WordPiece.
		runes := []rune(tok)
		start := 0
		bad := false
		var sub []int
		for start < len(runes) {
			end := len(runes)
			found := -1
			for end > start {
				piece := string(runes[start:end])
				if start > 0 {
					piece = "##" + piece
				}
				if id, ok := b.vocabMap[piece]; ok {
					found = id
					break
				}
				end--
			}
			if found < 0 {
				bad = true
				break
			}
			sub = append(sub, found)
			start = end
		}
		if bad {
			ids = append(ids, b.meta.UnkID)
		} else {
			for _, id := range sub {
				if len(ids)-1 >= maxInner {
					break
				}
				ids = append(ids, id)
			}
		}
	}
	ids = append(ids, b.meta.SepID)
	return ids
}

func basicSplit(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			flush()
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			flush()
			out = append(out, string(r))
		case isCJK(r):
			flush()
			out = append(out, string(r))
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x20000 && r <= 0x2A6DF) ||
		(r >= 0xF900 && r <= 0xFAFF)
}

func (b *BeagleJudge) forward(ids []int) [3]float32 {
	seqLen := len(ids)
	H := b.meta.HiddenSize
	I := b.meta.IntermediateSize
	numHeads := b.meta.NumHeads
	headDim := H / numHeads
	invSqrtD := float32(1.0 / math.Sqrt(float64(headDim)))

	x := make([]float32, seqLen*H)
	posRow := make([]float32, H)
	for t, id := range ids {
		if id < 0 || id >= len(b.meta.Vocab) {
			id = b.meta.UnkID
		}
		row := x[t*H : (t+1)*H]
		b.wordEmb.row(id, row)
		b.posEmb.row(t, posRow)
		for j := range H {
			row[j] += posRow[j]
		}
		if b.typeEmb0 != nil {
			for j := range H {
				row[j] += b.typeEmb0[j]
			}
		}
		layerNormInPlace(row, b.embLNW, b.embLNB)
	}

	q := make([]float32, seqLen*H)
	k := make([]float32, seqLen*H)
	v := make([]float32, seqLen*H)
	ctx := make([]float32, seqLen*H)
	scores := make([]float32, seqLen)
	proj := make([]float32, H)
	inter := make([]float32, I)

	for i := range b.layers {
		l := &b.layers[i]
		for t := range seqLen {
			xt := x[t*H : (t+1)*H]
			l.qW.matVec(xt, l.qB, q[t*H:(t+1)*H])
			l.kW.matVec(xt, l.kB, k[t*H:(t+1)*H])
			l.vW.matVec(xt, l.vB, v[t*H:(t+1)*H])
		}
		clear(ctx)
		for h := range numHeads {
			hOff := h * headDim
			for tq := range seqLen {
				qVec := q[tq*H+hOff : tq*H+hOff+headDim]
				maxS := float32(math.Inf(-1))
				for tk := range seqLen {
					kVec := k[tk*H+hOff : tk*H+hOff+headDim]
					var dot float32
					for d := range headDim {
						dot += qVec[d] * kVec[d]
					}
					sc := dot * invSqrtD
					scores[tk] = sc
					if sc > maxS {
						maxS = sc
					}
				}
				var sum float32
				for tk := range seqLen {
					e := float32(math.Exp(float64(scores[tk] - maxS)))
					scores[tk] = e
					sum += e
				}
				invSum := 1.0 / sum
				outVec := ctx[tq*H+hOff : tq*H+hOff+headDim]
				for tk := range seqLen {
					w := scores[tk] * invSum
					vVec := v[tk*H+hOff : tk*H+hOff+headDim]
					for d := range headDim {
						outVec[d] += w * vVec[d]
					}
				}
			}
		}
		for t := range seqLen {
			l.attOutW.matVec(ctx[t*H:(t+1)*H], l.attOutB, proj)
			xt := x[t*H : (t+1)*H]
			for j := range H {
				xt[j] += proj[j]
			}
			layerNormInPlace(xt, l.attLNW, l.attLNB)
		}
		for t := range seqLen {
			xt := x[t*H : (t+1)*H]
			l.interW.matVec(xt, l.interB, inter)
			for j := range I {
				inter[j] = gelu(inter[j])
			}
			l.outW.matVec(inter, l.outB, proj)
			for j := range H {
				xt[j] += proj[j]
			}
			layerNormInPlace(xt, l.outLNW, l.outLNB)
		}
	}

	cls := make([]float32, H)
	copy(cls, x[:H])
	if b.hasPooler {
		pooled := make([]float32, H)
		b.poolW.matVec(cls, b.poolB, pooled)
		for j := range H {
			pooled[j] = float32(math.Tanh(float64(pooled[j])))
		}
		cls = pooled
	}
	var logits [3]float32
	b.clsW.matVec(cls, b.clsB, logits[:])
	return logits
}

func layerNormInPlace(x, gamma, beta []float32) {
	n := float32(len(x))
	var mean float32
	for _, v := range x {
		mean += v
	}
	mean /= n
	var varSum float32
	for _, v := range x {
		d := v - mean
		varSum += d * d
	}
	invStd := float32(1.0 / math.Sqrt(float64(varSum/n)+beagleEps))
	for i, v := range x {
		x[i] = (v-mean)*invStd*gamma[i] + beta[i]
	}
}

func gelu(x float32) float32 {
	return float32(0.5 * float64(x) * (1.0 + math.Erf(float64(x)/math.Sqrt2)))
}

func softmax3(logits [3]float32) [3]float32 {
	maxV := max(logits[0], max(logits[1], logits[2]))
	var out [3]float32
	var sum float32
	for i := range 3 {
		out[i] = float32(math.Exp(float64(logits[i] - maxV)))
		sum += out[i]
	}
	for i := range 3 {
		out[i] /= sum
	}
	return out
}
