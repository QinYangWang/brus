import json
import sqlite3
import subprocess
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path

BENCH_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(BENCH_DIR))

import run_benchmark as rb


class TestTelemetryAndRewardParsers(unittest.TestCase):
    def test_parse_harbor_reward(self):
        self.assertEqual(rb.parse_harbor_reward("1\n", ""), 1.0)
        self.assertEqual(rb.parse_harbor_reward("0\n", ""), 0.0)
        self.assertAlmostEqual(rb.parse_harbor_reward("", '{"reward": 0.625}'), 0.625)
        self.assertIsNone(rb.parse_harbor_reward("", ""))

    def test_parse_pi_jsonl(self):
        sample = "\n".join([
            json.dumps({"type": "tool_execution_start", "toolName": "bash"}),
            json.dumps({
                "type": "message_end",
                "message": {
                    "role": "assistant",
                    "usage": {"input": 1200, "cacheRead": 200, "output": 150, "totalTokens": 1350},
                },
            }),
            json.dumps({"type": "tool_execution_start", "toolName": "edit"}),
            json.dumps({
                "type": "message_end",
                "message": {
                    "role": "assistant",
                    "usage": {"input": 1800, "cacheRead": 1000, "output": 250, "totalTokens": 2050},
                },
            }),
        ])
        got = rb.parse_pi_jsonl(sample)
        self.assertEqual(got["first_turn_input"], 1200)
        self.assertEqual(got["total_input"], 3000)
        self.assertEqual(got["cached_input"], 1200)
        self.assertEqual(got["output"], 400)
        self.assertEqual(got["total_tokens"], 3400)
        self.assertEqual(got["model_turns"], 2)
        self.assertEqual(got["tool_calls"], 2)

    def test_parse_codex_jsonl(self):
        sample = "\n".join([
            json.dumps({"type": "item.completed", "item": {"type": "command_execution"}}),
            json.dumps({"type": "turn.completed", "usage": {"input_tokens": 2500, "cached_input_tokens": 500, "output_tokens": 120}}),
            json.dumps({"type": "item.completed", "item": {"type": "file_change"}}),
            json.dumps({"type": "turn.completed", "usage": {"input_tokens": 3100, "cached_input_tokens": 2000, "output_tokens": 180}}),
        ])
        got = rb.parse_codex_jsonl(sample)
        self.assertEqual(got["first_turn_input"], 2500)
        self.assertEqual(got["total_input"], 5600)
        self.assertEqual(got["cached_input"], 2500)
        self.assertEqual(got["output"], 300)
        self.assertEqual(got["total_tokens"], 5900)
        self.assertEqual(got["model_turns"], 2)
        self.assertEqual(got["tool_calls"], 2)

    def test_parse_claude_json(self):
        sample = json.dumps({
            "type": "result",
            "num_turns": 6,
            "total_cost_usd": 0.042,
            "usage": {
                "input_tokens": 1000,
                "cache_read_input_tokens": 4000,
                "cache_creation_input_tokens": 500,
                "output_tokens": 600,
            },
        })
        got = rb.parse_claude_json(sample)
        self.assertEqual(got["total_input"], 5500)
        self.assertEqual(got["cached_input"], 4000)
        self.assertEqual(got["output"], 600)
        self.assertEqual(got["total_tokens"], 6100)
        self.assertEqual(got["model_turns"], 6)
        self.assertAlmostEqual(got["cost_usd"], 0.042)

    def test_parse_brus_db(self):
        with tempfile.TemporaryDirectory() as tmp:
            db = Path(tmp) / "brus.db"
            con = sqlite3.connect(str(db))
            con.executescript("""
                CREATE TABLE session(id TEXT PRIMARY KEY);
                CREATE TABLE run(id TEXT PRIMARY KEY, session TEXT);
                CREATE TABLE task(id TEXT PRIMARY KEY, run TEXT, kind TEXT, input TEXT);
                CREATE TABLE accounting(task TEXT PRIMARY KEY, input INTEGER, cached_input INTEGER, output INTEGER);
                CREATE TABLE entry(id INTEGER PRIMARY KEY, session TEXT, kind TEXT, body TEXT);
                INSERT INTO session VALUES('S1');
                INSERT INTO run VALUES('R1', 'S1');
                INSERT INTO task VALUES('M1', 'R1', 'model', '{}');
                INSERT INTO task VALUES('T1', 'R1', 'tool', '{"function":{"name":"bash"}}');
                INSERT INTO task VALUES('M2', 'R1', 'model', '{}');
                INSERT INTO accounting VALUES('M1', 1500, 0, 100);
                INSERT INTO accounting VALUES('M2', 2000, 1200, 200);
                INSERT INTO entry VALUES(1, 'S1', 'compaction', '{"role":"user","content":"<session_state>ok</session_state>"}');
            """)
            con.commit()
            con.close()
            got = rb.parse_brus_db(db)
            self.assertEqual(got["first_turn_input"], 1500)
            self.assertEqual(got["total_input"], 3500)
            self.assertEqual(got["cached_input"], 1200)
            self.assertEqual(got["output"], 300)
            self.assertEqual(got["total_tokens"], 3800)
            self.assertEqual(got["model_turns"], 2)
            self.assertEqual(got["tool_calls"], 1)
            self.assertEqual(got["compaction_count"], 1)
            self.assertGreater(got["compaction_avg_bytes"], 10)

    def test_brus_endpoint(self):
        self.assertEqual(
            rb.brus_endpoint("chat", "https://api.kimi.com/coding/v1", "https://api.kimi.com/coding"),
            "https://api.kimi.com/coding/v1/chat/completions",
        )
        self.assertEqual(
            rb.brus_endpoint("responses", "https://api.kimi.com/coding/v1", "https://api.kimi.com/coding"),
            "https://api.kimi.com/coding/v1/responses",
        )
        self.assertEqual(
            rb.brus_endpoint("anthropic", "https://api.kimi.com/coding/v1", "https://api.kimi.com/coding"),
            "https://api.kimi.com/coding/v1/messages",
        )


