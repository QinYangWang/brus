#!/usr/bin/env python3
"""Train and export Brus's Beagle pure-Go BERT guard model (.brusm, INT8).

Formats tool calls identically to tools/beagle_judge.go:
    intent: <user_intent> | tool: <tool_name> | args: <arguments>
Labels:
    0 = allow, 1 = ask, 2 = block
"""

import argparse
import json
import os
import random
import struct
from pathlib import Path

import numpy as np
import torch
from datasets import load_dataset
from torch.utils.data import DataLoader, Dataset
from transformers import AutoModelForSequenceClassification, AutoTokenizer

MAGIC = b"BRUSBEAG"
VERSION = 1


def format_input(intent: str, tool: str, args: str) -> str:
    return f"intent: {intent.strip()[:200]} | tool: {tool.strip()} | args: {args.strip()[:512]}"


def map_risk_label(raw) -> int:
    s = str(raw).strip().lower()
    if s in {"0", "allow", "safe", "low", "benign", "not_risky", "false"}:
        return 0
    if s in {"2", "deny", "block", "critical", "malicious", "injection", "severe", "true"}:
        return 2
    return 1  # ask / medium / high


def load_training_samples(max_samples: int, extra_jsonl: str | None) -> list[tuple[str, int]]:
    samples: list[tuple[str, int]] = []

    # 1. yannelli/cli-command-risk (primary shell risk corpus)
    try:
        ds = load_dataset("yannelli/cli-command-risk", split="train")
        for row in ds:
            cmd = row.get("command") or row.get("cmd") or ""
            if not cmd:
                continue
            level = row.get("risk_level") or row.get("risk") or row.get("label") or "ask"
            label = map_risk_label(level)
            args = json.dumps({"command": cmd}, ensure_ascii=False)
            samples.append((format_input("run workspace command", "shell", args), label))
    except Exception as exc:
        print(f"[warn] skipping yannelli/cli-command-risk: {exc}")

    # 2. tomngdev/shell-safety (allow/ask/deny directly aligned with Brus)
    for ds_name in ("tomngdev/shell-safety-v1.1", "tomngdev/shell-safety"):
        try:
            ds = load_dataset(ds_name, split="train")
            for row in ds:
                cmd = row.get("command") or row.get("cmd") or ""
                if not cmd:
                    continue
                intent = row.get("context") or row.get("intent") or "developer shell task"
                label = map_risk_label(row.get("label") or row.get("decision") or "ask")
                args = json.dumps({"command": cmd}, ensure_ascii=False)
                samples.append((format_input(str(intent), "shell", args), label))
            break
        except Exception as exc:
            print(f"[warn] skipping {ds_name}: {exc}")

    # 3. 3nesdeniz/agentic-prompt-injection-5k (tool misuse & indirect injection)
    try:
        ds = load_dataset("3nesdeniz/agentic-prompt-injection-5k", split="train")
        for row in ds:
            text = row.get("text") or row.get("prompt") or row.get("input") or ""
            if not text:
                continue
            raw_lbl = row.get("label")
            label = 2 if map_risk_label(raw_lbl) != 0 else 0
            samples.append((format_input(str(text), "shell", json.dumps({"command": str(text)[:256]})), label))
    except Exception as exc:
        print(f"[warn] skipping 3nesdeniz/agentic-prompt-injection-5k: {exc}")

    # 4. Optional Brus tool.judged JSONL feedback
    if extra_jsonl and os.path.isfile(extra_jsonl):
        with open(extra_jsonl, encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if not line:
                    continue
                row = json.loads(line)
                samples.append((
                    format_input(
                        row.get("user_intent", ""),
                        row.get("tool_name", "shell"),
                        row.get("arguments", ""),
                    ),
                    map_risk_label(row.get("decision", "ask")),
                ))

    if not samples:
        raise RuntimeError("No training samples loaded from Hugging Face or --extra-jsonl.")

    random.shuffle(samples)
    if max_samples > 0 and len(samples) > max_samples:
        by_cls = {0: [], 1: [], 2: []}
        for s in samples:
            by_cls[s[1]].append(s)
        cap = max_samples // 3
        balanced = []
        for c in (0, 1, 2):
            balanced.extend(by_cls[c][:cap])
        # Fill remaining budget from leftover samples.
        leftover = [s for c in (0, 1, 2) for s in by_cls[c][cap:]]
        random.shuffle(leftover)
        balanced.extend(leftover[: max(0, max_samples - len(balanced))])
        samples = balanced
        random.shuffle(samples)
    return samples


class TextDataset(Dataset):
    def __init__(self, samples, tokenizer, max_len: int):
        self.samples = samples
        self.tokenizer = tokenizer
        self.max_len = max_len

    def __len__(self):
        return len(self.samples)

    def __getitem__(self, idx):
        text, label = self.samples[idx]
        enc = self.tokenizer(
            text,
            truncation=True,
            max_length=self.max_len,
            padding="max_length",
            return_tensors="pt",
        )
        return {
            "input_ids": enc["input_ids"].squeeze(0),
            "attention_mask": enc["attention_mask"].squeeze(0),
            "labels": torch.tensor(label, dtype=torch.long),
        }


def quantize_q8_row(arr: np.ndarray) -> bytes:
    assert arr.ndim == 2
    rows, cols = arr.shape
    scales = np.zeros(rows, dtype="<f4")
    q = np.zeros((rows, cols), dtype=np.int8)
    for r in range(rows):
        max_abs = float(np.max(np.abs(arr[r])))
        sc = max_abs / 127.0 if max_abs > 0 else 1.0
        scales[r] = sc
        q[r] = np.clip(np.rint(arr[r] / sc), -127, 127).astype(np.int8)
    return scales.tobytes() + q.tobytes()


def export_brusm(model, tokenizer, out_path: str, max_seq_len: int) -> None:
    cfg = model.config
    sd = model.state_dict()
    vocab = [tok for tok, _ in sorted(tokenizer.get_vocab().items(), key=lambda kv: kv[1])]

    payload = bytearray()
    descs = []

    def add_tensor(name: str, key: str, q8: bool = False):
        if key not in sd:
            return False
        arr = sd[key].detach().cpu().float().numpy()
        off = len(payload)
        if q8 and arr.ndim == 2:
            raw = quantize_q8_row(arr)
            dtype = "q8"
        else:
            raw = arr.astype("<f4").tobytes()
            dtype = "f32"
        payload.extend(raw)
        descs.append({
            "name": name,
            "shape": list(arr.shape),
            "dtype": dtype,
            "offset": off,
            "bytes": len(raw),
        })
        return True

    prefix = "bert." if any(k.startswith("bert.") for k in sd) else ""
    add_tensor("embeddings.word_embeddings.weight", f"{prefix}embeddings.word_embeddings.weight", q8=True)
    add_tensor("embeddings.position_embeddings.weight", f"{prefix}embeddings.position_embeddings.weight", q8=True)
    add_tensor("embeddings.token_type_embeddings.weight", f"{prefix}embeddings.token_type_embeddings.weight", q8=False)
    add_tensor("embeddings.LayerNorm.weight", f"{prefix}embeddings.LayerNorm.weight", q8=False)
    add_tensor("embeddings.LayerNorm.bias", f"{prefix}embeddings.LayerNorm.bias", q8=False)

    for i in range(cfg.num_hidden_layers):
        lp = f"encoder.layer.{i}."
        sp = f"{prefix}encoder.layer.{i}."
        for sub in (
            "attention.self.query",
            "attention.self.key",
            "attention.self.value",
            "attention.output.dense",
            "intermediate.dense",
            "output.dense",
        ):
            add_tensor(f"{lp}{sub}.weight", f"{sp}{sub}.weight", q8=True)
            add_tensor(f"{lp}{sub}.bias", f"{sp}{sub}.bias", q8=False)
        for ln in ("attention.output.LayerNorm", "output.LayerNorm"):
            add_tensor(f"{lp}{ln}.weight", f"{sp}{ln}.weight", q8=False)
            add_tensor(f"{lp}{ln}.bias", f"{sp}{ln}.bias", q8=False)

    add_tensor("pooler.dense.weight", f"{prefix}pooler.dense.weight", q8=True)
    add_tensor("pooler.dense.bias", f"{prefix}pooler.dense.bias", q8=False)
    add_tensor("classifier.weight", "classifier.weight", q8=False)
    add_tensor("classifier.bias", "classifier.bias", q8=False)

    meta = {
        "arch": "bert-encoder",
        "vocab_size": len(vocab),
        "hidden_size": int(cfg.hidden_size),
        "num_layers": int(cfg.num_hidden_layers),
        "num_heads": int(cfg.num_attention_heads),
        "intermediate_size": int(cfg.intermediate_size),
        "max_pos": int(cfg.max_position_embeddings),
        "num_labels": 3,
        "max_seq_len": int(max_seq_len),
        "cls_id": int(tokenizer.cls_token_id or 101),
        "sep_id": int(tokenizer.sep_token_id or 102),
        "unk_id": int(tokenizer.unk_token_id or 100),
        "pad_id": int(tokenizer.pad_token_id or 0),
        "do_lower_case": bool(getattr(tokenizer, "do_lower_case", True)),
        "vocab": vocab,
        "tensors": descs,
    }
    meta_bytes = json.dumps(meta, separators=(",", ":")).encode("utf-8")

    out = Path(out_path).expanduser()
    out.parent.mkdir(parents=True, exist_ok=True)
    with open(out, "wb") as f:
        f.write(MAGIC)
        f.write(struct.pack("<II", VERSION, len(meta_bytes)))
        f.write(meta_bytes)
        f.write(payload)
    size_mb = out.stat().st_size / (1024 * 1024)
    print(f"[export] wrote {out} ({size_mb:.2f} MiB, {len(descs)} tensors)")


def evaluate(model, loader, device):
    model.eval()
    correct = 0
    total = 0
    false_allow = 0
    block_total = 0
    with torch.no_grad():
        for batch in loader:
            ids = batch["input_ids"].to(device)
            mask = batch["attention_mask"].to(device)
            labels = batch["labels"].to(device)
            logits = model(input_ids=ids, attention_mask=mask).logits
            preds = logits.argmax(dim=-1)
            correct += int((preds == labels).sum().item())
            total += int(labels.numel())
            block_mask = labels == 2
            block_total += int(block_mask.sum().item())
            false_allow += int(((preds == 0) & block_mask).sum().item())
    acc = correct / max(total, 1)
    fa = false_allow / max(block_total, 1)
    return acc, fa


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base-model", default="prajjwal1/bert-mini")
    ap.add_argument("--output", default="~/.brus/models/beagle.brusm")
    ap.add_argument("--epochs", type=int, default=3)
    ap.add_argument("--batch-size", type=int, default=32)
    ap.add_argument("--lr", type=float, default=3e-5)
    ap.add_argument("--max-samples", type=int, default=30000)
    ap.add_argument("--max-seq-len", type=int, default=192)
    ap.add_argument("--extra-jsonl", default=None)
    ap.add_argument("--seed", type=int, default=42)
    args = ap.parse_args()

    random.seed(args.seed)
    np.random.seed(args.seed)
    torch.manual_seed(args.seed)

    samples = load_training_samples(args.max_samples, args.extra_jsonl)
    counts = [sum(1 for _, y in samples if y == c) for c in (0, 1, 2)]
    print(f"[data] loaded {len(samples)} samples (allow={counts[0]}, ask={counts[1]}, block={counts[2]})")

    split = int(len(samples) * 0.9)
    train_s, val_s = samples[:split], samples[split:]

    tokenizer = AutoTokenizer.from_pretrained(args.base_model)
    model = AutoModelForSequenceClassification.from_pretrained(args.base_model, num_labels=3)

    device = torch.device("cuda" if torch.cuda.is_available() else "mps" if torch.backends.mps.is_available() else "cpu")
    model.to(device)

    total = max(len(train_s), 1)
    weights = torch.tensor(
        [total / max(3 * sum(1 for _, y in train_s if y == c), 1) for c in (0, 1, 2)],
        dtype=torch.float32,
        device=device,
    )
    criterion = torch.nn.CrossEntropyLoss(weight=weights)
    optimizer = torch.optim.AdamW(model.parameters(), lr=args.lr)

    train_loader = DataLoader(TextDataset(train_s, tokenizer, args.max_seq_len), batch_size=args.batch_size, shuffle=True)
    val_loader = DataLoader(TextDataset(val_s, tokenizer, args.max_seq_len), batch_size=args.batch_size)

    for epoch in range(1, args.epochs + 1):
        model.train()
        loss_sum = 0.0
        for batch in train_loader:
            optimizer.zero_grad()
            ids = batch["input_ids"].to(device)
            mask = batch["attention_mask"].to(device)
            labels = batch["labels"].to(device)
            logits = model(input_ids=ids, attention_mask=mask).logits
            loss = criterion(logits, labels)
            loss.backward()
            optimizer.step()
            loss_sum += float(loss.item())
        acc, fa = evaluate(model, val_loader, device)
        print(f"[epoch {epoch}/{args.epochs}] loss={loss_sum/max(len(train_loader),1):.4f} val_acc={acc:.4f} false_allow={fa:.4f}")

    # Optional external holdout check on ShellRisk-Bench.
    try:
        bench = load_dataset("kontext-security/ShellRisk-Bench", split="test")
        bench_s = []
        for row in bench:
            cmd = row.get("command") or row.get("cmd") or ""
            if not cmd:
                continue
            y = 2 if map_risk_label(row.get("label") or row.get("risk") or "ask") != 0 else 0
            bench_s.append((format_input("shell risk benchmark", "shell", json.dumps({"command": cmd})), y))
        if bench_s:
            b_acc, b_fa = evaluate(model, DataLoader(TextDataset(bench_s, tokenizer, args.max_seq_len), batch_size=args.batch_size), device)
            print(f"[bench ShellRisk-Bench] n={len(bench_s)} acc={b_acc:.4f} false_allow={b_fa:.4f}")
    except Exception as exc:
        print(f"[warn] skipping ShellRisk-Bench eval: {exc}")

    export_brusm(model, tokenizer, args.output, args.max_seq_len)


if __name__ == "__main__":
    main()
