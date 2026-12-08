#!/usr/bin/env python3
"""Bounded, certificate-aware `cx collider` Compute Pilot for Mac mini `hostctl`.

Designed for `hostctl`'s `compute` lane (`singleton: true`, `nice: 15`,
`taskpolicy: "background"`). Keeps 100% of runtime vaults, SQLite ledgers, and
exported `.canvas` / `.html` artifacts outside Git under `--state-dir`, enforces
a hard child-process `--wall-seconds` limit, and strictly verifies host model
policies before executing:
  - `gemini-carbon`: requires `"$HOME/.local/bin/gemini" --model gemini-4-carbon`
    and refuses silent fallback to any other Gemini model.
  - `kimi-k3.1-pro`: requires an explicit `k3.1-pro` entry in `~/.kimi-code/config.toml`
    and refuses silent fallback to `k3`.
  - `demo`: runs the $0 deterministic 2D Higher-Categorical Hyperdata pilot.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time


REPO_ROOT = Path(__file__).resolve().parents[2]


def verify_gemini_carbon_host() -> tuple[bool, str]:
    gemini_bin = Path.home() / ".local" / "bin" / "gemini"
    if not gemini_bin.exists():
        return False, f"BLOCKER: Gemini CLI not found at {gemini_bin}"
    with tempfile.TemporaryDirectory(prefix="cx-gemini-verify-") as td:
        proc = subprocess.run(
            [str(gemini_bin), "--model", "gemini-4-carbon", "--skip-trust", "-p", 'Output ONLY {"ok":true}'],
            cwd=td,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=30,
        )
    combined = (proc.stdout + "\n" + proc.stderr).strip()
    if proc.returncode != 0 or "Please set an Auth method" in combined or "Error authenticating" in combined:
        first_line = combined.splitlines()[0] if combined else f"exit={proc.returncode}"
        return False, f"BLOCKER: gemini-4-carbon authentication unavailable on this host ({first_line})"
    return True, str(gemini_bin)


def verify_kimi_k31_pro_host() -> tuple[bool, str]:
    kimi_bin = Path.home() / ".kimi-code" / "bin" / "kimi"
    if not kimi_bin.exists():
        return False, f"BLOCKER: Kimi binary not found at {kimi_bin}"
    cfg = Path.home() / ".kimi-code" / "config.toml"
    if not cfg.exists():
        return False, "BLOCKER: ~/.kimi-code/config.toml not found on this host"
    txt = cfg.read_text(encoding="utf-8", errors="replace")
    if "k3.1-pro" not in txt:
        return (
            False,
            "BLOCKER: ~/.kimi-code/config.toml does not define verified k3.1-pro on this host; "
            "refusing silent fallback to k3 per Mac mini policy",
        )
    return True, str(kimi_bin)


TOOL_FREE_AGENT_MD = """---
name: cx-collider-tool-free-thinker
description: Tool-free proposal thinker for ContextlessAI Thought Collider
tools: []
subagents: []
---

