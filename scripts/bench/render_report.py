#!/usr/bin/env python3
"""Render publication-grade multi-harness benchmark scorecards.

Matches the clean minimal benchmark table layout:
  - Columns: distinct harnesses ONLY (Brus, Pi, Codex, Claude Code)
  - Blue rounded border around primary harness column (Brus)
  - Grouped category bands (Coding, Agentic, Reasoning & Knowledge, ...)
  - Clean benchmark row names (no (%) suffixes or internal telemetry rows)
  - Best score per row in bold (blue fill for Brus wins, gray for others)
  - Two-column footer notes (Evaluation settings, Score formatting, Harness notes)

Generates:
  - summary.json            Structured metrics + full efficiency telemetry
  - report.md               Markdown scorecard + Efficiency/Per-Task appendix
  - benchmark-results.svg   Crisp vector scorecard
  - benchmark-results.html  HTML/CSS twin for headless Chromium 2x PNG snapshot
  - benchmark-results.png   Optional 2x PNG screenshot (when --png and Chromium exists)

Zero third-party Python dependencies.
"""

from __future__ import annotations

import argparse
import datetime as dt
import glob
import html
import json
import shutil
import subprocess
import sys
from pathlib import Path
from typing import Any

HARNESS_LABELS = {
    "brus": "Brus",
    "pi": "Pi",
    "codex": "Codex",
    "claude-code": "Claude Code",
}

HARNESS_ORDER = ["brus", "pi", "codex", "claude-code"]

# Canonical display names and ordering for the runnable public coding suites.
SUITE_DISPLAY = {
    "terminal-bench-2.1": ("Coding", "Terminal-Bench 2.1"),
    "terminal-bench-2": ("Coding", "Terminal-Bench 2.0"),
    "terminal-bench-science": ("Coding", "Terminal-Bench-Science 0.1"),
    "swebench-verified": ("Coding", "SWE-bench Verified"),
    "aider-polyglot": ("Coding", "Aider Polyglot"),
}

CODING_SUITE_ORDER = [
    "terminal-bench-2.1",
    "terminal-bench-2",
    "terminal-bench-science",
    "swebench-verified",
    "aider-polyglot",
]


def load_result_files(inputs: list[str]) -> list[dict[str, Any]]:
    paths: list[Path] = []
    for raw in inputs:
        p = Path(raw)
        if p.is_dir():
            paths.extend(sorted(p.rglob("result.json")))
        elif p.is_file():
            paths.append(p)
        else:
            for m in sorted(glob.glob(raw, recursive=True)):
                mp = Path(m)
                if mp.is_file():
                    paths.append(mp)
    seen: set[Path] = set()
    loaded: list[dict[str, Any]] = []
    for p in paths:
        rp = p.resolve()
        if rp in seen:
            continue
        seen.add(rp)
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except Exception as exc:
            print(f"[warn] skipping unreadable {p}: {exc}", file=sys.stderr)
            continue
        if isinstance(data, dict) and data.get("harness"):
            loaded.append(data)
    return loaded


