#!/usr/bin/env python3
"""Multi-harness public benchmark runner for GitHub Actions (Docker / Linux amd64).

Harnesses:
  - brus         (chat / responses / anthropic)
  - pi           (@mariozechner/pi-coding-agent, openai-completions)
  - codex        (@openai/codex, responses)
  - claude-code  (@anthropic-ai/claude-code, anthropic-messages)

Suites (public coding benchmarks runnable on ubuntu-latest):
  - terminal-bench-2.1      (harbor-framework/terminal-bench-2-1)
  - terminal-bench-science  (harbor-framework/terminal-bench-science)
  - swebench-verified       (princeton-nlp/SWE-bench_Verified)
  - aider-polyglot          (Aider-AI/polyglot-benchmark, Go + Python)
  - terminal-bench-2        (alias/legacy: harbor-framework/terminal-bench-2)

Secret hygiene:
  BENCH_API_KEY is read strictly from environment and forwarded to docker exec
  via `-e BENCH_API_KEY` (never printed, logged, or embedded into committed files).
"""

from __future__ import annotations

import argparse
import json
import os
import re
import shlex
import shutil
import sqlite3
import subprocess
import time
import urllib.request
from pathlib import Path
from typing import Any

# Deterministic SWE-bench Verified subset across 8 repositories.
SWE_BENCH_LIST = [
    {"instance_id": "django__django-16667", "offset": 240, "kind": "django"},
    {"instance_id": "django__django-16819", "offset": 242, "kind": "django"},
    {"instance_id": "sympy__sympy-24066", "offset": 494, "kind": "sympy"},
    {"instance_id": "sympy__sympy-24443", "offset": 496, "kind": "sympy"},
    {"instance_id": "pytest-dev__pytest-10051", "offset": 330, "kind": "pytest"},
    {"instance_id": "astropy__astropy-12907", "offset": 0, "kind": "pytest"},
    {"instance_id": "django__django-11815", "offset": 61, "kind": "django"},
    {"instance_id": "sphinx-doc__sphinx-8638", "offset": 410, "kind": "pytest"},
    {"instance_id": "psf__requests-6028", "offset": 297, "kind": "pytest"},
    {"instance_id": "sympy__sympy-24213", "offset": 495, "kind": "sympy"},
    {"instance_id": "django__django-14349", "offset": 150, "kind": "django"},
    {"instance_id": "pytest-dev__pytest-7205", "offset": 340, "kind": "pytest"},
    {"instance_id": "astropy__astropy-13033", "offset": 1, "kind": "pytest"},
    {"instance_id": "django__django-15277", "offset": 184, "kind": "django"},
    {"instance_id": "matplotlib__matplotlib-22865", "offset": 261, "kind": "pytest"},
    {"instance_id": "scikit-learn__scikit-learn-10908", "offset": 351, "kind": "pytest"},
    {"instance_id": "sympy__sympy-23262", "offset": 489, "kind": "sympy"},
    {"instance_id": "django__django-15987", "offset": 213, "kind": "django"},
    {"instance_id": "sphinx-doc__sphinx-8721", "offset": 411, "kind": "pytest"},
    {"instance_id": "astropy__astropy-13398", "offset": 3, "kind": "pytest"},
    {"instance_id": "django__django-16032", "offset": 214, "kind": "django"},
    {"instance_id": "psf__requests-5414", "offset": 296, "kind": "pytest"},
    {"instance_id": "sympy__sympy-24539", "offset": 497, "kind": "sympy"},
    {"instance_id": "django__django-15930", "offset": 210, "kind": "django"},
    {"instance_id": "pytest-dev__pytest-10081", "offset": 331, "kind": "pytest"},
]

# Deterministic Terminal-Bench 2.0 / 2.1 task list (excludes fix-git whose upstream setup.sh fails).
TB2_TASK_LIST = [
    "cancel-async-tasks",
    "log-summary-date-ranges",
    "sqlite-db-truncate",
    "break-filter-js-from-html",
    "regex-log",
    "filter-js-from-html",
    "git-leak-recovery",
    "sanitize-git-repo",
    "vulnerable-secret",
    "large-scale-text-editing",
    "count-dataset-tokens",
    "multi-source-data-merger",
    "extract-elf",
    "chess-best-move",
    "write-compressor",
]

# Deterministic Aider Polyglot subset (Go + Python).
AIDER_TASKS = [
    ("go", "bank-account"),
    ("python", "zebra-puzzle"),
    ("go", "tree-building"),
    ("python", "react"),
    ("go", "robot-simulator"),
    ("python", "poker"),
    ("go", "parallel-letter-frequency"),
    ("python", "rest-api"),
    ("go", "pov"),
    ("python", "markdown"),
    ("go", "variable-length-quantity"),
    ("python", "food-chain"),
]

HARNESS_PROTOCOLS = {
    "brus": "brus/{api}",
    "pi": "openai-completions",
    "codex": "responses",
    "claude-code": "anthropic-messages",
}


# ----------------------------- Pure Telemetry & Reward Parsers -----------------------------

