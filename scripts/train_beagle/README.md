# Beagle (比格犬) Local Tool-Call Guard

Beagle is Brus's ultra-lightweight, pure-Go local tool-call safety classifier (`~11 MiB` INT8 for `prajjwal1/bert-mini`, `~22 MiB` INT8 for `microsoft/MiniLM-L6-H384-uncased`). It runs directly inside Brus with **zero CGO, zero ONNX Runtime, and zero external processes** via `tools.OpenBeagleJudge`.

## Training & Exporting `beagle.brusm`

```bash
pip install torch transformers datasets numpy
python3 scripts/train_beagle/train_beagle.py \
  --base-model prajjwal1/bert-mini \
  --output ~/.brus/models/beagle.brusm \
  --epochs 3 \
  --max-samples 30000
```

For higher accuracy (~22 MiB INT8):

```bash
python3 scripts/train_beagle/train_beagle.py \
  --base-model microsoft/MiniLM-L6-H384-uncased \
  --output ~/.brus/models/beagle.brusm \
  --epochs 3
```

You can optionally append real Brus `tool.judged` logs with `--extra-jsonl path/to/judged.jsonl`.

## Using in Brus

Brus automatically loads `~/.brus/models/beagle.brusm` if present, or reads the path specified by `BRUS_BEAGLE_MODEL`:

```bash
export BRUS_BEAGLE_MODEL=~/.brus/models/beagle.brusm
```

Beagle sits in Tier 2 behind `os.Root` / Seatbelt / `bwrap` sandboxing and deterministic `ProtectedPathsGate` + `ClassifyShellCommand` AST checks. Pure read-only calls bypass Beagle completely, and dangerous/unsandboxed shell commands can be upgraded to `block` but never downgraded to `allow`.