def aggregate_harness(data: dict[str, Any]) -> dict[str, Any]:
    suites_raw = data.get("suites") or {}
    suite_stats: dict[str, dict[str, Any]] = {}
    all_tasks: list[dict[str, Any]] = []
    skipped: list[dict[str, Any]] = []

    for suite_name, sdata in suites_raw.items():
        if not isinstance(sdata, dict):
            continue
        tasks = sdata.get("tasks") or []
        for sk in sdata.get("skipped") or []:
            skipped.append({"suite": suite_name, **sk})
        if not isinstance(tasks, list):
            continue
        scores: list[float] = []
        for t in tasks:
            if t.get("score") is not None:
                scores.append(float(t["score"]))
            else:
                scores.append(100.0 if t.get("passed") else 0.0)
        passed = sum(1 for t in tasks if t.get("passed"))
        total = len(tasks)
        avg_score = round(sum(scores) / len(scores), 1) if scores else None

        suite_stats[suite_name] = {
            "passed": passed,
            "total": total,
            "score": avg_score,
            "tasks": tasks,
        }
        for t in tasks:
            all_tasks.append({"suite": suite_name, **t})

    def avg_key(key: str, *, require_positive: bool = False, ndigits: int = 1) -> float | None:
        vals = []
        for t in all_tasks:
            v = t.get(key)
            if v is None:
                continue
            fv = float(v)
            if require_positive and fv <= 0:
                continue
            vals.append(fv)
        if not vals:
            return None
        return round(sum(vals) / len(vals), ndigits)

    comp_vals = [float(t["compaction_avg_bytes"]) for t in all_tasks if t.get("compaction_count", 0) > 0 and t.get("compaction_avg_bytes")]
    return {
        "harness": data["harness"],
        "label": HARNESS_LABELS.get(data["harness"], data.get("label") or data["harness"]),
        "model": data.get("model") or "",
        "effort": data.get("effort") or "",
        "protocol": data.get("protocol") or "",
        "version": data.get("version") or "",
        "suites": suite_stats,
        "skipped": skipped,
        "telemetry": {
            "avg_total_tokens": avg_key("total_tokens", require_positive=True, ndigits=0),
            "avg_first_turn_input": avg_key("first_turn_input", require_positive=True, ndigits=0),
            "avg_tool_calls": avg_key("tool_calls", ndigits=1),
            "avg_model_turns": avg_key("model_turns", ndigits=1),
            "avg_wall_s": avg_key("wall_s", ndigits=1),
            "avg_compaction_bytes": round(sum(comp_vals) / len(comp_vals), 0) if comp_vals else None,
        },
        "custom_scores": data.get("custom_scores") or {},
    }


def format_value(val: float | int | None, fmt: str = "score") -> str:
    if val is None:
        return "—"
    if fmt == "int":
        return f"{int(round(val)):,}"
    if fmt in ("score", "float1"):
        return f"{val:.1f}"
    return str(val)


def find_winners(values: list[float | None], direction: str = "max") -> set[int]:
    present = [(i, v) for i, v in enumerate(values) if v is not None]
    if not present:
        return set()
    best = max(v for _, v in present) if direction == "max" else min(v for _, v in present)
    return {i for i, v in present if abs(v - best) < 1e-9}