def extract_entry_text(body: str) -> str:
    try:
        obj = json.loads(body)
    except Exception:
        return body
    if isinstance(obj, dict):
        content = obj.get("content")
        if isinstance(content, str):
            return content
        if isinstance(content, list):
            parts = []
            for p in content:
                if isinstance(p, dict) and p.get("text"):
                    parts.append(str(p["text"]))
                elif isinstance(p, str):
                    parts.append(p)
            return "\n".join(parts)
    return body


def parse_harbor_reward(reward_txt: str = "", reward_json: str = "") -> float | None:
    """Parse Harbor verifier reward from reward.txt or reward.json as a 0.0..1.0 float."""
    if reward_json and reward_json.strip():
        try:
            obj = json.loads(reward_json.strip())
            if isinstance(obj, dict) and obj.get("reward") is not None:
                return max(0.0, min(1.0, float(obj["reward"])))
        except Exception:
            pass
    if reward_txt and reward_txt.strip():
        try:
            val = float(reward_txt.strip().splitlines()[-1].strip())
            return max(0.0, min(1.0, val))
        except Exception:
            pass
    return None


def parse_brus_db(db_path: Path) -> dict[str, Any]:
    out: dict[str, Any] = {
        "first_turn_input": None,
        "total_input": 0,
        "cached_input": 0,
        "output": 0,
        "total_tokens": 0,
        "model_turns": 0,
        "tool_calls": 0,
        "tool_breakdown": {},
        "compaction_count": 0,
        "compaction_avg_bytes": 0.0,
    }
    if not db_path.exists():
        return out
    con = sqlite3.connect(str(db_path))
    con.row_factory = sqlite3.Row
    try:
        sess = con.execute("SELECT id FROM session ORDER BY rowid ASC LIMIT 1").fetchone()
        if not sess:
            return out
        sid = sess["id"]
        acc_rows = con.execute(
            """
            SELECT COALESCE(a.input, 0) AS input,
                   COALESCE(a.cached_input, 0) AS cached_input,
                   COALESCE(a.output, 0) AS output
            FROM task t
            JOIN run r ON r.id = t.run
            LEFT JOIN accounting a ON a.task = t.id
            WHERE r.session = ? AND t.kind = 'model'
            ORDER BY t.rowid ASC
            """,
            (sid,),
        ).fetchall()
        if acc_rows:
            out["first_turn_input"] = int(acc_rows[0]["input"])
            out["model_turns"] = len(acc_rows)
            out["total_input"] = sum(int(r["input"]) for r in acc_rows)
            out["cached_input"] = sum(int(r["cached_input"]) for r in acc_rows)
            out["output"] = sum(int(r["output"]) for r in acc_rows)
            out["total_tokens"] = out["total_input"] + out["output"]

        tool_rows = con.execute(
            """
            SELECT COALESCE(json_extract(t.input,'$.function.name'), json_extract(t.input,'$.name'), 'unknown') AS name,
                   COUNT(*) AS cnt
            FROM task t JOIN run r ON r.id=t.run
            WHERE r.session=? AND t.kind='tool'
            GROUP BY name ORDER BY cnt DESC, name ASC
            """,
            (sid,),
        ).fetchall()
        bd = {r["name"]: int(r["cnt"]) for r in tool_rows}
        out["tool_breakdown"] = bd
        out["tool_calls"] = sum(bd.values())

        comp_rows = con.execute(
            "SELECT body FROM entry WHERE session=? AND kind='compaction'",
            (sid,),
        ).fetchall()
        sizes = [len(extract_entry_text(r["body"]).encode("utf-8")) for r in comp_rows]
        if sizes:
            out["compaction_count"] = len(sizes)
            out["compaction_avg_bytes"] = round(sum(sizes) / len(sizes), 1)
    finally:
        con.close()
    return out


def _iter_json_lines(text: str) -> list[dict[str, Any]]:
    objs = []
    for line in text.splitlines():
        line = line.strip()
        if not line or not line.startswith("{"):
            continue
        try:
            obj = json.loads(line)
        except Exception:
            continue
        if isinstance(obj, dict):
            objs.append(obj)
    return objs


def parse_pi_jsonl(text: str) -> dict[str, Any]:
    out: dict[str, Any] = {
        "first_turn_input": None,
        "total_input": 0,
        "cached_input": 0,
        "output": 0,
        "total_tokens": 0,
        "model_turns": 0,
        "tool_calls": 0,
    }
    for obj in _iter_json_lines(text):
        etype = obj.get("type", "")
        if etype in ("tool_execution_start", "tool_call"):
            out["tool_calls"] += 1
        msg = obj.get("message") if isinstance(obj.get("message"), dict) else None
        if etype == "message_end" and msg and msg.get("role") == "assistant":
            out["model_turns"] += 1
            usage = msg.get("usage") or {}
            if isinstance(usage, dict):
                inp = int(usage.get("input") or usage.get("input_tokens") or 0)
                cin = int(usage.get("cacheRead") or usage.get("cached_input_tokens") or 0)
                outp = int(usage.get("output") or usage.get("output_tokens") or 0)
                tot = int(usage.get("totalTokens") or usage.get("total_tokens") or (inp + outp))
                if out["first_turn_input"] is None and inp > 0:
                    out["first_turn_input"] = inp
                out["total_input"] += inp
                out["cached_input"] += cin
                out["output"] += outp
                out["total_tokens"] += tot if tot > 0 else (inp + outp)
        elif etype == "turn_end" and isinstance(obj.get("usage"), dict) and out["model_turns"] == 0:
            usage = obj["usage"]
            inp = int(usage.get("input") or usage.get("input_tokens") or 0)
            outp = int(usage.get("output") or usage.get("output_tokens") or 0)
            if out["first_turn_input"] is None and inp > 0:
                out["first_turn_input"] = inp
            out["total_input"] += inp
            out["output"] += outp
            out["total_tokens"] += inp + outp
    return out