You are a tool-free mathematical and systems discovery proposer inside ContextlessAI Thought Collider.
Do not attempt to call tools, browse, or access files. Output ONLY a single valid JSON object matching the requested ColliderProposal schema.
"""


def run_tool_free_kimi_k31_pro_stdin() -> int:
    """Strict, tool-free Kimi K3.1 PRO stdin->stdout wrapper following Mac mini policy."""
    ok, info = verify_kimi_k31_pro_host()
    if not ok:
        print(info, file=sys.stderr)
        return 3
    prompt = sys.stdin.read()
    if not prompt or len(prompt.encode("utf-8")) > 64 * 1024:
        print("invalid prompt length", file=sys.stderr)
        return 2

    empty_skills = Path("/private/var/empty") if Path("/private/var/empty").is_dir() else Path(tempfile.gettempdir())
    prev_umask = os.umask(0o077)
    agent_path: Path | None = None
    try:
        with tempfile.NamedTemporaryFile(prefix="cx-kimi-agent-", suffix=".md", delete=False) as fh:
            fh.write(TOOL_FREE_AGENT_MD.encode("utf-8"))
            agent_path = Path(fh.name)
        env = {
            "HOME": str(Path.home()),
            "USER": os.environ.get("USER", ""),
            "LOGNAME": os.environ.get("LOGNAME", ""),
            "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
            "LANG": "en_US.UTF-8",
            "TERM": "dumb",
            "NO_COLOR": "1",
        }
        proc = subprocess.run(
            [
                info,
                "--agent-file", str(agent_path),
                "--skills-dir", str(empty_skills),
                "-m", "kimi-code/k3.1-pro",
                "--output-format", "stream-json",
                "--prompt", prompt,
            ],
            cwd=str(empty_skills),
            env=env,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=180,
            start_new_session=True,
        )
        if proc.returncode != 0:
            print(f"kimi exited {proc.returncode}: {proc.stderr.strip()}", file=sys.stderr)
            return 1

        response: str | None = None
        for idx, raw in enumerate(proc.stdout.splitlines(), 1):
            line = raw.strip()
            if not line:
                continue
            ev = json.loads(line)
            role, etype = ev.get("role"), ev.get("type")
            if role == "meta" and etype in ("system.version", "session.resume_hint"):
                continue
            if role == "assistant" and etype is None and isinstance(ev.get("content"), str):
                response = ev["content"]
                continue
            print(f"disallowed Kimi stream event at line {idx}: role={role!r} type={etype!r}", file=sys.stderr)
            return 1

        if not response:
            print("empty assistant response from Kimi stream", file=sys.stderr)
            return 1
        sys.stdout.write(response)
        sys.stdout.flush()
        return 0
    finally:
        os.umask(prev_umask)
        if agent_path is not None:
            agent_path.unlink(missing_ok=True)


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--cx", type=Path, default=REPO_ROOT / "bin" / "cx")
    ap.add_argument("--mode", choices=("demo", "gemini-carbon", "kimi-k3.1-pro", "endpoint"), default="demo")
    ap.add_argument("--endpoint", default="http://127.0.0.1:11434/v1")
    ap.add_argument("--model", default="qwen3:8b")
    ap.add_argument("--state-dir", type=Path, default=None, help="External runtime state dir (outside Git)")
    ap.add_argument("--wall-seconds", type=int, default=900, help="Hard wall-clock budget in seconds")
    ap.add_argument("--max-steps", type=int, default=12, help="Bounded thinking step cap")
    ap.add_argument("--max-tokens", type=int, default=40000, help="Bounded total token cap")
    ap.add_argument("--kimi-thinker-stdin", action="store_true", help="Internal tool-free Kimi K3.1 PRO stdin->stdout wrapper")
    args = ap.parse_args()

    if args.kimi_thinker_stdin:
        return run_tool_free_kimi_k31_pro_stdin()

    t0 = time.monotonic()
    if not args.cx.exists():
        print(f"error: cx binary not found at {args.cx}; build with `go build -o ./bin/cx ./cmd/cx`", file=sys.stderr)
        return 2

    tmp_ctx = tempfile.TemporaryDirectory(prefix="cx-macmini-pilot-") if args.state_dir is None else None
    state_dir = args.state_dir.resolve() if args.state_dir is not None else Path(tmp_ctx.name)  # type: ignore[union-attr]
    state_dir.mkdir(parents=True, exist_ok=True)

    try:
        if args.mode == "demo":
            proc = subprocess.run(
                [str(args.cx), "-q", "collider", "demo", "-out", str(state_dir), "-json"],
                stdin=subprocess.DEVNULL,
                capture_output=True,
                text=True,
                timeout=args.wall_seconds,
                check=True,
            )
            payload = json.loads(proc.stdout)
            st = payload["run_report"]["status"]
            cert = {
                "host": os.uname().nodename,
                "arch": os.uname().machine,
                "mode": "demo",
                "wall_ms": round((time.monotonic() - t0) * 1000, 1),
                "steps_executed": payload["run_report"]["steps_executed"],
                "counts_by_status": st["counts_by_status"],
                "cells_0": len(st["hyper_shapes"].get("cells_0") or []),
                "cells_1": len(st["hyper_shapes"].get("cells_1") or []),
                "cells_2": len(st["hyper_shapes"].get("cells_2") or []),
                "sheaf_covers": len(st["hyper_shapes"].get("sheaf_covers") or []),
                "collisions": len(st.get("collisions") or []),
                "canvas_path": payload.get("canvas_path", ""),
                "html_path": payload.get("html_path", ""),
            }
            (state_dir / "pilot_certificate.json").write_text(json.dumps(cert, indent=2) + "\n", encoding="utf-8")
            print(json.dumps(cert, indent=2))
            return 0

        thinker_flags: list[str] = []
        if args.mode == "gemini-carbon":
            ok, info = verify_gemini_carbon_host()
            if not ok:
                print(info, file=sys.stderr)
                return 3
            thinker_flags = ["-profile", "gemini/gemini-4-carbon"]
        elif args.mode == "kimi-k3.1-pro":
            ok, info = verify_kimi_k31_pro_host()
            if not ok:
                print(info, file=sys.stderr)
                return 3
            thinker_cmd = f"{sys.executable} {Path(__file__).resolve()} --kimi-thinker-stdin"
            thinker_flags = ["-cmd-thinker", thinker_cmd]
        else:
            thinker_flags = ["-endpoint", args.endpoint, "-model", args.model]

        # Seed two complementary problems into external state_dir (never inside Git repo).
        for title, prio, goal in (
            (
                "Simplicial Cayley Stability",
                "1.3",
                "Verify 1-cells SkewHermitianGen -> ImaginarySpectrum -> UnitCircleCayley and test 2-horn composition.",
            ),
            (
                "Sheaf Huber C1 Gluing",
                "1.1",
                "Decompose Huber loss into quadratic core [-1,1] and affine tails |x|>=1 and verify C^1 overlap gluing at |x|=1.",
            ),
        ):
            subprocess.run(
                [str(args.cx), "-q", "collider", "seed", "pilot", "-root", str(state_dir), "-title", title, "-priority", prio, goal],
                stdin=subprocess.DEVNULL,
                check=True,
                timeout=30,
            )

        rem = max(30, int(args.wall_seconds - (time.monotonic() - t0)))
        canvas_path = state_dir / "pilot.canvas"
        html_path = state_dir / "pilot.html"
        run_proc = subprocess.run(
            [
                str(args.cx), "-q", "collider", "run", "pilot",
                "-root", str(state_dir),
                *thinker_flags,
                "-max-steps", str(args.max_steps),
                "-max-tokens", str(args.max_tokens),
                "-patience", "4",
                "-canvas", str(canvas_path),
                "-html", str(html_path),
                "-json",
                "-yes",
            ],
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=rem,
            check=True,
        )
        rep = json.loads(run_proc.stdout)
        cert = {
            "host": os.uname().nodename,
            "arch": os.uname().machine,
            "mode": args.mode,
            "wall_ms": round((time.monotonic() - t0) * 1000, 1),
            "steps_executed": rep["steps_executed"],
            "stop_reason": rep["stop_reason"],
            "counts_by_status": rep["status"]["counts_by_status"],
            "cells_1": len(rep["status"]["hyper_shapes"].get("cells_1") or []),
            "cells_2": len(rep["status"]["hyper_shapes"].get("cells_2") or []),
            "sheaf_covers": len(rep["status"]["hyper_shapes"].get("sheaf_covers") or []),
        }
        (state_dir / "pilot_certificate.json").write_text(json.dumps(cert, indent=2) + "\n", encoding="utf-8")
        print(json.dumps(cert, indent=2))
        return 0
    finally:
        if tmp_ctx is not None:
            tmp_ctx.cleanup()


if __name__ == "__main__":
    raise SystemExit(main())