def build_table_model(
    harnesses: list[dict[str, Any]],
    primary_id: str,
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    def sort_key(h: dict[str, Any]) -> tuple[int, int, str]:
        hid = h["harness"]
        if hid == primary_id:
            return (0, 0, hid)
        if hid in HARNESS_ORDER:
            return (1, HARNESS_ORDER.index(hid), hid)
        return (2, 99, hid)

    # Columns are strictly distinct harness names (no sublabels, no commit IDs, no "After").
    columns: list[dict[str, Any]] = []
    for h in sorted(harnesses, key=sort_key):
        columns.append({
            "id": h["harness"],
            "label": h["label"],
            "is_primary": h["harness"] == primary_id,
            "data": h,
        })

    if columns and not any(c["is_primary"] for c in columns):
        columns[0]["is_primary"] = True

    present_suites: list[str] = []
    for sname in CODING_SUITE_ORDER:
        if any(sname in c["data"]["suites"] for c in columns):
            present_suites.append(sname)
    for c in columns:
        for sname in c["data"]["suites"].keys():
            if sname not in present_suites:
                present_suites.append(sname)

    sections_map: dict[str, list[dict[str, Any]]] = {}
    for sname in present_suites:
        cat, label = SUITE_DISPLAY.get(sname, ("Coding", sname))
        vals = [c["data"]["suites"][sname]["score"] if sname in c["data"]["suites"] else None for c in columns]
        sections_map.setdefault(cat, []).append({
            "label": label,
            "values": vals,
            "fmt": "score",
            "direction": "max",
            "winners": sorted(find_winners(vals, "max")),
        })

    sections = [{"title": t, "rows": rows} for t, rows in sections_map.items() if rows]

    # Efficiency section (lower is better)
    eff_specs = [
        ("Avg Total Tokens / Task ↓", "avg_total_tokens", "int"),
        ("First-Turn Input Tokens ↓", "avg_first_turn_input", "int"),
        ("Avg Model Turns / Task ↓", "avg_model_turns", "float1"),
        ("Avg Tool Calls / Task ↓", "avg_tool_calls", "float1"),
        ("Avg Wall Time (s) ↓", "avg_wall_s", "float1"),
        ("Avg Compaction State (B) ↓", "avg_compaction_bytes", "int"),
    ]
    eff_rows: list[dict[str, Any]] = []
    for label, key, fmt in eff_specs:
        vals = [c["data"]["telemetry"].get(key) for c in columns]
        if any(v is not None for v in vals):
            eff_rows.append({
                "label": label,
                "values": vals,
                "fmt": fmt,
                "direction": "min",
                "winners": sorted(find_winners(vals, "min")),
            })
    if eff_rows:
        sections.append({"title": "Efficiency", "rows": eff_rows})

    return columns, sections


def build_footer_notes(
    harnesses: list[dict[str, Any]],
) -> dict[str, list[tuple[str, str]]]:
    models = sorted({h["model"] for h in harnesses if h.get("model")})
    efforts = sorted({h["effort"] for h in harnesses if h.get("effort")})
    date_str = dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%d")

    eval_parts = []
    if models:
        eval_parts.append(f"All harnesses are evaluated on {', '.join(models)}.")
    if efforts:
        eval_parts.append(f"Reasoning effort: {', '.join(efforts)}.")
    eval_parts.append(f"Run date: {date_str}.")

    harness_parts = []
    for h in harnesses:
        desc = h["label"]
        if h.get("protocol"):
            desc += f" ({h['protocol']})"
        harness_parts.append(desc)

    skipped_count = sum(len(h.get("skipped") or []) for h in harnesses)
    if skipped_count:
        caveat_text = f"{skipped_count} task(s) skipped due to container build/pull failures; see report.md appendix."
    else:
        caveat_text = "Official test suites are copied or applied strictly after each harness exits."

    left = [
        ("Evaluation settings", " ".join(eval_parts)),
        (
            "Score formatting",
            "The best value per row is shown in bold (highest for benchmarks, lowest for ↓ efficiency metrics), "
            "including ties. Blue highlights Brus wins. Gray highlights other harnesses' wins.",
        ),
    ]
    right = [
        ("Harness protocols", "; ".join(harness_parts) + "." if harness_parts else "—"),
        ("Suites & scope", caveat_text),
    ]
    return {"left": left, "right": right}


def render_svg(
    title: str,
    columns: list[dict[str, Any]],
    sections: list[dict[str, Any]],
    footer: dict[str, list[tuple[str, str]]],
) -> str:
    n_cols = max(1, len(columns))
    pad_x = 40
    label_w = 310
    col_w = max(135, min(175, int(720 / n_cols)))
    table_w = label_w + n_cols * col_w
    width = table_w + pad_x * 2

    title_y = 54
    header_top = 86
    header_h = 56
    band_h = 34
    row_h = 42

    total_table_h = header_h
    for sec in sections:
        total_table_h += band_h + len(sec["rows"]) * row_h
    table_bottom = header_top + total_table_h

    footer_top = table_bottom + 34
    footer_h = 128
    height = footer_top + footer_h + 24

    font_family = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Inter, Helvetica, Arial, sans-serif"
    esc = html.escape

    parts = [
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="{height}" viewBox="0 0 {width} {height}">',
        f'<rect width="{width}" height="{height}" fill="#FFFFFF"/>',
        f'<text x="{pad_x}" y="{title_y}" font-family="{font_family}" font-size="28" font-weight="700" fill="#111827">{esc(title)}</text>',
        f'<line x1="{pad_x}" y1="{header_top + header_h}" x2="{pad_x + table_w}" y2="{header_top + header_h}" stroke="#E5E7EB" stroke-width="1"/>',
    ]

    # Primary column header tint
    for ci, col in enumerate(columns):
        if col["is_primary"]:
            cx = pad_x + label_w + ci * col_w
            parts.append(f'<rect x="{cx}" y="{header_top}" width="{col_w}" height="{header_h}" rx="10" fill="#F0F7FF"/>')
            parts.append(f'<rect x="{cx}" y="{header_top + header_h - 10}" width="{col_w}" height="10" fill="#F0F7FF"/>')

    # Clean centered harness-only column headers
    parts.append(
        f'<text x="{pad_x}" y="{header_top + header_h / 2 + 5}" font-family="{font_family}" font-size="13" font-weight="700" fill="#111827">Benchmark</text>'
    )
    for ci, col in enumerate(columns):
        cx_center = pad_x + label_w + ci * col_w + col_w / 2
        parts.append(
            f'<text x="{cx_center}" y="{header_top + header_h / 2 + 5}" text-anchor="middle" font-family="{font_family}" font-size="13" font-weight="700" fill="#111827">{esc(col["label"])}</text>'
        )

    y = header_top + header_h
    for sec in sections:
        parts.append(f'<rect x="{pad_x}" y="{y}" width="{table_w}" height="{band_h}" fill="#F3F4F6"/>')
        parts.append(
            f'<text x="{pad_x + 10}" y="{y + band_h / 2 + 4.5}" font-family="{font_family}" font-size="12.5" font-weight="700" fill="#111827">{esc(sec["title"])}</text>'
        )
        y += band_h

        for row in sec["rows"]:
            winners = set(row["winners"])
            for ci, col in enumerate(columns):
                cx = pad_x + label_w + ci * col_w
                if ci in winners:
                    fill = "#E0F0FF" if col["is_primary"] else "#E5E7EB"
                    parts.append(f'<rect x="{cx + 1}" y="{y + 1}" width="{col_w - 2}" height="{row_h - 2}" fill="{fill}"/>')
                elif col["is_primary"]:
                    parts.append(f'<rect x="{cx + 1}" y="{y + 1}" width="{col_w - 2}" height="{row_h - 2}" fill="#F8FBFF"/>')

            parts.append(
                f'<text x="{pad_x + 10}" y="{y + row_h / 2 + 4.5}" font-family="{font_family}" font-size="12.5" font-weight="400" fill="#374151">{esc(row["label"])}</text>'
            )
            for ci, val in enumerate(row["values"]):
                cx_center = pad_x + label_w + ci * col_w + col_w / 2
                txt = format_value(val, row["fmt"])
                is_win = ci in winners
                fw = "700" if is_win else "400"
                fc = "#111827" if is_win else ("#9CA3AF" if val is None else "#374151")
                parts.append(
                    f'<text x="{cx_center}" y="{y + row_h / 2 + 4.5}" text-anchor="middle" font-family="{font_family}" font-size="12.5" font-weight="{fw}" fill="{fc}">{esc(txt)}</text>'
                )
            y += row_h
            parts.append(f'<line x1="{pad_x}" y1="{y}" x2="{pad_x + table_w}" y2="{y}" stroke="#ECEEF2" stroke-width="1"/>')

    # Primary column rounded blue highlight border
    for ci, col in enumerate(columns):
        if col["is_primary"]:
            cx = pad_x + label_w + ci * col_w
            parts.append(
                f'<rect x="{cx}" y="{header_top}" width="{col_w}" height="{total_table_h}" rx="10" fill="none" stroke="#60A5FA" stroke-width="1.8"/>'
            )

    def draw_note_col(x: float, items: list[tuple[str, str]], col_width: int) -> None:
        ny = footer_top
        max_chars = max(36, int(col_width / 6.0))
        for heading, text in items:
            parts.append(
                f'<text x="{x}" y="{ny}" font-family="{font_family}" font-size="11.5" font-weight="700" fill="#111827">{esc(heading)}</text>'
            )
            ny += 16
            line = ""
            lines_out = []
            for w in text.split():
                cand = (line + " " + w).strip()
                if len(cand) > max_chars and line:
                    lines_out.append(line)
                    line = w
                else:
                    line = cand
            if line:
                lines_out.append(line)
            for ln in lines_out[:3]:
                parts.append(
                    f'<text x="{x}" y="{ny}" font-family="{font_family}" font-size="10.5" fill="#6B7280">{esc(ln)}</text>'
                )
                ny += 14
            ny += 12

    note_col_w = int((table_w - 40) / 2)
    draw_note_col(pad_x, footer["left"], note_col_w)
    draw_note_col(pad_x + note_col_w + 40, footer["right"], note_col_w)

    parts.append("</svg>")
    return "\n".join(parts) + "\n"


def render_html(
    title: str,
    columns: list[dict[str, Any]],
    sections: list[dict[str, Any]],
    footer: dict[str, list[tuple[str, str]]],
) -> str:
    esc = html.escape
    n_cols = max(1, len(columns))
    col_w = max(135, min(175, int(720 / n_cols)))
    card_w = 310 + n_cols * col_w + 80

    th_cells = ['<th class="col-name">Benchmark</th>']
    for col in columns:
        cls = "col-val col-primary" if col["is_primary"] else "col-val"
        th_cells.append(f'<th class="{cls}">{esc(col["label"])}</th>')

    body_rows = []
    for si, sec in enumerate(sections):
        body_rows.append(f'<tr class="band"><td colspan="{n_cols + 1}">{esc(sec["title"])}</td></tr>')
        for ri, row in enumerate(sec["rows"]):
            is_last = si == len(sections) - 1 and ri == len(sec["rows"]) - 1
            winners = set(row["winners"])
            tds = [f'<td class="row-label">{esc(row["label"])}</td>']
            for ci, (col, val) in enumerate(zip(columns, row["values"])):
                classes = ["cell-val"]
                if col["is_primary"]:
                    classes.append("col-primary")
                    if is_last:
                        classes.append("col-primary-bottom")
                if ci in winners:
                    classes.append("win-blue" if col["is_primary"] else "win-gray")
                elif val is None:
                    classes.append("missing")
                tds.append(f'<td class="{" ".join(classes)}">{esc(format_value(val, row["fmt"]))}</td>')
            body_rows.append(f"<tr>{''.join(tds)}</tr>")

    def render_notes(items: list[tuple[str, str]]) -> str:
        return "".join(
            f'<div class="note"><div class="note-h">{esc(h)}</div><div class="note-b">{esc(b)}</div></div>'
            for h, b in items
        )

    return f"""<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<title>{esc(title)}</title>
<style>
  * {{ box-sizing: border-box; }}
  body {{
    margin: 0;
    background: #FFFFFF;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, "Helvetica Neue", Arial, sans-serif;
    color: #111827;
  }}
  .card {{
    width: {card_w}px;
    padding: 36px 40px 32px;
    background: #FFFFFF;
  }}
  h1 {{
    margin: 0 0 24px;
    font-size: 28px;
    font-weight: 700;
    letter-spacing: -0.02em;
    color: #111827;
  }}
  table {{
    width: 100%;
    border-collapse: separate;
    border-spacing: 0;
    table-layout: fixed;
  }}
  th.col-name {{
    width: 310px;
    text-align: left;
    font-size: 13px;
    font-weight: 700;
    padding: 16px 10px;
    border-bottom: 1px solid #E5E7EB;
  }}
  th.col-val {{
    width: {col_w}px;
    text-align: center;
    font-size: 13px;
    font-weight: 700;
    padding: 16px 8px;
    border-bottom: 1px solid #E5E7EB;
  }}
  tr.band td {{
    background: #F3F4F6;
    font-size: 12.5px;
    font-weight: 700;
    padding: 9px 10px;
    color: #111827;
    border-bottom: 1px solid #ECEEF2;
  }}
  td.row-label {{
    font-size: 12.5px;
    color: #374151;
    padding: 12px 10px;
    border-bottom: 1px solid #ECEEF2;
  }}
  td.cell-val {{
    text-align: center;
    font-size: 12.5px;
    color: #374151;
    padding: 12px 8px;
    border-bottom: 1px solid #ECEEF2;
    font-variant-numeric: tabular-nums;
  }}
  td.missing {{ color: #9CA3AF; }}
  td.win-blue {{
    background: #E0F0FF !important;
    font-weight: 700;
    color: #111827;
  }}
  td.win-gray {{
    background: #E5E7EB;
    font-weight: 700;
    color: #111827;
  }}
  th.col-primary {{
    background: #F0F7FF;
    border-left: 1.8px solid #60A5FA;
    border-right: 1.8px solid #60A5FA;
    border-top: 1.8px solid #60A5FA;
    border-top-left-radius: 10px;
    border-top-right-radius: 10px;
  }}
  td.col-primary {{
    background: #F8FBFF;
    border-left: 1.8px solid #60A5FA;
    border-right: 1.8px solid #60A5FA;
  }}
  td.col-primary-bottom {{
    border-bottom: 1.8px solid #60A5FA;
    border-bottom-left-radius: 10px;
    border-bottom-right-radius: 10px;
  }}
  .footer {{
    margin-top: 28px;
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 20px 40px;
  }}
  .note {{ margin-bottom: 12px; }}
  .note-h {{
    font-size: 11.5px;
    font-weight: 700;
    color: #111827;
    margin-bottom: 4px;
  }}
  .note-b {{
    font-size: 10.5px;
    line-height: 1.5;
    color: #6B7280;
  }}
</style>
</head>
<body>
  <div class="card" id="card">
    <h1>{esc(title)}</h1>
    <table>
      <thead><tr>{''.join(th_cells)}</tr></thead>
      <tbody>{''.join(body_rows)}</tbody>
    </table>
    <div class="footer">
      <div>{render_notes(footer["left"])}</div>
      <div>{render_notes(footer["right"])}</div>
    </div>
  </div>
</body>
</html>
"""


def render_markdown(
    title: str,
    columns: list[dict[str, Any]],
    sections: list[dict[str, Any]],
    harnesses: list[dict[str, Any]],
    footer: dict[str, list[tuple[str, str]]],
) -> str:
    lines = [f"## {title}", ""]
    header = "| Benchmark | " + " | ".join(c["label"] for c in columns) + " |"
    sep = "|---|" + "|".join("---:" for _ in columns) + "|"
    lines.extend([header, sep])
    for sec in sections:
        lines.append(f"| **{sec['title']}** | " + " | ".join("" for _ in columns) + " |")
        for row in sec["rows"]:
            winners = set(row["winners"])
            cells = []
            for ci, val in enumerate(row["values"]):
                txt = format_value(val, row["fmt"])
                cells.append(f"**{txt}**" if ci in winners else txt)
            lines.append(f"| {row['label']} | " + " | ".join(cells) + " |")

    lines.append("")
    for heading, body in footer["left"] + footer["right"]:
        lines.append(f"- **{heading}**: {body}")

    # Per-task details appendix
    live = [h for h in harnesses if h["suites"]]
    if live:
        lines.extend(["", "### Appendix: Per-Task Details", ""])
        for h in live:
            lines.append(f"#### {h['label']}")
            lines.append("")
            lines.append("| Suite | Task | Score | Total Tokens | Tools | Turns | Wall (s) |")
            lines.append("|---|---|---:|---:|---:|---:|---:|")
            for sname, st in h["suites"].items():
                _, slabel = SUITE_DISPLAY.get(sname, ("Coding", sname))
                for t in st["tasks"]:
                    sc = t.get("score")
                    if sc is None:
                        sc = 100.0 if t.get("passed") else 0.0
                    lines.append(
                        f"| {slabel} | `{t.get('id','')}` | {sc:.1f} | "
                        f"{format_value(t.get('total_tokens'), 'int')} | "
                        f"{format_value(t.get('tool_calls'), 'int')} | "
                        f"{format_value(t.get('model_turns'), 'int')} | "
                        f"{format_value(t.get('wall_s'), 'float1')} |"
                    )
            lines.append("")
    return "\n".join(lines).rstrip() + "\n"


def find_chromium() -> str | None:
    for name in ("google-chrome", "chromium", "chromium-browser"):
        p = shutil.which(name)
        if p:
            return p
    mac_chrome = Path("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
    if mac_chrome.exists():
        return str(mac_chrome)
    return None


def try_render_png(html_path: Path, png_path: Path, width: int = 1200, height: int = 800) -> bool:
    browser = find_chromium()
    if not browser:
        print("[info] no Chromium/Chrome found; skipping PNG snapshot (SVG & HTML generated).", file=sys.stderr)
        return False
    cmd = [
        browser,
        "--headless=new",
        "--disable-gpu",
        "--no-sandbox",
        "--hide-scrollbars",
        "--force-device-scale-factor=2",
        f"--window-size={width},{height}",
        f"--screenshot={png_path.resolve()}",
        html_path.resolve().as_uri(),
    ]
    try:
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=45)
        if proc.returncode == 0 and png_path.exists() and png_path.stat().st_size > 0:
            return True
        print(f"[warn] Chrome screenshot failed rc={proc.returncode}: {proc.stderr[-300:]}", file=sys.stderr)
    except Exception as exc:
        print(f"[warn] Chrome screenshot exception: {exc}", file=sys.stderr)
    return False


def main() -> None:
    ap = argparse.ArgumentParser(description="Render Brus multi-harness benchmark scorecards.")
    ap.add_argument("--inputs", nargs="+", required=True, help="Directories, files, or globs containing result.json")
    ap.add_argument("--out-dir", required=True, help="Output directory")
    ap.add_argument("--title", default="Benchmark results", help="Card title")
    ap.add_argument("--primary", default="brus", help="Primary highlighted harness id")
    ap.add_argument("--png", action="store_true", help="Attempt headless Chromium 2x PNG snapshot")
    args = ap.parse_args()

    out_dir = Path(args.out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)

    raw_results = load_result_files(args.inputs)
    harnesses = [aggregate_harness(r) for r in raw_results]

    if not harnesses:
        raise SystemExit("No benchmark result.json files found.")

    columns, sections = build_table_model(harnesses, args.primary)
    footer = build_footer_notes(harnesses)

    summary = {
        "title": args.title,
        "primary": args.primary,
        "columns": [{"id": c["id"], "label": c["label"], "is_primary": c["is_primary"]} for c in columns],
        "sections": sections,
        "harnesses": harnesses,
        "footer": footer,
    }
    (out_dir / "summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

    md = render_markdown(args.title, columns, sections, harnesses, footer)
    (out_dir / "report.md").write_text(md, encoding="utf-8")

    svg = render_svg(args.title, columns, sections, footer)
    (out_dir / "benchmark-results.svg").write_text(svg, encoding="utf-8")

    html_doc = render_html(args.title, columns, sections, footer)
    html_path = out_dir / "benchmark-results.html"
    html_path.write_text(html_doc, encoding="utf-8")

    n_cols = max(1, len(columns))
    col_w = max(135, min(175, int(720 / n_cols)))
    vp_w = 310 + n_cols * col_w + 80
    n_rows = sum(1 + len(s["rows"]) for s in sections)
    vp_h = 250 + n_rows * 44 + 140
    if args.png:
        try_render_png(html_path, out_dir / "benchmark-results.png", width=vp_w, height=vp_h)

    merged_preds = []
    for raw in args.inputs:
        p = Path(raw)
        pred_files = sorted(p.rglob("predictions.jsonl")) if p.is_dir() else []
        for pf in pred_files:
            content = pf.read_text(encoding="utf-8").strip()
            if content:
                merged_preds.append(content)
    if merged_preds:
        (out_dir / "predictions.jsonl").write_text("\n".join(merged_preds) + "\n", encoding="utf-8")

    print(f"[render] wrote report artifacts to {out_dir}", flush=True)


if __name__ == "__main__":
    main()