def parse_codex_jsonl(text: str) -> dict[str, Any]:
    out: dict[str, Any] = {
        "first_turn_input": None,
        "total_input": 0,
        "cached_input": 0,
        "output": 0,
        "total_tokens": 0,
        "model_turns": 0,
        "tool_calls": 0,
    }
    for obj in _iter_json_lines(text):
        etype = obj.get("type", "")
        if etype == "item.completed":
            item = obj.get("item") or {}
            if isinstance(item, dict) and item.get("type") in ("command_execution", "file_change", "mcp_tool_call", "function_call"):
                out["tool_calls"] += 1
        elif etype == "turn.completed":
            out["model_turns"] += 1
            usage = obj.get("usage") or {}
            if isinstance(usage, dict):
                inp = int(usage.get("input_tokens") or 0)
                cin = int(usage.get("cached_input_tokens") or 0)
                outp = int(usage.get("output_tokens") or 0)
                if out["first_turn_input"] is None and inp > 0:
                    out["first_turn_input"] = inp
                out["total_input"] += inp
                out["cached_input"] += cin
                out["output"] += outp
                out["total_tokens"] += inp + outp
    return out


def parse_claude_json(text: str) -> dict[str, Any]:
    out: dict[str, Any] = {
        "first_turn_input": None,
        "total_input": 0,
        "cached_input": 0,
        "output": 0,
        "total_tokens": 0,
        "model_turns": 0,
        "tool_calls": 0,
    }
    data = None
    try:
        data = json.loads(text)
    except Exception:
        for line in reversed(text.splitlines()):
            line = line.strip()
            if line.startswith("{") and line.endswith("}"):
                try:
                    data = json.loads(line)
                    break
                except Exception:
                    continue
    if not isinstance(data, dict):
        return out
    usage = data.get("usage") or {}
    if isinstance(usage, dict):
        inp = int(usage.get("input_tokens") or 0)
        cache_read = int(usage.get("cache_read_input_tokens") or 0)
        cache_create = int(usage.get("cache_creation_input_tokens") or 0)
        outp = int(usage.get("output_tokens") or 0)
        total_in = inp + cache_read + cache_create
        out["total_input"] = total_in
        out["cached_input"] = cache_read
        out["output"] = outp
        out["total_tokens"] = total_in + outp
    if data.get("num_turns") is not None:
        out["model_turns"] = int(data["num_turns"])
    if data.get("total_cost_usd") is not None:
        out["cost_usd"] = float(data["total_cost_usd"])
    return out


# ----------------------------- Shell & Dataset Helpers -----------------------------

def sh(cmd: list[str], timeout: int = 300, env: dict[str, str] | None = None, check: bool = False) -> tuple[int, str, str, float, bool]:
    t0 = time.monotonic()
    try:
        p = subprocess.run(cmd, env=env, capture_output=True, text=True, timeout=timeout, errors="replace")
        res = (p.returncode, p.stdout or "", p.stderr or "", round(time.monotonic() - t0, 2), False)
        if check and p.returncode != 0:
            raise RuntimeError(f"cmd failed rc={p.returncode}: {' '.join(cmd[:5])}\nstderr={res[2][-400:]}")
        return res
    except subprocess.TimeoutExpired as exc:
        out = exc.stdout.decode("utf-8", "replace") if isinstance(exc.stdout, bytes) else (exc.stdout or "")
        err = exc.stderr.decode("utf-8", "replace") if isinstance(exc.stderr, bytes) else (exc.stderr or "")
        return (-1, out, err, round(time.monotonic() - t0, 2), True)


def brus_endpoint(brus_api: str, openai_base: str, anthropic_base: str) -> str:
    if brus_api == "anthropic":
        base = anthropic_base.rstrip("/")
        return base if base.endswith("/messages") else (base + "/messages" if base.endswith("/v1") else base + "/v1/messages")
    base = openai_base.rstrip("/")
    suffix = "/responses" if brus_api == "responses" else "/chat/completions"
    return base if base.endswith(suffix) else base + suffix