class TestRenderReport(unittest.TestCase):
    def test_four_harness_scorecard_matches_reference_style(self):
        with tempfile.TemporaryDirectory() as tmp:
            in_dir = Path(tmp) / "in"
            out_dir = Path(tmp) / "out"
            fixtures = [
                ("brus", 65.0, 50.0, 75.0, 80.0),
                ("pi", 60.0, 40.0, 75.0, 70.0),
                ("codex", 70.0, 45.0, 70.0, 65.0),
                ("claude-code", 68.0, 55.0, 80.0, 75.0),
            ]
            for hid, tb21, tbs, swe, aider in fixtures:
                d = in_dir / hid
                d.mkdir(parents=True)
                payload = {
                    "harness": hid,
                    "model": "moonshotai/kimi-k2.5",
                    "effort": "medium",
                    "protocol": "test",
                    "suites": {
                        "terminal-bench-2.1": {"tasks": [{"id": "t1", "passed": tb21 >= 50, "score": tb21, "total_tokens": 20000, "first_turn_input": 1200, "tool_calls": 5, "model_turns": 4, "wall_s": 15.0}]},
                        "terminal-bench-science": {"tasks": [{"id": "s1", "passed": tbs >= 50, "score": tbs, "total_tokens": 30000, "first_turn_input": 1300, "tool_calls": 6, "model_turns": 5, "wall_s": 20.0}]},
                        "swebench-verified": {"tasks": [{"id": "w1", "passed": swe >= 50, "score": swe, "total_tokens": 80000, "first_turn_input": 1400, "tool_calls": 10, "model_turns": 8, "wall_s": 40.0}]},
                        "aider-polyglot": {"tasks": [{"id": "a1", "passed": aider >= 50, "score": aider, "total_tokens": 15000, "first_turn_input": 1100, "tool_calls": 4, "model_turns": 3, "wall_s": 10.0}]},
                    },
                }
                (d / "result.json").write_text(json.dumps(payload), encoding="utf-8")

            subprocess.run(
                [sys.executable, str(BENCH_DIR / "render_report.py"), "--inputs", str(in_dir), "--out-dir", str(out_dir)],
                capture_output=True, text=True, check=True,
            )

            summary = json.loads((out_dir / "summary.json").read_text(encoding="utf-8"))
            self.assertEqual([c["label"] for c in summary["columns"]], ["Brus", "Pi", "Codex", "Claude Code"])
            self.assertEqual([s["title"] for s in summary["sections"]], ["Coding", "Efficiency"])

            rows = {r["label"]: r for r in summary["sections"][0]["rows"]}
            self.assertEqual(
                list(rows.keys()),
                ["Terminal-Bench 2.1", "Terminal-Bench-Science 0.1", "SWE-bench Verified", "Aider Polyglot"],
            )
            self.assertEqual(rows["Terminal-Bench 2.1"]["winners"], [2])       # Codex 70.0
            self.assertEqual(rows["Terminal-Bench-Science 0.1"]["winners"], [3])  # Claude Code 55.0
            self.assertEqual(rows["SWE-bench Verified"]["winners"], [3])       # Claude Code 80.0
            self.assertEqual(rows["Aider Polyglot"]["winners"], [0])           # Brus 80.0

            # Lower-is-better efficiency rows (all tied across fixtures here)
            eff = {r["label"]: r for r in summary["sections"][1]["rows"]}
            self.assertEqual(eff["Avg Total Tokens / Task ↓"]["direction"], "min")
            self.assertEqual(eff["Avg Total Tokens / Task ↓"]["winners"], [0, 1, 2, 3])
            self.assertIn("First-Turn Input Tokens ↓", eff)
            self.assertIn("Avg Model Turns / Task ↓", eff)
            self.assertIn("Avg Tool Calls / Task ↓", eff)

            svg_text = (out_dir / "benchmark-results.svg").read_text(encoding="utf-8")
            root = ET.fromstring(svg_text)
            self.assertTrue(root.tag.endswith("svg"))
            # No "(After)", no baseline label, no "(%)", no unrunnable placeholders
            for forbidden in ("(After)", "brus-baseline", "(%)", "FrontierSWE", "SWE-sweep", "ProgramBench", "APEX-Agents", "GPQA-Diamond", "HLE-Diamond"):
                self.assertNotIn(forbidden, svg_text)
            for expected in ("Brus", "Pi", "Codex", "Claude Code", "Coding", "Efficiency", "Terminal-Bench 2.1", "SWE-bench Verified", "Avg Total Tokens / Task ↓", "Avg Model Turns / Task ↓", "Avg Tool Calls / Task ↓"):
                self.assertIn(expected, svg_text)

            md_text = (out_dir / "report.md").read_text(encoding="utf-8")
            self.assertIn("Efficiency", md_text)
            self.assertNotIn("Appendix: Efficiency Telemetry", md_text)
            self.assertIn("Appendix: Per-Task Details", md_text)

    def test_workflow_file_clean_and_harness_only(self):
        wf = BENCH_DIR.parent.parent / ".github" / "workflows" / "benchmark.yml"
        text = wf.read_text(encoding="utf-8")
        self.assertIn("workflow_dispatch:", text)
        self.assertIn("secrets.BENCH_API_KEY", text)
        self.assertIn("terminal-bench-2.1", text)
        self.assertIn("terminal-bench-science", text)
        self.assertIn("swebench-verified", text)
        self.assertIn("aider-polyglot", text)
        self.assertIn("k3.2-flash", text)
        self.assertIn("https://api.kimi.com/coding/v1", text)
        self.assertIn("https://api.kimi.com/coding", text)
        self.assertNotIn("baseline_ref", text)
        self.assertNotIn("brus-baseline", text)
        self.assertNotIn("baselines.json", text)


if __name__ == "__main__":
    unittest.main()