def fetch_swe_row(instance_id: str, offset: int) -> dict[str, Any]:
    def get_batch(off: int, length: int) -> dict[str, Any]:
        url = (
            "https://datasets-server.huggingface.co/rows?"
            f"dataset=princeton-nlp/SWE-bench_Verified&config=default&split=test&offset={off}&length={length}"
        )
        req = urllib.request.Request(url, headers={"User-Agent": "brus-bench"})
        with urllib.request.urlopen(req, timeout=25) as resp:
            return json.loads(resp.read().decode("utf-8"))

    data = get_batch(offset, 1)
    if data.get("rows") and data["rows"][0]["row"]["instance_id"] == instance_id:
        return data["rows"][0]["row"]
    data = get_batch(max(0, offset - 5), 20)
    for item in data.get("rows") or []:
        if item["row"]["instance_id"] == instance_id:
            return item["row"]
    raise RuntimeError(f"Could not find {instance_id} near offset {offset}")


def parse_patch_files(patch_text: str) -> list[str]:
    files = []
    for line in patch_text.splitlines():
        if line.startswith("diff --git "):
            parts = line.split()
            if len(parts) >= 4 and parts[2].startswith("a/"):
                f = parts[2][2:]
                if f not in files:
                    files.append(f)
    return files


def django_modules_from_files(files: list[str]) -> list[str]:
    mods = []
    for f in files:
        if f.startswith("tests/") and f.endswith(".py"):
            m = f[len("tests/"):-3].replace("/", ".")
            if m.endswith(".__init__"):
                m = m[:-len(".__init__")]
            if m not in mods:
                mods.append(m)
    return mods


def check_f2p_passed(f2p_list: list[str], eval_kind: str, output: str) -> tuple[bool, list[str]]:
    missing = []
    if eval_kind == "pytest":
        for test in f2p_list:
            if not re.search(r"^PASSED\s+" + re.escape(test) + r"(?:\s|$)", output, re.MULTILINE):
                missing.append(test)
    elif eval_kind == "django":
        for test in f2p_list:
            name_only = test.split()[0]
            if not re.search(re.escape(name_only) + r"\s*\([^)]*\)\s*(?:\.{3}|\n.*)?\s*ok\b", output, re.MULTILINE):
                missing.append(test)
    elif eval_kind == "sympy":
        for test in f2p_list:
            if not re.search(r"\b" + re.escape(test) + r"\s+ok\b", output, re.MULTILINE):
                missing.append(test)
    return len(missing) == 0, missing


# ----------------------------- Harness Invocation -----------------------------

def run_harness_in_container(
    cname: str,
    harness: str,
    workdir: str,
    prompt: str,
    out_dir: Path,
    args: argparse.Namespace,
) -> tuple[dict[str, Any], int, float, bool]:
    # Never print BENCH_API_KEY; inherit it strictly in the docker exec process environment.
    env = os.environ.copy()
    if not env.get("BENCH_API_KEY"):
        raise RuntimeError("BENCH_API_KEY environment variable is required")

    if harness == "brus":
        ep = brus_endpoint(args.brus_api, args.openai_base_url, args.anthropic_base_url)
        key_var = "ANTHROPIC_API_KEY" if args.brus_api == "anthropic" else "OPENAI_API_KEY"
        inner = (
            f'export {key_var}="$BENCH_API_KEY"; '
            f'exec /opt/bench-agents/brus/brus chat {shlex.quote(prompt)}'
        )
        cmd = [
            "docker", "exec",
            "-e", "BENCH_API_KEY",
            "-e", f"BRUS_API={args.brus_api}",
            "-e", f"BRUS_ENDPOINT={ep}",
            "-e", f"BRUS_MODEL={args.model}",
            "-e", "BRUS_DB=/brus-out/brus.db",
            "-e", f'BRUS_ROOTS={json.dumps({"repo": workdir})}',
            "-e", "BRUS_WORKSPACE=repo",
            "-e", "BRUS_MODE=trust",
            "-e", f"BRUS_EFFORT={args.effort}",
            "-e", "BRUS_BEAGLE_ENABLED=false",
            "-e", "BRUS_AUTO_TITLE=false",
            "-e", "BRUS_ASK_USER=false",
            "-e", "BRUS_DELEGATE=true",
            "-w", workdir,
            cname, "sh", "-c", inner,
        ]
        rc, stdout, stderr, wall, to = sh(cmd, timeout=args.timeout, env=env)
        (out_dir / "agent.log").write_text(stderr[-4000:], encoding="utf-8")
        return parse_brus_db(out_dir / "brus.db"), rc, wall, to

    path_prefix = "/opt/bench-agents/node/bin:/opt/bench-agents/npm/bin:$PATH"

    if harness == "pi":
        pi_models = {
            "providers": {
                "custom": {
                    "baseUrl": args.openai_base_url,
                    "api": "openai-completions",
                    "apiKey": "$BENCH_API_KEY",
                    "models": [
                        {
                            "id": args.model,
                            "name": args.model,
                            "contextWindow": 1048576,
                            "maxTokens": 32768,
                        }
                    ],
                }
            }
        }
        models_json = json.dumps(pi_models)
        inner = (
            f'export PATH={path_prefix} PI_CODING_AGENT_DIR=/tmp/pi-agent; '
            'mkdir -p /tmp/pi-agent; '
            f'printf %s {shlex.quote(models_json)} > /tmp/pi-agent/models.json; '
            f'exec pi --mode json --provider custom --model {shlex.quote(args.model)} --no-session {shlex.quote(prompt)}'
        )
        cmd = ["docker", "exec", "-e", "BENCH_API_KEY", "-w", workdir, cname, "sh", "-c", inner]
        rc, stdout, stderr, wall, to = sh(cmd, timeout=args.timeout, env=env)
        (out_dir / "pi.jsonl").write_text(stdout, encoding="utf-8")
        (out_dir / "agent.log").write_text(stderr[-4000:], encoding="utf-8")
        return parse_pi_jsonl(stdout), rc, wall, to

    if harness == "codex":
        toml = (
            f'model = {json.dumps(args.model)}\n'
            'model_provider = "custom"\n\n'
            '[model_providers.custom]\n'
            'name = "Custom"\n'
            f'base_url = {json.dumps(args.openai_base_url)}\n'
            'env_key = "BENCH_API_KEY"\n'
            'wire_api = "responses"\n'
        )
        inner = (
            f'export PATH={path_prefix} CODEX_HOME=/tmp/codex-home; '
            'mkdir -p /tmp/codex-home; '
            f'printf %s {shlex.quote(toml)} > /tmp/codex-home/config.toml; '
            f'exec codex exec --dangerously-bypass-approvals-and-sandbox --json {shlex.quote(prompt)}'
        )
        cmd = ["docker", "exec", "-e", "BENCH_API_KEY", "-w", workdir, cname, "sh", "-c", inner]
        rc, stdout, stderr, wall, to = sh(cmd, timeout=args.timeout, env=env)
        (out_dir / "codex.jsonl").write_text(stdout, encoding="utf-8")
        (out_dir / "agent.log").write_text(stderr[-4000:], encoding="utf-8")
        return parse_codex_jsonl(stdout), rc, wall, to

    if harness == "claude-code":
        inner = (
            f'export PATH={path_prefix} '
            f'ANTHROPIC_BASE_URL={shlex.quote(args.anthropic_base_url)} '
            'ANTHROPIC_AUTH_TOKEN="$BENCH_API_KEY" '
            'ANTHROPIC_API_KEY="" '
            'CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY=1 '
            'DISABLE_TELEMETRY=1; '
            f'exec claude -p --model {shlex.quote(args.model)} --dangerously-skip-permissions --output-format json {shlex.quote(prompt)}'
        )
        cmd = ["docker", "exec", "-e", "BENCH_API_KEY", "-w", workdir, cname, "sh", "-c", inner]
        rc, stdout, stderr, wall, to = sh(cmd, timeout=args.timeout, env=env)
        (out_dir / "claude.json").write_text(stdout, encoding="utf-8")
        (out_dir / "agent.log").write_text(stderr[-4000:], encoding="utf-8")
        return parse_claude_json(stdout), rc, wall, to

    raise ValueError(f"Unsupported harness: {harness}")


# ----------------------------- Generic Harbor Suite Runner -----------------------------

def _discover_harbor_tasks(repo_dir: Path, subdirs: list[str], preferred: list[str] | None = None) -> list[tuple[str, Path]]:
    found: dict[str, Path] = {}
    for sub in subdirs:
        root = repo_dir / sub
        if not root.is_dir():
            continue
        for inst in sorted(root.rglob("instruction.md")):
            tdir = inst.parent
            if (tdir / "environment").is_dir() and (tdir / "tests" / "test.sh").is_file():
                found.setdefault(tdir.name, tdir)
    if preferred:
        ordered = [(name, found[name]) for name in preferred if name in found]
        seen = {name for name, _ in ordered}
        ordered.extend((name, p) for name, p in sorted(found.items()) if name not in seen)
        return ordered
    return sorted(found.items())


def run_harbor_suite(
    suite_name: str,
    repo_url: str,
    subdirs: list[str],
    preferred_tasks: list[str] | None,
    args: argparse.Namespace,
    agents_dir: Path,
    out_root: Path,
) -> dict[str, Any]:
    repo_dir = out_root / f"_repo_{suite_name.replace('.', '_')}"
    if not (repo_dir / ".git").exists():
        sh(["git", "clone", "--depth", "1", repo_url, str(repo_dir)], timeout=240, check=True)

    discovered = _discover_harbor_tasks(repo_dir, subdirs, preferred_tasks)
    selected = discovered[: args.sample_size]
    tasks_out: list[dict[str, Any]] = []
    skipped: list[dict[str, Any]] = []

    for task_id, tdir in selected:
        print(f"[{suite_name}] {task_id} ({args.harness})", flush=True)
        img = f"harbor-{suite_name.replace('.', '_')}-{task_id}:local"
        built_local = False
        brc, _, _, _, bto = sh(["docker", "build", "-q", "-t", img, str(tdir / "environment")], timeout=600)
        if brc == 0 and not bto:
            built_local = True
        else:
            skipped.append({"id": task_id, "reason": f"docker build failed rc={brc}"})
            continue

        _, wd_out, _, _, _ = sh(["docker", "inspect", "--format", "{{.Config.WorkingDir}}", img], timeout=15)
        workdir = wd_out.strip() or "/app"
        instruction = (tdir / "instruction.md").read_text(encoding="utf-8")

        out_dir = out_root / suite_name / task_id
        out_dir.mkdir(parents=True, exist_ok=True)
        cname = f"bench-{suite_name.replace('.', '_')}-{args.harness}-{int(time.time())}"
        try:
            sh([
                "docker", "run", "-d", "--name", cname,
                "-v", f"{agents_dir}:/opt/bench-agents:ro",
                "-v", f"{out_dir}:/brus-out",
                img, "sleep", "1800",
            ], timeout=60, check=True)
            metrics, arc, wall, ato = run_harness_in_container(cname, args.harness, workdir, instruction, out_dir, args)

            # Anti-cheat: copy official /tests strictly after agent exits.
            sh(["docker", "exec", cname, "mkdir", "-p", "/tests", "/logs/verifier"], timeout=15, check=True)
            sh(["docker", "cp", str(tdir / "tests") + "/.", f"{cname}:/tests/"], timeout=30, check=True)
            vrc, vout, verr, _, vto = sh(["docker", "exec", "-w", workdir, cname, "bash", "/tests/test.sh"], timeout=240)
            _, rew_txt, _, _, _ = sh(["docker", "exec", cname, "cat", "/logs/verifier/reward.txt"], timeout=15)
            _, rew_json, _, _, _ = sh(["docker", "exec", cname, "cat", "/logs/verifier/reward.json"], timeout=15)
            (out_dir / "verifier.log").write_text(vout + "\n--- STDERR ---\n" + verr, encoding="utf-8")

            reward = parse_harbor_reward(rew_txt, rew_json)
            if reward is None:
                reward = 0.0
            score = round(reward * 100.0, 1)
            passed = (reward >= 1.0 - 1e-9) and (not vto)
            tasks_out.append({
                "id": task_id,
                "passed": passed,
                "score": score,
                "reward": reward,
                "verifier_rc": vrc,
                "agent_rc": arc,
                "agent_timeout": ato,
                "wall_s": wall,
                **metrics,
            })
            print(f"[{suite_name}] {task_id} -> SCORE={score} PASS={passed} tot={metrics.get('total_tokens')} wall={wall}s", flush=True)
        finally:
            sh(["docker", "rm", "-f", cname], timeout=30)
            if built_local:
                sh(["docker", "rmi", "-f", img], timeout=60)

    shutil.rmtree(repo_dir, ignore_errors=True)
    return {"tasks": tasks_out, "skipped": skipped}


# ----------------------------- SWE-bench Verified -----------------------------

def run_swebench(args: argparse.Namespace, agents_dir: Path, out_root: Path) -> tuple[dict[str, Any], list[str]]:
    tasks_out: list[dict[str, Any]] = []
    skipped: list[dict[str, Any]] = []
    predictions: list[str] = []

    for spec in SWE_BENCH_LIST[: args.sample_size]:
        iid = spec["instance_id"]
        kind = spec["kind"]
        print(f"[swebench-verified] {iid} ({args.harness})", flush=True)
        try:
            row = fetch_swe_row(iid, spec["offset"])
        except Exception as exc:
            skipped.append({"id": iid, "reason": f"dataset fetch failed: {exc}"})
            continue

        image = "docker.io/swebench/sweb.eval.x86_64." + iid.replace("__", "_1776_").lower() + ":latest"
        prc, _, _, _, pto = sh(["docker", "pull", "-q", image], timeout=600)
        if prc != 0 or pto:
            skipped.append({"id": iid, "reason": f"docker pull failed rc={prc}"})
            continue

        out_dir = out_root / "swebench-verified" / iid
        out_dir.mkdir(parents=True, exist_ok=True)
        cname = f"bench-swe-{args.harness}-{int(time.time())}"
        test_patch = row["test_patch"]
        test_files = parse_patch_files(test_patch)
        f2p = json.loads(row["FAIL_TO_PASS"])

        prompt = (
            "You are solving a real issue in the repository at /testbed.\n"
            "Read the problem statement carefully, locate the root cause, implement a minimal correct fix, "
            "and verify it with the repository's test suite using /opt/miniconda3/envs/testbed/bin/pytest "
            "(or /opt/miniconda3/envs/testbed/bin/python ./tests/runtests.py for Django, "
            "or /opt/miniconda3/envs/testbed/bin/python bin/test for SymPy). "
            "Do not modify git history or commit.\n\n"
            + row["problem_statement"]
        )

        try:
            sh([
                "docker", "run", "-d", "--name", cname,
                "-v", f"{agents_dir}:/opt/bench-agents:ro",
                "-v", f"{out_dir}:/brus-out",
                image, "sleep", "1800",
            ], timeout=60, check=True)

            metrics, arc, wall, ato = run_harness_in_container(cname, args.harness, "/testbed", prompt, out_dir, args)
            _, diff_out, _, _, _ = sh(["docker", "exec", cname, "git", "-C", "/testbed", "diff"], timeout=30)
            (out_dir / "model.patch").write_text(diff_out, encoding="utf-8")
            predictions.append(json.dumps({"instance_id": iid, "model_name_or_path": f"{args.harness}/{args.model}", "model_patch": diff_out}))

            # Anti-cheat: apply official test_patch strictly after agent exits.
            if test_files:
                sh(["docker", "exec", cname, "git", "-C", "/testbed", "checkout", "--"] + test_files, timeout=30)
            tp_host = out_dir / "test.patch"
            tp_host.write_text(test_patch, encoding="utf-8")
            sh(["docker", "cp", str(tp_host), f"{cname}:/tmp/test.patch"], timeout=30, check=True)
            aprc, _, aperr, _, _ = sh(["docker", "exec", cname, "git", "-C", "/testbed", "apply", "/tmp/test.patch"], timeout=30)
            if aprc != 0:
                resolved, eval_rc, f2p_ok = False, aprc, False
                (out_dir / "eval.log").write_text(f"test_patch apply failed: {aperr}", encoding="utf-8")
            else:
                if kind == "pytest":
                    ecmd = ["docker", "exec", "-w", "/testbed", cname, "/opt/miniconda3/envs/testbed/bin/pytest", "-rA"] + test_files
                elif kind == "django":
                    mods = django_modules_from_files(test_files)
                    ecmd = ["docker", "exec", "-w", "/testbed", cname, "/opt/miniconda3/envs/testbed/bin/python", "./tests/runtests.py", "--parallel", "1", "--verbosity", "2"] + mods
                else:
                    ecmd = ["docker", "exec", "-w", "/testbed", cname, "/opt/miniconda3/envs/testbed/bin/python", "bin/test", "-C", "--verbose"] + test_files
                eval_rc, eout, eerr, _, eto = sh(ecmd, timeout=240)
                (out_dir / "eval.log").write_text(eout + "\n--- STDERR ---\n" + eerr, encoding="utf-8")
                f2p_ok, _ = check_f2p_passed(f2p, kind, eout + "\n" + eerr)
                resolved = (eval_rc == 0) and (not eto) and f2p_ok

            tasks_out.append({
                "id": iid,
                "passed": resolved,
                "score": 100.0 if resolved else 0.0,
                "eval_rc": eval_rc,
                "f2p_ok": f2p_ok,
                "agent_rc": arc,
                "agent_timeout": ato,
                "wall_s": wall,
                "patch_bytes": len(diff_out.encode("utf-8")),
                **metrics,
            })
            print(f"[swebench-verified] {iid} -> PASS={resolved} tot={metrics.get('total_tokens')} wall={wall}s", flush=True)
        finally:
            sh(["docker", "rm", "-f", cname], timeout=30)
            sh(["docker", "rmi", "-f", image], timeout=60)

    return {"tasks": tasks_out, "skipped": skipped}, predictions


# ----------------------------- Aider Polyglot (Go + Python) -----------------------------

def run_aider_polyglot(args: argparse.Namespace, agents_dir: Path, out_root: Path) -> dict[str, Any]:
    repo_dir = out_root / "_repo_aider_polyglot"
    if not (repo_dir / ".git").exists():
        sh(["git", "clone", "--depth", "1", "https://github.com/Aider-AI/polyglot-benchmark.git", str(repo_dir)], timeout=180, check=True)

    tasks_out: list[dict[str, Any]] = []
    skipped: list[dict[str, Any]] = []
    go_img = "docker.io/library/golang:1.23-bookworm"
    py_img = "docker.io/library/python:3.12-slim"

    for lang, slug in AIDER_TASKS[: args.sample_size]:
        task_id = f"{lang}/{slug}"
        ex_dir = repo_dir / lang / "exercises" / "practice" / slug
        if not ex_dir.is_dir():
            skipped.append({"id": task_id, "reason": "exercise directory missing"})
            continue

        print(f"[aider-polyglot] {task_id} ({args.harness})", flush=True)
        out_dir = out_root / "aider-polyglot" / f"{lang}__{slug}"
        work_dir = out_dir / "work"
        if work_dir.exists():
            shutil.rmtree(work_dir)
        work_dir.mkdir(parents=True, exist_ok=True)

        # Copy exercise WITHOUT test files (anti-cheat).
        test_files: list[Path] = []
        for item in ex_dir.iterdir():
            if item.name == ".meta":
                continue
            is_test = (
                (lang == "go" and item.name.endswith("_test.go"))
                or (lang == "python" and item.name.endswith("_test.py"))
            )
            if is_test:
                test_files.append(item)
                continue
            dest = work_dir / item.name
            if item.is_dir():
                shutil.copytree(item, dest)
            else:
                shutil.copy2(item, dest)

        docs_instr = ex_dir / ".docs" / "instructions.md"
        if docs_instr.is_file():
            instr = docs_instr.read_text(encoding="utf-8")
        else:
            instr = f"Complete the {lang} exercise `{slug}` in /work."
        prompt = f"Implement the required solution in /work following the instructions below. Do not add test files.\n\n{instr}"

        img = go_img if lang == "go" else py_img
        cname = f"bench-aider-{args.harness}-{int(time.time())}"
        try:
            sh([
                "docker", "run", "-d", "--name", cname,
                "-v", f"{agents_dir}:/opt/bench-agents:ro",
                "-v", f"{out_dir}:/brus-out",
                "-v", f"{work_dir}:/work",
                img, "sleep", "900",
            ], timeout=120, check=True)
            metrics, arc, wall, ato = run_harness_in_container(cname, args.harness, "/work", prompt, out_dir, args)

            # Anti-cheat: copy official tests strictly after agent exits.
            for tf in test_files:
                shutil.copy2(tf, work_dir / tf.name)
            if lang == "go":
                ecmd = ["docker", "exec", "-w", "/work", cname, "go", "test", "./..."]
            else:
                ecmd = ["docker", "exec", "-w", "/work", cname, "sh", "-c", "python3 -m pip install -q pytest && pytest -q"]
            eval_rc, eout, eerr, _, eto = sh(ecmd, timeout=180)
            (out_dir / "eval.log").write_text(eout + "\n--- STDERR ---\n" + eerr, encoding="utf-8")
            passed = (eval_rc == 0) and (not eto)
            tasks_out.append({
                "id": task_id,
                "passed": passed,
                "score": 100.0 if passed else 0.0,
                "eval_rc": eval_rc,
                "agent_rc": arc,
                "agent_timeout": ato,
                "wall_s": wall,
                **metrics,
            })
            print(f"[aider-polyglot] {task_id} -> PASS={passed} tot={metrics.get('total_tokens')} wall={wall}s", flush=True)
        finally:
            sh(["docker", "rm", "-f", cname], timeout=30)

    shutil.rmtree(repo_dir, ignore_errors=True)
    return {"tasks": tasks_out, "skipped": skipped}


def main() -> None:
    ap = argparse.ArgumentParser(description="Run public benchmarks for a single harness.")
    ap.add_argument("--harness", required=True, choices=["brus", "pi", "codex", "claude-code"])
    ap.add_argument("--suites", default="terminal-bench-2.1,terminal-bench-science,swebench-verified,aider-polyglot")
    ap.add_argument("--sample-size", type=int, default=5)
    ap.add_argument("--model", required=True)
    ap.add_argument("--openai-base-url", default="https://api.kimi.com/coding/v1")
    ap.add_argument("--anthropic-base-url", default="https://api.kimi.com/coding")
    ap.add_argument("--brus-api", default="chat", choices=["chat", "responses", "anthropic"])
    ap.add_argument("--effort", default="high", choices=["low", "medium", "high"])
    ap.add_argument("--timeout", type=int, default=420)
    ap.add_argument("--agents-dir", default="/tmp/bench-agents")
    ap.add_argument("--out-dir", required=True)
    args = ap.parse_args()

    out_root = Path(args.out_dir)
    out_root.mkdir(parents=True, exist_ok=True)
    agents_dir = Path(args.agents_dir)
    suites_list = [s.strip() for s in args.suites.split(",") if s.strip()]

    protocol = HARNESS_PROTOCOLS[args.harness].format(api=args.brus_api)
    result: dict[str, Any] = {
        "harness": args.harness,
        "model": args.model,
        "effort": args.effort,
        "protocol": protocol,
        "suites": {},
    }

    predictions: list[str] = []
    if "terminal-bench-2.1" in suites_list:
        result["suites"]["terminal-bench-2.1"] = run_harbor_suite(
            "terminal-bench-2.1",
            "https://github.com/harbor-framework/terminal-bench-2-1.git",
            ["tasks"],
            TB2_TASK_LIST,
            args,
            agents_dir,
            out_root,
        )
    if "terminal-bench-2" in suites_list:
        result["suites"]["terminal-bench-2"] = run_harbor_suite(
            "terminal-bench-2",
            "https://github.com/harbor-framework/terminal-bench-2.git",
            ["."],
            TB2_TASK_LIST,
            args,
            agents_dir,
            out_root,
        )
    if "terminal-bench-science" in suites_list:
        result["suites"]["terminal-bench-science"] = run_harbor_suite(
            "terminal-bench-science",
            "https://github.com/harbor-framework/terminal-bench-science.git",
            ["lite", "tasks"],
            None,
            args,
            agents_dir,
            out_root,
        )
    if "swebench-verified" in suites_list:
        sdata, preds = run_swebench(args, agents_dir, out_root)
        result["suites"]["swebench-verified"] = sdata
        predictions.extend(preds)
    if "aider-polyglot" in suites_list:
        result["suites"]["aider-polyglot"] = run_aider_polyglot(args, agents_dir, out_root)

    (out_root / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    if predictions:
        (out_root / "predictions.jsonl").write_text("\n".join(predictions) + "\n", encoding="utf-8")
    print(f"[done] wrote {out_root / 'result.json'}", flush=True)


if __name__ == "__main__":
    main()
