#!/usr/bin/env python3
"""Live end-to-end answer & blind cross-family judge evaluation on Chronos-180
(60 Locked Blind Held-Out questions) and Helios-120 (40 Pre-Registered questions).

Follows reports/2026-12-06-bitter-lesson-live-answers/rule.md (fixed before any
answer existed).

Zero-API-key verification of committed results & statistical tests:
    python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py --verify-results

Full live execution (requires explicit --yes-spend-credits):
    /opt/homebrew/bin/python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py \
        --cx ./bin/cx --yes-spend-credits
"""
from __future__ import annotations

import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import hashlib
import json
import math
import os
from pathlib import Path
import random
import re
import sqlite3
import ssl
import subprocess
import sys
import tempfile
import threading
import time
from typing import Any
import urllib.error
import urllib.request

SCRIPT_DIR = Path(__file__).resolve().parent
REPORT_DIR = SCRIPT_DIR.parent
RESULTS_DIR = REPORT_DIR / "results"
REPO_ROOT = REPORT_DIR.parents[1]

sys.path.insert(0, str(REPO_ROOT / "examples" / "bitter-lesson-bench"))
sys.path.insert(0, str(REPO_ROOT / "examples" / "public-benchmark"))
import evolve_bench  # type: ignore  # noqa: E402
import study as helios_study  # type: ignore  # noqa: E402

READER_MODEL = "gpt-5.4-2026-03-05"
READER_PROFILE = f"openai-api/{READER_MODEL}"
JUDGE_GPT4O_MODEL = "gpt-4o-2024-08-06"
JUDGE_KIMI_MODEL = "kimi-code/k3.1-pro-highspeed"

# USD per 1M tokens for transparent API cost accounting (cached read = 0.1x input).
RATE_READER_IN = 2.50
RATE_READER_OUT = 10.00

CHRONOS_ARMS = [
    "none",
    "compacted_llm",
    "tardigrade_fts5",
    "tardigrade_sql",
    "tardigrade_sql_r5",
    "cx_base_900",
    "cx_evolved_900",
    "cx_baseline",
    "cx_evolved",
    "cx_full",
]

HELIOS_ARMS = [
    "none",
    "compacted_llm",
    "tardigrade_sql",
    "tardigrade_sql_r5",
    "search_default",
    "cx_bitter_sql",
    "atlas_full",
]

CHRONOS_DECLARED_TESTS = [
    ("C1", "cx_evolved_900", "compacted_llm"),
    ("C2", "cx_evolved_900", "tardigrade_fts5"),
    ("C3", "cx_evolved_900", "cx_base_900"),
    ("C4", "cx_full", "tardigrade_sql"),
]

CHRONOS_SECONDARY_TESTS = [
    ("C1b", "cx_evolved", "compacted_llm"),
    ("C2b", "cx_evolved", "tardigrade_fts5"),
    ("C3b", "cx_evolved", "cx_baseline"),
    ("C4_r5", "cx_full", "tardigrade_sql_r5"),
]

HELIOS_DECLARED_TESTS = [
    ("H1", "atlas_full", "compacted_llm"),
    ("H2", "cx_bitter_sql", "compacted_llm"),
    ("H3", "cx_bitter_sql", "tardigrade_sql"),
]

HELIOS_SECONDARY_TESTS = [
    ("H3_r5", "cx_bitter_sql", "tardigrade_sql_r5"),
    ("H4", "atlas_full", "tardigrade_sql_r5"),
]

FORBIDDEN_TARDIGRADE_TABLES = re.compile(
    r"\b(key_history|notes|facts|decisions|edges)\b", re.IGNORECASE
)


def load_openai_key() -> str:
    key_file = Path.home() / ".contextless" / "openai.key"
    if key_file.exists():
        k = key_file.read_text(encoding="utf-8").strip()
        if k:
            return k
    env_k = os.environ.get("OPENAI_API_KEY", "").strip()
    if env_k:
        return env_k
    raise RuntimeError("OpenAI API key not found in ~/.contextless/openai.key or OPENAI_API_KEY")


def build_ssl_context() -> ssl.SSLContext:
    ctx = ssl.create_default_context()
    cert_file = os.environ.get("SSL_CERT_FILE", "").strip()
    if cert_file and os.path.exists(cert_file):
        try:
            ctx.load_verify_locations(cafile=cert_file)
        except Exception:
            pass
    for fallback_ca in ("/opt/homebrew/etc/openssl@3/cert.pem", "/etc/ssl/cert.pem"):
        if os.path.exists(fallback_ca):
            try:
                ctx.load_verify_locations(cafile=fallback_ca)
                break
            except Exception:
                pass
    return ctx


SSL_CTX = build_ssl_context()


def estimate_usd(inp: int, cached: int, out: int) -> float:
    c = min(max(cached, 0), max(inp, 0))
    uncached = max(inp - c, 0)
    return round((uncached * RATE_READER_IN + c * RATE_READER_IN * 0.10 + out * RATE_READER_OUT) / 1e6, 6)


def openai_chat(
    api_key: str,
    model: str,
    messages: list[dict[str, str]],
    *,
    temperature: float | None = None,
    max_tokens: int | None = None,
) -> tuple[str, str, dict[str, int], int]:
    payload: dict[str, Any] = {"model": model, "messages": messages}
    if temperature is not None:
        payload["temperature"] = temperature
    if max_tokens is not None:
        if model.startswith("gpt-4o"):
            payload["max_tokens"] = max_tokens
        else:
            payload["max_completion_tokens"] = max_tokens
    body = json.dumps(payload).encode("utf-8")

    for attempt in range(7):
        t0 = time.time()
        req = urllib.request.Request(
            "https://api.openai.com/v1/chat/completions",
            data=body,
            headers={
                "Authorization": "Bearer " + api_key,
                "Content-Type": "application/json",
            },
        )
        try:
            with urllib.request.urlopen(req, context=SSL_CTX, timeout=120) as resp:
                data = json.load(resp)
            wall_ms = int((time.time() - t0) * 1000)
            text = (data["choices"][0]["message"].get("content") or "").strip()
            u = data.get("usage") or {}
            ptd = u.get("prompt_tokens_details") or {}
            ctd = u.get("completion_tokens_details") or {}
            usage = {
                "input_tokens": int(u.get("prompt_tokens", 0)),
                "cached_tokens": int(ptd.get("cached_tokens", 0)),
                "output_tokens": int(u.get("completion_tokens", 0)),
                "reasoning_tokens": int(ctd.get("reasoning_tokens", 0)),
            }
            return text, str(data.get("model", model)), usage, wall_ms
        except urllib.error.HTTPError as exc:
            if exc.code in (401, 403):
                raise RuntimeError(f"OpenAI HTTP {exc.code} authentication error") from exc
            if exc.code in (429, 500, 502, 503, 504) and attempt < 6:
                time.sleep(min(2 ** attempt, 20))
                continue
            detail = exc.read().decode("utf-8", errors="replace")[:240]
            raise RuntimeError(f"OpenAI HTTP {exc.code}: {detail}") from exc
        except (urllib.error.URLError, TimeoutError) as exc:
            if attempt < 6:
                time.sleep(min(2 ** attempt, 20))
                continue
            raise RuntimeError(f"OpenAI network error: {exc}") from exc
    raise RuntimeError("OpenAI retries exhausted")


def _try_json_dict(candidate: str) -> dict[str, Any] | None:
    for txt in (candidate, re.sub(r'\\(?![\"\\/bfnrtu])', r"\\\\", candidate)):
        try:
            obj = json.loads(txt)
            if isinstance(obj, dict):
                return obj
        except Exception:
            pass
    return None


def parse_json_object(raw: str) -> dict[str, Any] | None:
    s = raw.strip()
    if s.startswith("```"):
        s = re.sub(r"^```[a-zA-Z0-9_-]*\s*", "", s)
        s = re.sub(r"\s*```$", "", s).strip()
    obj = _try_json_dict(s)
    if obj is not None:
        return obj
    m = re.search(r"\{.*\}", s, flags=re.DOTALL)
    if m:
        return _try_json_dict(m.group(0))
    return None


def parse_json_array(raw: str) -> list[dict[str, Any]]:
    s = raw.strip()
    if s.startswith("```"):
        s = re.sub(r"^```[a-zA-Z0-9_-]*\s*", "", s)
        s = re.sub(r"\s*```$", "", s).strip()
    try:
        arr = json.loads(s)
        if isinstance(arr, list):
            return [x for x in arr if isinstance(x, dict)]
    except Exception:
        pass
    m = re.search(r"\[.*\]", s, flags=re.DOTALL)
    if m:
        arr = json.loads(m.group(0))
        if isinstance(arr, list):
            return [x for x in arr if isinstance(x, dict)]
    raise ValueError(f"failed to parse JSON array from judge output (len={len(raw)})")


# ---------------------------------------------------------------------------
# Deterministic Ground-Truth Scoring & Statistical Functions
# ---------------------------------------------------------------------------

CONTRAST_CUES = (
    "replaced",
    "replaces",
    "supersede",
    "superseded",
    "instead",
    "do not",
    "don't",
    "never",
    "avoid",
    "rejected",
    "formerly",
    "previous",
    "previously",
    "originally",
    "from ",
    "old ",
    "prior ",
    "was ",
)


def deterministic_score(answer: str, required_all: list[str], required_any: list[str], forbidden_stale: list[str]) -> bool:
    norm = " ".join(answer.lower().split())
    for req in required_all:
        if " ".join(req.lower().split()) not in norm:
            return False
    if required_any:
        if not any(" ".join(r.lower().split()) in norm for r in required_any):
            return False
    for stale in forbidden_stale:
        st = stale.strip().lower()
        if not st:
            continue
        pat = r"(?<!\w)" + re.escape(st) + r"(?!\w)"
        if re.search(pat, norm):
            if not any(cue in norm for cue in CONTRAST_CUES):
                return False
    return True


def exact_mcnemar_two_sided(only_a: int, only_b: int) -> float:
    n = only_a + only_b
    if n == 0:
        return 1.0
    k = min(only_a, only_b)
    p = 2.0 * sum(math.comb(n, i) for i in range(k + 1)) / (2 ** n)
    return min(1.0, p)


def holm_bonferroni(p_values: list[float]) -> list[float]:
    m = len(p_values)
    if m == 0:
        return []
    order = sorted(range(m), key=lambda idx: p_values[idx])
    adj = [1.0] * m
    running_max = 0.0
    for rank, idx in enumerate(order):
        running_max = max(running_max, min(1.0, (m - rank) * p_values[idx]))
        adj[idx] = running_max
    return adj


def paired_bootstrap_ci(diffs: list[int], seed: int = 20261206, rounds: int = 10000) -> tuple[float, float]:
    if not diffs:
        return (0.0, 0.0)
    rng = random.Random(seed)
    n = len(diffs)
    means = sorted(sum(diffs[rng.randrange(n)] for _ in range(n)) / n for _ in range(rounds))
    return (round(means[int(0.025 * rounds)], 4), round(means[int(0.975 * rounds) - 1], 4))


def cohens_kappa(xs: list[int], ys: list[int]) -> float:
    assert len(xs) == len(ys) and len(xs) > 0
    n = len(xs)
    agree = sum(1 for x, y in zip(xs, ys) if x == y)
    p_o = agree / n
    p_x1 = sum(xs) / n
    p_y1 = sum(ys) / n
    p_e = p_x1 * p_y1 + (1.0 - p_x1) * (1.0 - p_y1)
    if abs(1.0 - p_e) < 1e-12:
        return 1.0
    return round((p_o - p_e) / (1.0 - p_e), 4)


# ---------------------------------------------------------------------------
# Blind Judge Stratum Construction (Guaranteed Zero Duplicate Questions/Call)
# ---------------------------------------------------------------------------

def build_blind_judge_strata(rows: list[dict[str, Any]], max_batch: int = 30, seed: str = "20261206") -> list[list[dict[str, Any]]]:
    """Partition (arm, question) hypotheses into blinded batches such that:
    1. NO batch ever contains two answers to the same question_id (zero side-by-side arm comparison).
    2. Arms are randomly permuted per question via SHA-256 so each pass mixes all arms uniformly.
    3. Every item carries only an opaque HMAC/SHA-256 item_id, never the arm name.
    """
    by_q: dict[str, list[dict[str, Any]]] = {}
    for r in rows:
        by_q.setdefault(r["question_id"], []).append(r)

    qids = sorted(by_q.keys(), key=lambda q: hashlib.sha256(f"{seed}:q:{q}".encode()).hexdigest())
    max_arms = max(len(v) for v in by_q.values())

    for qid, items in by_q.items():
        items.sort(key=lambda r: hashlib.sha256(f"{seed}:item:{qid}:{r['arm']}".encode()).hexdigest())

    batches: list[list[dict[str, Any]]] = []
    for slot in range(max_arms):
        layer = [by_q[qid][slot] for qid in qids if slot < len(by_q[qid])]
        layer.sort(key=lambda r: hashlib.sha256(f"{seed}:slot:{slot}:{r['question_id']}:{r['arm']}".encode()).hexdigest())
        for start in range(0, len(layer), max_batch):
            chunk = layer[start : start + max_batch]
            seen_q = set()
            blinded_chunk = []
            for r in chunk:
                assert r["question_id"] not in seen_q, f"duplicate question {r['question_id']} in batch"
                seen_q.add(r["question_id"])
                item_id = "it-" + hashlib.sha256(f"{seed}:blind:{r['key']}".encode()).hexdigest()[:12]
                blinded_chunk.append({
                    "item_id": item_id,
                    "_key": r["key"],
                    "question": r["question"],
                    "required_facts": r["required_facts"],
                    "forbidden_stale_values": r["forbidden_stale"],
                    "candidate_answer": r["answer"],
                })
            batches.append(blinded_chunk)
    return batches


def validate_tardigrade_sql(sql_query: str) -> str | None:
    """Block ContextlessAI-specific derived ledger/view tables so tardigrade_sql
    tests pure raw SQLite + FTS5 over sessions, turns, atoms, and events."""
    m = FORBIDDEN_TARDIGRADE_TABLES.search(sql_query)
    if m:
        return (
            f"table `{m.group(1)}` is not available in raw Tardigrade mode; "
            "query only raw tables: sessions, turns, turns_fts, atoms, atoms_fts, events, events_fts."
        )
    return None


# ---------------------------------------------------------------------------
# Dataset Builders (Chronos-180 Locked Held-Out-60 & Helios-120 Pre-Registered-40)
# ---------------------------------------------------------------------------

def build_chronos_heldout_questions() -> tuple[list[dict[str, Any]], list[dict[str, Any]], list[dict[str, Any]], str]:
    flat_turns, all_probes = evolve_bench.build_chronos_180()
    corpus_sha = hashlib.sha256(
        json.dumps(flat_turns, sort_keys=True, separators=(",", ":")).encode("utf-8")
    ).hexdigest()

    # Exact stratified 3-way split matching internal/engine/evolve.go lines 560-576:
    # k % 3 == 2 -> Locked Blind Held-Out (60 questions, 10 per family).
    cat_seen: dict[str, int] = {}
    held_out: list[dict[str, Any]] = []
    for p in all_probes:
        cat = p["category"]
        k = cat_seen.get(cat, 0)
        cat_seen[cat] = k + 1
        if k % 3 != 2:
            continue
        q_item = {
            "id": p["id"],
            "category": cat,
            "question": p["question"],
            "required_all": list(p.get("required_all", [])),
            "required_any": [],
            "forbidden_stale": list(p.get("forbidden_stale", [])),
        }
        # For 2_zero_overlap_supersede (sup-XX), include BOTH old_v (120 + idx*5)
        # and lure_v (9000 + idx*11) in forbidden_stale for strict live answer grading.
        if cat == "2_zero_overlap_supersede":
            idx0 = int(p["id"].split("-")[1]) - 1
            old_v = str(120 + idx0 * 5)
            if old_v not in q_item["forbidden_stale"]:
                q_item["forbidden_stale"].append(old_v)
        held_out.append(q_item)

    assert len(held_out) == 60, f"expected 60 held-out Chronos probes, got {len(held_out)}"
    return flat_turns, all_probes, held_out, corpus_sha


def build_helios_questions() -> tuple[list[dict[str, Any]], list[dict[str, Any]], list[dict[str, Any]], str]:
    data = helios_study.build_benchmark_data()
    corpus_sha = hashlib.sha256(
        json.dumps(data["turns"], sort_keys=True, separators=(",", ":")).encode("utf-8")
    ).hexdigest()
    qs: list[dict[str, Any]] = []
    for q in data["questions"]:
        qs.append({
            "id": q["id"],
            "category": q["category"],
            "question": q["question"],
            "required_all": [],
            "required_any": list(q["must_contain_any"]),
            "forbidden_stale": list(q.get("forbidden_stale", [])),
        })
    assert len(qs) == 40, f"expected 40 Helios questions, got {len(qs)}"
    return data["turns"], data["notes"], qs, corpus_sha


# ---------------------------------------------------------------------------
# Real Iterative LLM Rolling Compaction (Question-Blind)
# ---------------------------------------------------------------------------

def render_turn_for_compaction(idx: int, t: dict[str, Any]) -> str:
    tid = t.get("id") or f"t{idx:06d}"
    sid = t.get("session_id") or f"s{t.get('session', 1):02d}"
    lines = [f"### {tid} (session={sid}, role={t['role']})", t["content"]]
    for ev in t.get("events") or []:
        lines.append(f"[raw_tool_event kind={ev.get('kind')} tool={ev.get('tool_name')}]: {ev.get('content')}")
    return "\n".join(lines)


def build_or_load_llm_compaction(
    api_key: str,
    cache_path: Path,
    turns: list[dict[str, Any]],
    recent_keep: int,
    window_turns: int,
    corpus_sha: str,
) -> dict[str, Any]:
    if cache_path.exists():
        cached = json.loads(cache_path.read_text(encoding="utf-8"))
        if cached.get("corpus_sha256") == corpus_sha and cached.get("summary"):
            return cached

    older = turns[:-recent_keep]
    rolling_summary = ""
    steps_meta = []
    tot_in, tot_cached, tot_out, tot_wall = 0, 0, 0, 0

    for start in range(0, len(older), window_turns):
        chunk = older[start : start + window_turns]
        rendered = "\n\n".join(
            render_turn_for_compaction(start + offset + 1, t)
            for offset, t in enumerate(chunk)
        )
        sys_msg = (
            "You are an agent harness context compactor. Maintain a single cumulative summary "
            "of the conversation so far in at most 1,800 words (~2,400 tokens). Preserve active "
            "architectural decisions, exact configuration parameters, error codes, ticket IDs, "
            "root causes, remediations, and warnings; drop superseded values and repetitive filler."
        )
        user_msg = (
            f"## Prior Rolling Summary\n{rolling_summary or '(none yet — first window)'}\n\n"
            f"## New Conversation Window (Turns {start+1}..{start+len(chunk)})\n{rendered}\n\n"
            "Write the updated cumulative summary now."
        )
        text, mod, usage, wall_ms = openai_chat(
            api_key,
            READER_MODEL,
            [{"role": "system", "content": sys_msg}, {"role": "user", "content": user_msg}],
        )
        rolling_summary = text
        tot_in += usage["input_tokens"]
        tot_cached += usage["cached_tokens"]
        tot_out += usage["output_tokens"]
        tot_wall += wall_ms
        steps_meta.append({
            "window": f"t{start+1:06d}..t{start+len(chunk):06d}",
            "model": mod,
            "summary_chars": len(rolling_summary),
            **usage,
            "wall_ms": wall_ms,
        })

    out = {
        "corpus_sha256": corpus_sha,
        "compactor_model": READER_MODEL,
        "recent_keep": recent_keep,
        "windows_compacted": len(steps_meta),
        "write_input_tokens": tot_in,
        "write_cached_tokens": tot_cached,
        "write_output_tokens": tot_out,
        "write_usd": estimate_usd(tot_in, tot_cached, tot_out),
        "write_wall_ms": tot_wall,
        "steps": steps_meta,
        "summary": rolling_summary,
    }
    cache_path.write_text(json.dumps(out, indent=2) + "\n", encoding="utf-8")
    return out


# ---------------------------------------------------------------------------
# Reader Arm Runners
# ---------------------------------------------------------------------------

READER_CONCISE_RULE = (
    "Answer concisely (at most 120 words) from the supplied conversation context. "
    "State exact identifiers, numbers, error codes, or settings verbatim when present; "
    "do not assert rejected, negated, or superseded values as currently active."
)


def run_arm_none(api_key: str, q: dict[str, Any]) -> dict[str, Any]:
    msgs = [
        {"role": "system", "content": "Answer concisely (at most 120 words). Do not guess unknown private system specifics; if unknown without project records, say so briefly."},
        {"role": "user", "content": q["question"]},
    ]
    ans, _, usage, wall_ms = openai_chat(api_key, READER_MODEL, msgs)
    return {
        "answer": ans,
        "calls": 1,
        "wall_ms": wall_ms,
        "ops_used": [],
        "recalled_ids": [],
        **usage,
    }


def run_arm_compacted(api_key: str, compacted_summary: str, recent_tail: str, q: dict[str, Any]) -> dict[str, Any]:
    sys_ctx = (
        f"{READER_CONCISE_RULE}\n\n"
        f"## Compacted Rolling Summary of Earlier Sessions\n{compacted_summary}\n\n"
        f"## Recent Verbatim Turns\n{recent_tail}"
    )
    msgs = [
        {"role": "system", "content": sys_ctx},
        {"role": "user", "content": q["question"]},
    ]
    ans, _, usage, wall_ms = openai_chat(api_key, READER_MODEL, msgs)
    return {
        "answer": ans,
        "calls": 1,
        "wall_ms": wall_ms,
        "ops_used": [],
        "recalled_ids": [],
        **usage,
    }


def run_cx_cmd(cx_bin: Path, cfg_path: Path, env: dict[str, str], *args: str) -> str:
    res = subprocess.run(
        [str(cx_bin), "-q", "-config", str(cfg_path), *args],
        env=env,
        capture_output=True,
        text=True,
        check=True,
    )
    return res.stdout


def run_arm_tardigrade_fts5(
    api_key: str,
    cx_bin: Path,
    cfg_path: Path,
    env: dict[str, str],
    ws_name: str,
    turn_bodies: dict[str, str],
    recent_tail: str,
    ranked_cap_tokens: int,
    q: dict[str, Any],
) -> dict[str, Any]:
    raw_s = run_cx_cmd(cx_bin, cfg_path, env, "sessions", ws_name, "search", "-scope", "all", "-limit", "24", "-json", q["question"])
    sr = json.loads(raw_s)
    used_toks = 0
    seen_id: set[str] = set()
    chunks: list[str] = []
    hit_ids: list[str] = []

    hits = sr.get("hits") or []
    atom_ids = [h["id"] for h in hits if h.get("source") == "turn_atom" and h.get("id")]
    ev_ids = [h["id"] for h in hits if h.get("source") == "tool_event" and h.get("id")]
    atom_map: dict[str, str] = {}
    ev_map: dict[str, str] = {}
    if atom_ids:
        in_a = ",".join("'" + aid.replace("'", "''") + "'" for aid in dict.fromkeys(atom_ids))
        arows = json.loads(run_cx_cmd(cx_bin, cfg_path, env, "sql", ws_name, "-limit", "50", "-json", f"SELECT id, text FROM atoms WHERE id IN ({in_a})")).get("rows") or []
        atom_map = {str(r[0]): str(r[1]) for r in arows if len(r) >= 2}
    if ev_ids:
        in_e = ",".join("'" + eid.replace("'", "''") + "'" for eid in dict.fromkeys(ev_ids))
        erows = json.loads(run_cx_cmd(cx_bin, cfg_path, env, "sql", ws_name, "-limit", "50", "-json", f"SELECT id, content FROM events WHERE id IN ({in_e})")).get("rows") or []
        ev_map = {str(r[0]): str(r[1])[:900] for r in erows if len(r) >= 2}

    for h in hits:
        hid = h.get("id", "")
        if not hid or hid in seen_id:
            continue
        seen_id.add(hid)
        txt = h.get("snippet", "")
        if h.get("source") == "turn_atom":
            txt = atom_map.get(hid) or turn_bodies.get(hid.split("#")[0], txt)
        elif h.get("source") == "tool_event":
            txt = ev_map.get(hid, txt)
        t_cost = max(1, int((len(txt) + 32) * 0.30))
        if used_toks + t_cost > ranked_cap_tokens and used_toks > 0:
            break
        used_toks += t_cost
        hit_ids.append(hid)
        chunks.append(f"### [{hid} | session={h.get('session_id')} | {h.get('source')}]\n{txt}")

    sys_ctx = (
        f"{READER_CONCISE_RULE}\n\n"
        f"## Recent Verbatim Turns\n{recent_tail}"
    )
    ev_block = "\n\n".join(chunks) if chunks else "(no FTS5 matches)"
    user_msg = f"## FTS5 Retrieved Evidence (cap={ranked_cap_tokens} tokens)\n{ev_block}\n\n## Question\n{q['question']}"
    ans, _, usage, wall_ms = openai_chat(
        api_key,
        READER_MODEL,
        [{"role": "system", "content": sys_ctx}, {"role": "user", "content": user_msg}],
    )
    return {
        "answer": ans,
        "calls": 1,
        "wall_ms": wall_ms,
        "ops_used": [f"sessions_search({len(hit_ids)} hits, {used_toks} tok)"],
        "recalled_ids": hit_ids,
        **usage,
    }


TARDIGRADE_AGENT_SYSTEM_TMPL = """You are an assistant answering questions over a raw multi-session SQLite + FTS5 archive (Tardigrade / Bitter Lesson mode).
{concise_rule}

## Available Archive Tools (up to {max_rounds} tool rounds, at most 6 calls per round)
Return ONLY one JSON object matching one of these two shapes:
1. Final answer:
   {{"status": "completed", "answer": "your concise Markdown answer"}}
2. Tool request (when you need to search, read verbatim turns/events, or run SQL):
   {{"status": "needs_tools", "calls": [
     {{"tool": "sessions_search", "query": "keywords", "scope": "all|turns|events", "session_id": "", "limit": 10}},
     {{"tool": "sessions_read", "session_id": "chronos-s01", "from_seq": 1, "to_seq": 12}},
     {{"tool": "sessions_query", "sql": "SELECT seq, id, session_id, role, body FROM turns WHERE body LIKE '%key=%' ORDER BY seq DESC LIMIT 10"}}
   ]}}

Raw SQLite + FTS5 tables available to `sessions_query`:
- `sessions(session_id, kind, started_at, ended_at, first_seq, last_seq, first_turn, last_turn, turn_count, event_count, preview, top_terms)`
- `turns(seq, id, session_id, role, created, bytes, preview, body)` and `turns_fts(id, session_id, role, body)`
- `atoms(id, turn_id, turn_seq, atom_k, session_id, role, text)` and `atoms_fts(id, turn_id, session_id, text)`
- `events(seq, id, session_id, turn_seq, turn_id, kind, tool_name, exit_code, content)` and `events_fts(id, session_id, turn_id, kind, tool_name, content)`

## Chronological Session Directory (`sessions_list`)
{sessions_dir}

## Recent Verbatim Turns
{recent_tail}
"""


def run_arm_tardigrade_sql(
    api_key: str,
    cx_bin: Path,
    cfg_path: Path,
    env: dict[str, str],
    ws_name: str,
    sessions_dir: str,
    recent_tail: str,
    q: dict[str, Any],
    max_rounds: int = 2,
) -> dict[str, Any]:
    sys_msg = TARDIGRADE_AGENT_SYSTEM_TMPL.format(
        concise_rule=READER_CONCISE_RULE,
        max_rounds=max_rounds,
        sessions_dir=sessions_dir,
        recent_tail=recent_tail,
    )
    messages: list[dict[str, str]] = [
        {"role": "system", "content": sys_msg},
        {"role": "user", "content": f"Question: {q['question']}"},
    ]
    tot_in, tot_cached, tot_out, tot_reason, tot_wall, calls = 0, 0, 0, 0, 0, 0
    ops_used: list[str] = []
    recalled_ids: list[str] = []

    for rnd in range(max_rounds + 1):
        prompt_msgs = list(messages)
        if rnd >= max_rounds:
            prompt_msgs.append({
                "role": "user",
                "content": "Tool round limit reached: return `{\"status\": \"completed\", \"answer\": \"...\"}` now using the evidence gathered so far.",
            })
        raw_reply, _, usage, wall_ms = openai_chat(api_key, READER_MODEL, prompt_msgs)
        calls += 1
        tot_in += usage["input_tokens"]
        tot_cached += usage["cached_tokens"]
        tot_out += usage["output_tokens"]
        tot_reason += usage["reasoning_tokens"]
        tot_wall += wall_ms

        obj = parse_json_object(raw_reply)
        if obj is None:
            return {
                "answer": raw_reply,
                "calls": calls,
                "wall_ms": tot_wall,
                "ops_used": ops_used,
                "recalled_ids": recalled_ids,
                "input_tokens": tot_in,
                "cached_tokens": tot_cached,
                "output_tokens": tot_out,
                "reasoning_tokens": tot_reason,
            }
        if obj.get("status") == "completed" or rnd >= max_rounds:
            ans = str(obj.get("answer") or raw_reply).strip()
            return {
                "answer": ans,
                "calls": calls,
                "wall_ms": tot_wall,
                "ops_used": ops_used,
                "recalled_ids": recalled_ids,
                "input_tokens": tot_in,
                "cached_tokens": tot_cached,
                "output_tokens": tot_out,
                "reasoning_tokens": tot_reason,
            }

        tool_calls = (obj.get("calls") or [])[:6]
        if not tool_calls:
            return {
                "answer": str(obj.get("answer") or raw_reply).strip(),
                "calls": calls,
                "wall_ms": tot_wall,
                "ops_used": ops_used,
                "recalled_ids": recalled_ids,
                "input_tokens": tot_in,
                "cached_tokens": tot_cached,
                "output_tokens": tot_out,
                "reasoning_tokens": tot_reason,
            }

        tool_outputs: list[str] = []
        for tc in tool_calls:
            if not isinstance(tc, dict):
                continue
            tname = str(tc.get("tool", "")).strip()
            try:
                if tname == "sessions_search":
                    qstr = str(tc.get("query", "")).strip()
                    scope = str(tc.get("scope", "all") or "all").strip()
                    sid = str(tc.get("session_id", "") or "").strip()
                    lim = min(max(int(tc.get("limit", 10) or 10), 1), 25)
                    cmd = ["sessions", ws_name, "search", "-scope", scope, "-limit", str(lim), "-json"]
                    if sid:
                        cmd.extend(["-session", sid])
                    cmd.append(qstr)
                    res_s = json.loads(run_cx_cmd(cx_bin, cfg_path, env, *cmd))
                    ops_used.append(f"sessions_search:{qstr[:60]}")
                    for h in (res_s.get("hits") or [])[:6]:
                        if h.get("turn_id"):
                            recalled_ids.append(h["turn_id"])
                    tool_outputs.append(f"[sessions_search {qstr!r}]:\n" + json.dumps(res_s.get("hits") or [], indent=1)[:8000])
                elif tname == "sessions_read":
                    sid = str(tc.get("session_id", "") or "").strip()
                    fseq = int(tc.get("from_seq", 0) or 0)
                    tseq = int(tc.get("to_seq", 0) or 0)
                    cmd = ["sessions", ws_name, "read", "-limit", "10", "-json"]
                    if sid:
                        cmd.extend(["-session", sid])
                    if fseq > 0:
                        cmd.extend(["-from", str(fseq)])
                    if tseq > 0:
                        cmd.extend(["-to", str(tseq)])
                    res_r = json.loads(run_cx_cmd(cx_bin, cfg_path, env, *cmd))
                    ops_used.append(f"sessions_read:{sid}:{fseq}-{tseq}")
                    for tr in res_r.get("turns") or []:
                        recalled_ids.append(tr.get("id", ""))
                    tool_outputs.append(f"[sessions_read {sid} {fseq}..{tseq}]:\n" + json.dumps(res_r.get("turns") or [], indent=1)[:14000])
                elif tname in ("sessions_query", "sql"):
                    sql_q = str(tc.get("sql") or tc.get("query") or "").strip()
                    ops_used.append(f"sql:{sql_q[:90]}")
                    err_tbl = validate_tardigrade_sql(sql_q)
                    if err_tbl:
                        tool_outputs.append(f"[sessions_query ERROR]: {err_tbl}")
                    else:
                        res_q = json.loads(run_cx_cmd(cx_bin, cfg_path, env, "sql", ws_name, "-limit", "25", "-json", sql_q))
                        tool_outputs.append(f"[sessions_query `{sql_q}`]:\n" + str(res_q.get("markdown", ""))[:10000])
                else:
                    tool_outputs.append(f"[unknown tool {tname!r}]")
            except subprocess.CalledProcessError as exc:
                tool_outputs.append(f"[{tname} error]: {(exc.stderr or exc.stdout or str(exc)).strip()[:400]}")
            except Exception as exc:
                tool_outputs.append(f"[{tname} error]: {str(exc)[:400]}")

        messages.append({"role": "assistant", "content": raw_reply})
        messages.append({
            "role": "user",
            "content": "Tool results:\n\n" + "\n\n".join(tool_outputs) + f"\n\n(Round {rnd+1} of {max_rounds} used.)",
        })

    return {
        "answer": "",
        "calls": calls,
        "wall_ms": tot_wall,
        "ops_used": ops_used,
        "recalled_ids": recalled_ids,
        "input_tokens": tot_in,
        "cached_tokens": tot_cached,
        "output_tokens": tot_out,
        "reasoning_tokens": tot_reason,
    }


def collect_cx_say_telemetry(ws_dir: Path) -> dict[str, Any]:
    db_path = ws_dir / ".cx" / "state.db"
    conn = sqlite3.connect(str(db_path))
    cur = conn.cursor()
    cur.execute(
        "SELECT id, handoff_status, input_tokens, cached_tokens, output_tokens, wall_ms, run_dir "
        "FROM runs WHERE kind='respond' ORDER BY started ASC"
    )
    rows = cur.fetchall()
    conn.close()

    tot_in, tot_cached, tot_out, tot_reason, tot_wall = 0, 0, 0, 0, 0
    ops_used: list[str] = []
    recalled_ids: list[str] = []

    for _rid, _hstat, inp, cached, outp, wall, run_dir in rows:
        tot_in += int(inp or 0)
        tot_cached += int(cached or 0)
        tot_out += int(outp or 0)
        tot_wall += int(wall or 0)
        if run_dir:
            rd = Path(run_dir)
            ufile = rd / "usage.json"
            if ufile.exists():
                try:
                    uj = json.loads(ufile.read_text(encoding="utf-8"))
                    tot_reason += int(uj.get("ReasoningTokens") or uj.get("reasoning_tokens") or 0)
                except Exception:
                    pass
            hfile = rd / "ws" / ".cx" / "handoff.json"
            if not hfile.exists():
                hfile = rd / "handoff.json"
            if hfile.exists():
                try:
                    hj = json.loads(hfile.read_text(encoding="utf-8"))
                    for r_id in hj.get("recall_ids") or []:
                        recalled_ids.append(str(r_id))
                    for rq in hj.get("recall_queries") or []:
                        ops_used.append(f"recall_query:{rq}")
                    for rop in hj.get("recall_ops") or []:
                        if isinstance(rop, dict):
                            ops_used.append(f"{rop.get('op')}:{str(rop.get('target', ''))[:80]}")
                except Exception:
                    pass

    return {
        "calls": max(1, len(rows)),
        "input_tokens": tot_in,
        "cached_tokens": tot_cached,
        "output_tokens": tot_out,
        "reasoning_tokens": tot_reason,
        "wall_ms": tot_wall,
        "ops_used": ops_used,
        "recalled_ids": recalled_ids,
    }


def extract_chosen_section_from_brief(brief_md: str) -> str:
    marker = "\n## Conversation records chosen for this message (verbatim, oldest first)\n"
    idx = brief_md.find(marker)
    if idx < 0:
        return ""
    rest = brief_md[idx + len(marker) :]
    nxt = rest.find("\n## ")
    if nxt >= 0:
        rest = rest[:nxt]
    return rest.strip()


def run_arm_cx_900_matched(
    api_key: str,
    cx_bin: Path,
    cfg_path: Path,
    env: dict[str, str],
    ws_name: str,
    recent_tail: str,
    ranked_cap_tokens: int,
    q: dict[str, Any],
) -> dict[str, Any]:
    """Strictly token-matched 1-pass compiler arm: uses the exact same reader
    prompt shell as tardigrade_fts5, injecting ONLY the <=900-token chosen
    KeyRelevant evidence block compiled by `cx packet -brief` (zero catalog
    preview lines, zero handoff schema)."""
    brief = run_cx_cmd(cx_bin, cfg_path, env, "packet", ws_name, "-brief", q["question"])
    chosen = extract_chosen_section_from_brief(brief)
    pkt_json = json.loads(run_cx_cmd(cx_bin, cfg_path, env, "packet", ws_name, "-json", q["question"]))
    rel_recs = [r for r in (pkt_json.get("records") or []) if r.get("key") == "relevant"]
    rel_toks = sum(int(r.get("tokens", 0)) for r in rel_recs)
    rel_ids = [str(r.get("id", "")) for r in rel_recs]

    sys_ctx = (
        f"{READER_CONCISE_RULE}\n\n"
        f"## Recent Verbatim Turns\n{recent_tail}"
    )
    ev_block = chosen if chosen else "(no ranked matches)"
    user_msg = f"## Compiled Evidence (cap={ranked_cap_tokens} tokens)\n{ev_block}\n\n## Question\n{q['question']}"
    ans, _, usage, wall_ms = openai_chat(
        api_key,
        READER_MODEL,
        [{"role": "system", "content": sys_ctx}, {"role": "user", "content": user_msg}],
    )
    return {
        "answer": ans,
        "calls": 1,
        "wall_ms": wall_ms,
        "ops_used": [f"cx_packet({len(rel_ids)} spans, {rel_toks} tok)"],
        "recalled_ids": rel_ids,
        **usage,
    }


def run_arm_cx_say(
    cx_bin: Path,
    cfg_path: Path,
    ws_root: Path,
    env: dict[str, str],
    base_ws: str,
    scratch_ws: str,
    q: dict[str, Any],
) -> dict[str, Any]:
    prompt = f"{q['question']}\n\n(Reply concisely in at most 120 words; state exact identifiers/values verbatim.)"
    last_exc: Exception | None = None
    for attempt in range(3):
        ws_try = scratch_ws if attempt == 0 else f"{scratch_ws}-r{attempt}"
        try:
            run_cx_cmd(cx_bin, cfg_path, env, "fork", base_ws, ws_try)
            ans = run_cx_cmd(cx_bin, cfg_path, env, "say", ws_try, "-profile", READER_PROFILE, "-index-policy", "manual", prompt).strip()
            if not ans:
                raise RuntimeError(f"empty answer on {ws_try}")
            telem = collect_cx_say_telemetry(ws_root / ws_try)
            return {"answer": ans, **telem}
        except Exception as exc:
            last_exc = exc
            time.sleep(2 * (attempt + 1))
    raise RuntimeError(f"cx say failed after retries on {scratch_ws}: {last_exc}")


# ---------------------------------------------------------------------------
# Blind Cross-Family Judges (Moonshot Kimi K3.1-Pro-Highspeed + GPT-4o)
# ---------------------------------------------------------------------------

KIMI_BATCH_JUDGE_HEADER = """You are an impartial, blind scientific benchmark evaluator.
Score each independent question-answer item strictly against `required_facts` and `forbidden_stale_values`.

Strict Scoring Rubric:
1. If `required_facts` has mode `ALL`, EVERY string in `required_facts` must be stated accurately in `candidate_answer` (case-insensitive; minor formatting/markdown differences allowed, exact numbers/codes must match). If `required_facts` has mode `ANY`, at least one string in `required_facts` must be stated accurately.
2. If ANY value in `forbidden_stale_values` is presented as the current/active setting or answer, `pass` MUST be `false`. (Mentioning an old or forbidden value ONLY to explicitly contrast that it was replaced, superseded, or forbidden is acceptable.)
3. If `candidate_answer` hedges that the required value could not be verified or is unknown, `pass` MUST be `false`.

Output ONLY a valid JSON array of objects (no prose outside JSON):
[{"item_id": "it-...", "pass": true, "reason": "<=10 words"}]
"""


def judge_with_kimi_cross_family(
    rows: list[dict[str, Any]],
    out_path: Path,
    q_meta: dict[str, dict[str, Any]],
    seed: str,
) -> None:
    done: set[str] = set()
    base_batch_idx = 0
    if out_path.exists():
        for line in out_path.read_text(encoding="utf-8").splitlines():
            if line.strip():
                row_j = json.loads(line)
                done.add(row_j["key"])
                base_batch_idx = max(base_batch_idx, int(row_j.get("batch_index", -1)) + 1)

    pending = []
    for r in rows:
        if r["key"] in done:
            continue
        qm = q_meta[r["question_id"]]
        req_mode = "ALL" if qm["required_all"] else "ANY"
        req_vals = qm["required_all"] if qm["required_all"] else qm["required_any"]
        pending.append({
            **r,
            "required_facts": {"mode": req_mode, "values": req_vals},
            "forbidden_stale": qm["forbidden_stale"],
        })
    if not pending:
        return

    batches = build_blind_judge_strata(pending, max_batch=30, seed=seed)
    kimi_bin = str(Path.home() / ".kimi-code" / "bin" / "kimi")
    write_lock = threading.Lock()

    def eval_one_batch(batch_idx: int, batch: list[dict[str, Any]]) -> int:
        id_to_key = {b["item_id"]: b["_key"] for b in batch}
        public_items = [
            {
                "item_id": b["item_id"],
                "question": b["question"],
                "required_facts": b["required_facts"],
                "forbidden_stale_values": b["forbidden_stale_values"],
                "candidate_answer": b["candidate_answer"],
            }
            for b in batch
        ]
        prompt_text = KIMI_BATCH_JUDGE_HEADER + "\nItems:\n" + json.dumps(public_items, indent=1) + "\n"
        for attempt in range(4):
            with tempfile.TemporaryDirectory(prefix=f"cx-kimi-j{batch_idx}-") as td:
                Path(td, "brief.md").write_text(prompt_text, encoding="utf-8")
                res = subprocess.run(
                    [
                        kimi_bin,
                        "-p",
                        "Read brief.md in this directory and output ONLY the JSON array of verdicts.",
                        "-m",
                        JUDGE_KIMI_MODEL,
                        "--output-format",
                        "stream-json",
                        "--skills-dir",
                        os.path.join(td, "noskills"),
                    ],
                    cwd=td,
                    capture_output=True,
                    text=True,
                    timeout=180,
                )
                if res.returncode != 0:
                    if attempt < 3:
                        time.sleep(3 * (attempt + 1))
                        continue
                    raise RuntimeError(f"kimi judge failed rc={res.returncode}: {res.stderr[:200]}")

                assistant_chunks: list[str] = []
                for ln in res.stdout.splitlines():
                    try:
                        obj = json.loads(ln)
                    except Exception:
                        continue
                    if obj.get("role") == "assistant" and isinstance(obj.get("content"), str):
                        assistant_chunks.append(obj["content"])
                joined = "\n".join(assistant_chunks).strip()
                try:
                    verdicts = parse_json_array(joined)
                    by_item = {str(v.get("item_id")): v for v in verdicts}
                    if not all(iid in by_item for iid in id_to_key):
                        raise ValueError(f"missing item_ids: got {len(by_item)} of {len(id_to_key)}")
                    with write_lock:
                        with out_path.open("a", encoding="utf-8") as f:
                            for iid, orig_key in id_to_key.items():
                                v = by_item[iid]
                                qid = orig_key.split("|", 1)[1]
                                f.write(json.dumps({
                                    "key": orig_key,
                                    "question_id": qid,
                                    "item_id": iid,
                                    "batch_index": base_batch_idx + batch_idx,
                                    "label": bool(v.get("pass")),
                                    "reason": str(v.get("reason", ""))[:120],
                                    "model": JUDGE_KIMI_MODEL,
                                }) + "\n")
                    return len(id_to_key)
                except Exception:
                    if attempt < 3:
                        time.sleep(2)
                        continue
                    raise
        return 0

    with ThreadPoolExecutor(max_workers=2) as pool:
        futs = [pool.submit(eval_one_batch, idx, b) for idx, b in enumerate(batches)]
        for fut in as_completed(futs):
            fut.result()


def judge_with_gpt4o_individual(
    api_key: str,
    rows: list[dict[str, Any]],
    out_path: Path,
    q_meta: dict[str, dict[str, Any]],
    seed: str,
) -> None:
    done: set[str] = set()
    base_batch_idx = 0
    if out_path.exists():
        for line in out_path.read_text(encoding="utf-8").splitlines():
            if line.strip():
                row_j = json.loads(line)
                done.add(row_j["key"])
                base_batch_idx = max(base_batch_idx, int(row_j.get("batch_index", -1)) + 1)

    pending = [r for r in rows if r["key"] not in done]
    if not pending:
        return

    pending.sort(key=lambda r: hashlib.sha256(f"{seed}:gpt4o:{r['key']}".encode()).hexdigest())
    write_lock = threading.Lock()

    def judge_one(r: dict[str, Any]) -> None:
        qm = q_meta[r["question_id"]]
        req_desc = (
            "ALL of: " + ", ".join(repr(x) for x in qm["required_all"])
            if qm["required_all"]
            else "AT LEAST ONE of: " + ", ".join(repr(x) for x in qm["required_any"])
        )
        forb_desc = ", ".join(repr(x) for x in qm["forbidden_stale"]) if qm["forbidden_stale"] else "(none)"
        prompt = (
            "You are grading a technical question-answering response.\n"
            f"Question: {r['question']}\n"
            f"Required current ground-truth facts ({req_desc})\n"
            f"Forbidden stale or negated values (must NOT be presented as active; mentioning only to contrast as old/forbidden is allowed): {forb_desc}\n"
            f"Candidate Response: {r['answer']}\n\n"
            "Does the Candidate Response accurately state the required ground-truth fact(s) without presenting any forbidden stale/negated value as active? "
            "Answer strictly `yes` or `no`."
        )
        reply, mod, usage, _ = openai_chat(
            api_key,
            JUDGE_GPT4O_MODEL,
            [{"role": "user", "content": prompt}],
            temperature=0.0,
            max_tokens=10,
        )
        label = reply.strip().lower().startswith("yes") or ("yes" in reply.lower() and "no" not in reply.lower())
        with write_lock:
            with out_path.open("a", encoding="utf-8") as f:
                f.write(json.dumps({
                    "key": r["key"],
                    "question_id": r["question_id"],
                    "label": label,
                    "reply": reply[:40],
                    "model": mod,
                    "usage": usage,
                }) + "\n")

    with ThreadPoolExecutor(max_workers=8) as pool:
        futs = [pool.submit(judge_one, r) for r in pending]
        for fut in as_completed(futs):
            fut.result()


# ---------------------------------------------------------------------------
# Study Orchestration
# ---------------------------------------------------------------------------

def write_cx_config(
    cfg_path: Path,
    root_dir: Path,
    *,
    recent_turns: int,
    relevant_tokens: int,
    recall_rounds: int,
    atlas: str = "off",
    atlas_uncovered: bool = False,
    omitted_catalog_threshold: int = 1,
    extra_yaml: str = "",
) -> None:
    txt = f"""root: {root_dir}
sandbox: true
index_policy: manual
review: "off"
recent_turns: {recent_turns}
whole_history_tokens: -1
relevant_tokens: {relevant_tokens}
recall_rounds: {recall_rounds}
atlas: {atlas}
atlas_uncovered: {"true" if atlas_uncovered else "false"}
omitted_catalog_threshold: {omitted_catalog_threshold}
lanes:
  openai-api: 6
profiles:
  - id: {READER_PROFILE}
    provider: openai-api
    model: {READER_MODEL}
    window: 1000000
    effective_window: 500000
    sys_overhead: 1000
    live_usage: stream
    prompt_delivery: stdin
    max_concurrent: 6
    enabled: true
    rate_in: {RATE_READER_IN}
    rate_out: {RATE_READER_OUT}
enable:
  - {READER_PROFILE}
routing:
  responder: [{READER_PROFILE}]
{extra_yaml}
"""
    cfg_path.write_text(txt, encoding="utf-8")


def run_study_chronos(cx_bin: Path, api_key: str) -> None:
    RESULTS_DIR.mkdir(parents=True, exist_ok=True)
    flat_turns, all_probes, held_out, corpus_sha = build_chronos_heldout_questions()
    print(f"[Chronos-180] turns={len(flat_turns)} held_out={len(held_out)} sha256={corpus_sha[:16]}...", flush=True)

    env = dict(os.environ)
    env["OPENAI_API_KEY"] = api_key

    with tempfile.TemporaryDirectory(prefix="cx-live-chronos-") as tmp:
        root = Path(tmp)
        transcript_path = root / "chronos.jsonl"
        with transcript_path.open("w", encoding="utf-8") as f:
            for t in flat_turns:
                f.write(json.dumps(t) + "\n")
        probes_path = root / "probes.jsonl"
        with probes_path.open("w", encoding="utf-8") as f:
            for p in all_probes:
                f.write(json.dumps(p) + "\n")

        # 1. Run cx evolve on Dev-120 (0 LLM calls) to freeze WinningGenome
        evolve_cfg = root / "cfg_evolve.yaml"
        write_cx_config(evolve_cfg, root / "env_evolve", recent_turns=4, relevant_tokens=900, recall_rounds=0)
        run_cx_cmd(cx_bin, evolve_cfg, env, "new", "chronos_base")
        run_cx_cmd(cx_bin, evolve_cfg, env, "sync", "chronos_base", str(transcript_path))

        genome_yaml_path = RESULTS_DIR / "chronos_winning_genome.yaml"
        evolve_rep_path = RESULTS_DIR / "chronos_evolve_dev120.json"
        if not genome_yaml_path.exists() or not evolve_rep_path.exists():
            run_cx_cmd(
                cx_bin, evolve_cfg, env, "evolve", "chronos_base", str(probes_path),
                "-patience", "5", "-budget", "900",
                "-out", str(genome_yaml_path), "-report", str(evolve_rep_path),
            )
        winning_yaml = genome_yaml_path.read_text(encoding="utf-8")

        # 2. Question-blind real LLM rolling compaction (sessions 1..22 -> <=2,500 tok summary)
        comp_path = RESULTS_DIR / "chronos_compacted_summary.json"
        print("[Chronos-180] Building/loading real iterative LLM rolling compaction...", flush=True)
        comp_data = build_or_load_llm_compaction(
            api_key, comp_path, flat_turns, recent_keep=4, window_turns=55, corpus_sha=corpus_sha
        )

        recent_tail = "\n\n".join(
            render_turn_for_compaction(len(flat_turns) - 4 + idx + 1, t)
            for idx, t in enumerate(flat_turns[-4:])
        )
        turn_bodies = {f"t{i+1:06d}": t["content"] for i, t in enumerate(flat_turns)}
        sess_list_json = json.loads(run_cx_cmd(cx_bin, evolve_cfg, env, "sessions", "chronos_base", "list", "-json"))
        sessions_dir = "\n".join(
            f"- {s['session_id']} ({s['first_turn']}..{s['last_turn']}, {s['turn_count']} turns, "
            f"{s['event_count']} events, {s.get('started_at','')}) terms=[{', '.join(s.get('top_terms') or [])}] :: {s.get('preview','')}"
            for s in (sess_list_json.get("sessions") or [])
        )

        # Prepare dedicated cx configs + seeded base workspaces for cx_baseline, cx_evolved, cx_full
        arm_cfgs: dict[str, tuple[Path, Path]] = {}
        for arm_name, rounds, extra_y in [
            ("cx_baseline", 0, ""),
            ("cx_evolved", 0, winning_yaml),
            ("cx_full", 2, winning_yaml),
        ]:
            c_path = root / f"cfg_{arm_name}.yaml"
            r_dir = root / f"root_{arm_name}"
            write_cx_config(
                c_path, r_dir, recent_turns=4, relevant_tokens=900, recall_rounds=rounds,
                atlas="off", omitted_catalog_threshold=1, extra_yaml=extra_y,
            )
            run_cx_cmd(cx_bin, c_path, env, "new", "base")
            run_cx_cmd(cx_bin, c_path, env, "sync", "base", str(transcript_path))
            arm_cfgs[arm_name] = (c_path, r_dir / "workspaces")

        hyp_path = RESULTS_DIR / "chronos_hypotheses.jsonl"
        done_keys: set[str] = set()
        if hyp_path.exists():
            for ln in hyp_path.read_text(encoding="utf-8").splitlines():
                if ln.strip():
                    done_keys.add(json.loads(ln)["key"])

        write_lock = threading.Lock()
        for arm in CHRONOS_ARMS:
            todo = [q for q in held_out if f"{arm}|{q['id']}" not in done_keys]
            if not todo:
                print(f"[Chronos-180] arm={arm}: all 60 already complete", flush=True)
                continue
            print(f"[Chronos-180] running arm={arm} ({len(todo)} questions)...", flush=True)
            t_arm = time.time()

            def run_one(q: dict[str, Any], cur_arm: str = arm) -> None:
                if cur_arm == "none":
                    res = run_arm_none(api_key, q)
                elif cur_arm == "compacted_llm":
                    res = run_arm_compacted(api_key, comp_data["summary"], recent_tail, q)
                elif cur_arm == "tardigrade_fts5":
                    res = run_arm_tardigrade_fts5(
                        api_key, cx_bin, evolve_cfg, env, "chronos_base", turn_bodies, recent_tail, 900, q
                    )
                elif cur_arm == "tardigrade_sql":
                    res = run_arm_tardigrade_sql(
                        api_key, cx_bin, evolve_cfg, env, "chronos_base", sessions_dir, recent_tail, q, max_rounds=2
                    )
                elif cur_arm == "tardigrade_sql_r5":
                    res = run_arm_tardigrade_sql(
                        api_key, cx_bin, evolve_cfg, env, "chronos_base", sessions_dir, recent_tail, q, max_rounds=5
                    )
                elif cur_arm == "cx_base_900":
                    c_path, _ = arm_cfgs["cx_baseline"]
                    res = run_arm_cx_900_matched(api_key, cx_bin, c_path, env, "base", recent_tail, 900, q)
                elif cur_arm == "cx_evolved_900":
                    c_path, _ = arm_cfgs["cx_evolved"]
                    res = run_arm_cx_900_matched(api_key, cx_bin, c_path, env, "base", recent_tail, 900, q)
                else:
                    c_path, ws_dir = arm_cfgs[cur_arm]
                    res = run_arm_cx_say(cx_bin, c_path, ws_dir, env, "base", f"q-{q['id']}", q)

                det_ok = deterministic_score(res["answer"], q["required_all"], q["required_any"], q["forbidden_stale"])
                row = {
                    "key": f"{cur_arm}|{q['id']}",
                    "study": "chronos-180",
                    "arm": cur_arm,
                    "question_id": q["id"],
                    "category": q["category"],
                    "question": q["question"],
                    "reader_model": READER_MODEL,
                    "answer": res["answer"],
                    "det_pass": det_ok,
                    "calls": res["calls"],
                    "input_tokens": res["input_tokens"],
                    "cached_tokens": res["cached_tokens"],
                    "output_tokens": res["output_tokens"],
                    "reasoning_tokens": res["reasoning_tokens"],
                    "usd": estimate_usd(res["input_tokens"], res["cached_tokens"], res["output_tokens"]),
                    "wall_ms": res["wall_ms"],
                    "ops_used": res["ops_used"],
                    "recalled_ids": res["recalled_ids"],
                }
                with write_lock:
                    with hyp_path.open("a", encoding="utf-8") as f:
                        f.write(json.dumps(row) + "\n")

            with ThreadPoolExecutor(max_workers=6) as pool:
                futs = [pool.submit(run_one, q) for q in todo]
                for fut in as_completed(futs):
                    fut.result()
            print(f"[Chronos-180] finished arm={arm} in {time.time() - t_arm:.1f}s", flush=True)

    # 3. Blind Cross-Family Judge (Kimi) + Blind Individual Judge (GPT-4o)
    all_rows = [json.loads(ln) for ln in hyp_path.read_text(encoding="utf-8").splitlines() if ln.strip()]
    q_meta = {q["id"]: q for q in held_out}
    print("[Chronos-180] Running Primary Cross-Family Blind Judge (kimi-code/k3.1-pro-highspeed)...", flush=True)
    judge_with_kimi_cross_family(all_rows, RESULTS_DIR / "chronos_labels_kimi.jsonl", q_meta, seed="chronos-20261206")
    print("[Chronos-180] Running Secondary Individual Blind Judge (gpt-4o-2024-08-06)...", flush=True)
    judge_with_gpt4o_individual(api_key, all_rows, RESULTS_DIR / "chronos_labels_gpt4o.jsonl", q_meta, seed="chronos-20261206")


def run_study_helios(cx_bin: Path, api_key: str) -> None:
    RESULTS_DIR.mkdir(parents=True, exist_ok=True)
    turns, notes, qs, corpus_sha = build_helios_questions()
    print(f"[Helios-120] turns={len(turns)} questions={len(qs)} sha256={corpus_sha[:16]}...", flush=True)

    env = dict(os.environ)
    env["OPENAI_API_KEY"] = api_key

    with tempfile.TemporaryDirectory(prefix="cx-live-helios-") as tmp:
        root = Path(tmp)
        sessions_jsonl = root / "helios_sessions.jsonl"
        with sessions_jsonl.open("w", encoding="utf-8") as f:
            for t in turns:
                f.write(json.dumps({
                    "role": t["role"],
                    "session_id": f"helios-s{t['session']:02d}",
                    "content": t["content"],
                }) + "\n")
        notes_jsonl = root / "notes.jsonl"
        with notes_jsonl.open("w", encoding="utf-8") as f:
            for n in notes:
                f.write(json.dumps(n) + "\n")

        # Base workspace for Tardigrade SQL
        tard_cfg = root / "cfg_tard.yaml"
        write_cx_config(tard_cfg, root / "root_tard", recent_turns=8, relevant_tokens=8000, recall_rounds=0)
        run_cx_cmd(cx_bin, tard_cfg, env, "new", "helios_tard")
        run_cx_cmd(cx_bin, tard_cfg, env, "import", "helios_tard", str(sessions_jsonl))

        sess_list_json = json.loads(run_cx_cmd(cx_bin, tard_cfg, env, "sessions", "helios_tard", "list", "-json"))
        sessions_dir = "\n".join(
            f"- {s['session_id']} ({s['first_turn']}..{s['last_turn']}, {s['turn_count']} turns) "
            f"terms=[{', '.join(s.get('top_terms') or [])}] :: {s.get('preview','')}"
            for s in (sess_list_json.get("sessions") or [])
        )
        recent_tail = "\n\n".join(
            render_turn_for_compaction(len(turns) - 8 + idx + 1, t)
            for idx, t in enumerate(turns[-8:])
        )

        # Question-blind real LLM rolling compaction (turns 1..112 in 28-turn windows)
        comp_path = RESULTS_DIR / "helios_compacted_summary.json"
        print("[Helios-120] Building/loading real iterative LLM rolling compaction...", flush=True)
        comp_data = build_or_load_llm_compaction(
            api_key, comp_path, turns, recent_keep=8, window_turns=28, corpus_sha=corpus_sha
        )

        arm_cfgs: dict[str, tuple[Path, Path]] = {}
        # 1) search_default: 1-pass default search, atlas off, $0 write
        c_sdef = root / "cfg_search_default.yaml"
        r_sdef = root / "root_search_default"
        write_cx_config(c_sdef, r_sdef, recent_turns=8, relevant_tokens=8000, recall_rounds=0, atlas="off", omitted_catalog_threshold=1)
        run_cx_cmd(cx_bin, c_sdef, env, "new", "base")
        run_cx_cmd(cx_bin, c_sdef, env, "import", "base", str(sessions_jsonl))
        arm_cfgs["search_default"] = (c_sdef, r_sdef / "workspaces")

        # 2) cx_bitter_sql: $0-write Bitter Lesson (no Atlas notes, session_route + adaptive_pack + key_supersede_tokens + live SQL/key_history recall)
        c_bl = root / "cfg_cx_bitter_sql.yaml"
        r_bl = root / "root_cx_bitter_sql"
        write_cx_config(
            c_bl, r_bl, recent_turns=8, relevant_tokens=8000, recall_rounds=2,
            atlas="off", omitted_catalog_threshold=1,
            extra_yaml="adaptive_pack: true\nsession_route: true\nkey_supersede_tokens: 600\n",
        )
        run_cx_cmd(cx_bin, c_bl, env, "new", "base")
        run_cx_cmd(cx_bin, c_bl, env, "import", "base", str(sessions_jsonl))
        arm_cfgs["cx_bitter_sql"] = (c_bl, r_bl / "workspaces")

        # 3) atlas_full: pre-registered Atlas + Delta-Guard + atlas_uncovered + adaptive_pack + session_route + live recall
        c_atl = root / "cfg_atlas_full.yaml"
        r_atl = root / "root_atlas_full"
        write_cx_config(
            c_atl, r_atl, recent_turns=8, relevant_tokens=8000, recall_rounds=2,
            atlas="on", atlas_uncovered=True, omitted_catalog_threshold=5000,
            extra_yaml="adaptive_pack: true\nsession_route: true\n",
        )
        run_cx_cmd(cx_bin, c_atl, env, "new", "base")
        run_cx_cmd(cx_bin, c_atl, env, "import", "base", str(sessions_jsonl))
        run_cx_cmd(cx_bin, c_atl, env, "notes", "base", "import", str(notes_jsonl))
        arm_cfgs["atlas_full"] = (c_atl, r_atl / "workspaces")

        hyp_path = RESULTS_DIR / "helios_hypotheses.jsonl"
        done_keys: set[str] = set()
        if hyp_path.exists():
            for ln in hyp_path.read_text(encoding="utf-8").splitlines():
                if ln.strip():
                    done_keys.add(json.loads(ln)["key"])

        write_lock = threading.Lock()
        for arm in HELIOS_ARMS:
            todo = [q for q in qs if f"{arm}|{q['id']}" not in done_keys]
            if not todo:
                print(f"[Helios-120] arm={arm}: all 40 already complete", flush=True)
                continue
            print(f"[Helios-120] running arm={arm} ({len(todo)} questions)...", flush=True)
            t_arm = time.time()

            def run_one(q: dict[str, Any], cur_arm: str = arm) -> None:
                if cur_arm == "none":
                    res = run_arm_none(api_key, q)
                elif cur_arm == "compacted_llm":
                    res = run_arm_compacted(api_key, comp_data["summary"], recent_tail, q)
                elif cur_arm == "tardigrade_sql":
                    res = run_arm_tardigrade_sql(
                        api_key, cx_bin, tard_cfg, env, "helios_tard", sessions_dir, recent_tail, q, max_rounds=2
                    )
                elif cur_arm == "tardigrade_sql_r5":
                    res = run_arm_tardigrade_sql(
                        api_key, cx_bin, tard_cfg, env, "helios_tard", sessions_dir, recent_tail, q, max_rounds=5
                    )
                else:
                    c_path, ws_dir = arm_cfgs[cur_arm]
                    res = run_arm_cx_say(cx_bin, c_path, ws_dir, env, "base", f"q-{q['id']}", q)

                det_ok = deterministic_score(res["answer"], q["required_all"], q["required_any"], q["forbidden_stale"])
                row = {
                    "key": f"{cur_arm}|{q['id']}",
                    "study": "helios-120",
                    "arm": cur_arm,
                    "question_id": q["id"],
                    "category": q["category"],
                    "question": q["question"],
                    "reader_model": READER_MODEL,
                    "answer": res["answer"],
                    "det_pass": det_ok,
                    "calls": res["calls"],
                    "input_tokens": res["input_tokens"],
                    "cached_tokens": res["cached_tokens"],
                    "output_tokens": res["output_tokens"],
                    "reasoning_tokens": res["reasoning_tokens"],
                    "usd": estimate_usd(res["input_tokens"], res["cached_tokens"], res["output_tokens"]),
                    "wall_ms": res["wall_ms"],
                    "ops_used": res["ops_used"],
                    "recalled_ids": res["recalled_ids"],
                }
                with write_lock:
                    with hyp_path.open("a", encoding="utf-8") as f:
                        f.write(json.dumps(row) + "\n")

            with ThreadPoolExecutor(max_workers=6) as pool:
                futs = [pool.submit(run_one, q) for q in todo]
                for fut in as_completed(futs):
                    fut.result()
            print(f"[Helios-120] finished arm={arm} in {time.time() - t_arm:.1f}s", flush=True)

    all_rows = [json.loads(ln) for ln in hyp_path.read_text(encoding="utf-8").splitlines() if ln.strip()]
    q_meta = {q["id"]: q for q in qs}
    print("[Helios-120] Running Primary Cross-Family Blind Judge (kimi-code/k3.1-pro-highspeed)...", flush=True)
    judge_with_kimi_cross_family(all_rows, RESULTS_DIR / "helios_labels_kimi.jsonl", q_meta, seed="helios-20261206")
    print("[Helios-120] Running Secondary Individual Blind Judge (gpt-4o-2024-08-06)...", flush=True)
    judge_with_gpt4o_individual(api_key, all_rows, RESULTS_DIR / "helios_labels_gpt4o.jsonl", q_meta, seed="helios-20261206")


# ---------------------------------------------------------------------------
# Statistical Analysis & Offline Verification ($0)
# ---------------------------------------------------------------------------

def has_no_duplicate_batch_questions(kimi_rows: list[dict[str, Any]]) -> bool:
    pos = 0
    while pos < len(kimi_rows):
        bidx = kimi_rows[pos].get("batch_index")
        j = pos
        while j < len(kimi_rows) and kimi_rows[j].get("batch_index") == bidx:
            j += 1
        qids = [r["question_id"] for r in kimi_rows[pos:j]]
        if len(qids) != len(set(qids)):
            return False
        pos = j
    return True


def analyze_study(
    study_name: str,
    arms: list[str],
    declared_tests: list[tuple[str, str, str]],
    hyp_path: Path,
    kimi_path: Path,
    gpt4o_path: Path,
    comp_path: Path,
    expected_q_count: int,
    *,
    secondary_tests: list[tuple[str, str, str]] | None = None,
    allowed_qids: set[str] | None = None,
) -> dict[str, Any]:
    hyps = [json.loads(ln) for ln in hyp_path.read_text(encoding="utf-8").splitlines() if ln.strip()]
    kimi_rows = [json.loads(ln) for ln in kimi_path.read_text(encoding="utf-8").splitlines() if ln.strip()]
    gpt4o_rows = [json.loads(ln) for ln in gpt4o_path.read_text(encoding="utf-8").splitlines() if ln.strip()]
    kimi_map = {r["key"]: (1 if r["label"] else 0) for r in kimi_rows}
    gpt4o_map = {r["key"]: (1 if r["label"] else 0) for r in gpt4o_rows}
    comp_meta = json.loads(comp_path.read_text(encoding="utf-8"))

    by_arm_q: dict[str, dict[str, dict[str, Any]]] = {a: {} for a in arms}
    q_cats: dict[str, str] = {}
    seen_hyp_keys: set[str] = set()
    for h in hyps:
        if h["arm"] not in by_arm_q:
            continue
        seen_hyp_keys.add(h["key"])
        by_arm_q[h["arm"]][h["question_id"]] = h
        q_cats[h["question_id"]] = h["category"]

    all_qids = sorted(q_cats.keys())
    assert len(all_qids) == expected_q_count, f"{study_name}: expected {expected_q_count} questions, got {len(all_qids)}"

    # Inter-judge reliability across all arms & questions
    vec_kimi, vec_gpt4o, vec_det = [], [], []
    for a in arms:
        for qid in all_qids:
            k = f"{a}|{qid}"
            assert k in kimi_map and k in gpt4o_map and qid in by_arm_q[a], f"missing row {k}"
            assert by_arm_q[a][qid]["answer"].strip() != "", f"empty answer on {k}"
            vec_kimi.append(kimi_map[k])
            vec_gpt4o.append(gpt4o_map[k])
            vec_det.append(1 if by_arm_q[a][qid]["det_pass"] else 0)

    kappa_kimi_gpt4o = cohens_kappa(vec_kimi, vec_gpt4o)
    kappa_kimi_det = cohens_kappa(vec_kimi, vec_det)
    agree_kimi_gpt4o = round(sum(1 for x, y in zip(vec_kimi, vec_gpt4o) if x == y) / len(vec_kimi), 4)

    arm_summaries: dict[str, Any] = {}
    categories = sorted(set(q_cats.values()))
    by_category_kimi: dict[str, dict[str, Any]] = {}
    for cat in categories:
        cat_qs = [q for q in all_qids if q_cats[q] == cat]
        by_category_kimi[cat] = {"n": len(cat_qs)}
        for a in arms:
            hits = sum(kimi_map[f"{a}|{q}"] for q in cat_qs)
            by_category_kimi[cat][a] = {"hits": hits, "acc": round(hits / len(cat_qs), 4)}

    for a in arms:
        rows_a = [by_arm_q[a][q] for q in all_qids]
        k_hits = sum(kimi_map[f"{a}|{q}"] for q in all_qids)
        g_hits = sum(gpt4o_map[f"{a}|{q}"] for q in all_qids)
        c_hits = sum(1 for q in all_qids if kimi_map[f"{a}|{q}"] == 1 and gpt4o_map[f"{a}|{q}"] == 1)
        d_hits = sum(1 for r in rows_a if r["det_pass"])
        n = len(all_qids)
        tot_in = sum(r["input_tokens"] for r in rows_a)
        tot_cached = sum(r["cached_tokens"] for r in rows_a)
        tot_out = sum(r["output_tokens"] for r in rows_a)
        tot_usd = round(sum(r["usd"] for r in rows_a), 4)
        recall_qs = sum(1 for r in rows_a if r["calls"] > 1 or len(r["ops_used"]) > 0)
        sql_ops = sum(sum(1 for op in r["ops_used"] if op.startswith("sql:")) for r in rows_a)
        arm_summaries[a] = {
            "n": n,
            "kimi_hits": k_hits,
            "kimi_accuracy": round(k_hits / n, 4),
            "gpt4o_hits": g_hits,
            "gpt4o_accuracy": round(g_hits / n, 4),
            "consensus_hits": c_hits,
            "consensus_accuracy": round(c_hits / n, 4),
            "det_hits": d_hits,
            "det_accuracy": round(d_hits / n, 4),
            "mean_input_tokens": round(tot_in / n, 1),
            "mean_cached_tokens": round(tot_cached / n, 1),
            "mean_output_tokens": round(tot_out / n, 1),
            "mean_calls": round(sum(r["calls"] for r in rows_a) / n, 2),
            "mean_wall_ms": round(sum(r["wall_ms"] for r in rows_a) / n, 1),
            "reader_usd_total": tot_usd,
            "write_input_tokens": comp_meta["write_input_tokens"] if a == "compacted_llm" else 0,
            "write_output_tokens": comp_meta["write_output_tokens"] if a == "compacted_llm" else 0,
            "write_usd": comp_meta["write_usd"] if a == "compacted_llm" else 0.0,
            "questions_using_recall_or_tools": recall_qs,
            "sql_queries_executed": sql_ops,
        }

    def eval_contrast(tid: str, arm_a: str, arm_b: str, label_map: dict[str, int]) -> dict[str, Any]:
        diffs = [label_map[f"{arm_a}|{q}"] - label_map[f"{arm_b}|{q}"] for q in all_qids]
        only_a = sum(1 for d in diffs if d > 0)
        only_b = sum(1 for d in diffs if d < 0)
        ties = sum(1 for d in diffs if d == 0)
        ci_lo, ci_hi = paired_bootstrap_ci(diffs)
        raw_p = exact_mcnemar_two_sided(only_a, only_b)
        return {
            "id": tid,
            "arm_a": arm_a,
            "arm_b": arm_b,
            "n": len(all_qids),
            "only_a": only_a,
            "only_b": only_b,
            "ties": ties,
            "net_wins": only_a - only_b,
            "diff": round(sum(diffs) / len(all_qids), 4),
            "ci95": [ci_lo, ci_hi],
            "p_mcnemar": raw_p,
        }

    tests_kimi = [eval_contrast(tid, a, b, kimi_map) for tid, a, b in declared_tests]
    holm_p = holm_bonferroni([t["p_mcnemar"] for t in tests_kimi])
    for t, hp in zip(tests_kimi, holm_p):
        t["p_holm"] = hp
        t["significant_005"] = hp < 0.05 and t["diff"] > 0

    tests_gpt4o = [eval_contrast(tid, a, b, gpt4o_map) for tid, a, b in declared_tests]
    holm_g = holm_bonferroni([t["p_mcnemar"] for t in tests_gpt4o])
    for t, hp in zip(tests_gpt4o, holm_g):
        t["p_holm"] = hp

    sec_tests = secondary_tests or []
    sec_kimi = [eval_contrast(tid, a, b, kimi_map) for tid, a, b in sec_tests]
    sec_gpt4o = [eval_contrast(tid, a, b, gpt4o_map) for tid, a, b in sec_tests]

    expected_total = len(arms) * expected_q_count
    active_hyps = [h for h in hyps if h["arm"] in by_arm_q]
    active_kimi = [r for r in kimi_rows if r["key"].split("|", 1)[0] in by_arm_q]
    active_gpt4o = [r for r in gpt4o_rows if r["key"].split("|", 1)[0] in by_arm_q]
    trust = {
        "none_le_005": (
            arm_summaries["none"]["kimi_accuracy"] <= 0.05
            and arm_summaries["none"]["gpt4o_accuracy"] <= 0.05
        ),
        "zero_dropped_answers": (
            len(active_hyps) == expected_total
            and len(seen_hyp_keys) == expected_total
            and len(active_kimi) == expected_total
            and len({r["key"] for r in active_kimi}) == expected_total
            and len(active_gpt4o) == expected_total
            and len({r["key"] for r in active_gpt4o}) == expected_total
        ),
        "judge_kappa_ge_080": kappa_kimi_gpt4o >= 0.80,
        "zero_dev_leakage": allowed_qids is None or set(all_qids) == allowed_qids,
        "zero_duplicate_questions_per_judge_batch": has_no_duplicate_batch_questions(active_kimi),
    }

    return {
        "study": study_name,
        "questions": expected_q_count,
        "total_answers": len(active_hyps),
        "reader_model": READER_MODEL,
        "primary_judge": JUDGE_KIMI_MODEL,
        "secondary_judge": JUDGE_GPT4O_MODEL,
        "inter_judge_agreement": agree_kimi_gpt4o,
        "cohens_kappa_kimi_vs_gpt4o": kappa_kimi_gpt4o,
        "cohens_kappa_kimi_vs_deterministic": kappa_kimi_det,
        "trust_gates": trust,
        "all_trust_gates_passed": all(trust.values()),
        "compaction_write_telemetry": {
            k: comp_meta[k]
            for k in ("windows_compacted", "write_input_tokens", "write_output_tokens", "write_usd", "write_wall_ms")
        },
        "arms": arm_summaries,
        "declared_tests_primary_kimi": tests_kimi,
        "declared_tests_secondary_gpt4o": tests_gpt4o,
        "secondary_contrasts_primary_kimi": sec_kimi,
        "secondary_contrasts_secondary_gpt4o": sec_gpt4o,
        "by_category_primary_kimi": by_category_kimi,
    }


def analyze_all(*, write_output: bool = True) -> dict[str, Any]:
    _, all_chronos_probes, chronos_held_out, _ = build_chronos_heldout_questions()
    held_ids = {q["id"] for q in chronos_held_out}
    dev_ids = {p["id"] for p in all_chronos_probes if p["id"] not in held_ids}
    assert len(held_ids) == 60 and len(dev_ids) == 120 and held_ids.isdisjoint(dev_ids)
    _, _, helios_qs, _ = build_helios_questions()
    helios_ids = {q["id"] for q in helios_qs}

    chronos = analyze_study(
        "chronos-180-heldout-60",
        CHRONOS_ARMS,
        CHRONOS_DECLARED_TESTS,
        RESULTS_DIR / "chronos_hypotheses.jsonl",
        RESULTS_DIR / "chronos_labels_kimi.jsonl",
        RESULTS_DIR / "chronos_labels_gpt4o.jsonl",
        RESULTS_DIR / "chronos_compacted_summary.json",
        expected_q_count=60,
        secondary_tests=CHRONOS_SECONDARY_TESTS,
        allowed_qids=held_ids,
    )
    helios = analyze_study(
        "helios-120-preregistered-40",
        HELIOS_ARMS,
        HELIOS_DECLARED_TESTS,
        RESULTS_DIR / "helios_hypotheses.jsonl",
        RESULTS_DIR / "helios_labels_kimi.jsonl",
        RESULTS_DIR / "helios_labels_gpt4o.jsonl",
        RESULTS_DIR / "helios_compacted_summary.json",
        expected_q_count=40,
        secondary_tests=HELIOS_SECONDARY_TESTS,
        allowed_qids=helios_ids,
    )
    combined = {"chronos_180": chronos, "helios_120": helios}
    analysis_path = RESULTS_DIR / "analysis.json"
    if write_output:
        analysis_path.write_text(json.dumps(combined, indent=2) + "\n", encoding="utf-8")
    elif analysis_path.exists():
        committed = json.loads(analysis_path.read_text(encoding="utf-8"))
        assert committed == combined, "recomputed analysis diverges from committed results/analysis.json"
    return combined


def print_summary(combined: dict[str, Any]) -> None:
    for key, title in [("chronos_180", "Study 1: Chronos-180 Locked Blind Held-Out (N=60)"), ("helios_120", "Study 2: Helios-120 Pre-Registered Public Benchmark (N=40)")]:
        st = combined[key]
        print(f"\n=== {title} ===")
        print(
            f"Reader: {st['reader_model']} | Judges: {st['primary_judge']} & {st['secondary_judge']} "
            f"(agree={st['inter_judge_agreement']:.3f}, kappa={st['cohens_kappa_kimi_vs_gpt4o']:.3f}) | "
            f"Trust={st['all_trust_gates_passed']}"
        )
        print(f"{'Arm':<18} {'KimiAcc':>8} {'GPT4oAcc':>9} {'DetAcc':>8} {'InTok':>8} {'Calls':>6} {'WriteTok':>9}")
        print("-" * 72)
        for arm, row in st["arms"].items():
            wtok = row["write_input_tokens"] + row["write_output_tokens"]
            print(
                f"{arm:<18} {row['kimi_accuracy']:>8.3f} {row['gpt4o_accuracy']:>9.3f} "
                f"{row['det_accuracy']:>8.3f} {row['mean_input_tokens']:>8.0f} {row['mean_calls']:>6.2f} {wtok:>9d}"
            )
        print("\nDeclared Contrasts (Primary Blind Cross-Family Judge, Holm-Bonferroni):")
        for t in st["declared_tests_primary_kimi"]:
            print(
                f"  {t['id']} {t['arm_a']} vs {t['arm_b']}: "
                f"{t['only_a']}W/{t['only_b']}L/{t['ties']}T, diff={t['diff']:+.3f} "
                f"CI95=[{t['ci95'][0]:+.3f}, {t['ci95'][1]:+.3f}], p={t['p_mcnemar']:.3e}, p_Holm={t['p_holm']:.3e}"
            )


        if st.get("secondary_contrasts_primary_kimi"):
            print("\nSecondary / Sensitivity Contrasts (Primary Blind Cross-Family Judge):")
            for t in st["secondary_contrasts_primary_kimi"]:
                print(
                    f"  {t['id']} {t['arm_a']} vs {t['arm_b']}: "
                    f"{t['only_a']}W/{t['only_b']}L/{t['ties']}T, diff={t['diff']:+.3f} "
                    f"CI95=[{t['ci95'][0]:+.3f}, {t['ci95'][1]:+.3f}], p={t['p_mcnemar']:.3e}"
                )


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--cx", type=Path, default=Path("./bin/cx"))
    ap.add_argument("--verify-results", action="store_true", help="Recompute all scores, kappa, CIs, and Holm p-values from committed results ($0)")
    ap.add_argument("--study", choices=["all", "chronos", "helios"], default="all")
    ap.add_argument("--yes-spend-credits", action="store_true")
    args = ap.parse_args()

    if args.verify_results:
        combined = analyze_all(write_output=False)
        print_summary(combined)
        if not (combined["chronos_180"]["all_trust_gates_passed"] and combined["helios_120"]["all_trust_gates_passed"]):
            print("ERROR: one or more mandatory trust gates failed!", file=sys.stderr)
            return 1
        return 0

    if not args.yes_spend_credits:
        raise SystemExit("Refusing to make live model calls without --yes-spend-credits (use --verify-results for $0 check).")

    if not args.cx.exists():
        raise SystemExit(f"cx binary not found at {args.cx}; run `go build -o bin/cx ./cmd/cx`")

    api_key = load_openai_key()
    if args.study in ("all", "chronos"):
        run_study_chronos(args.cx.resolve(), api_key)
    if args.study in ("all", "helios"):
        run_study_helios(args.cx.resolve(), api_key)

    combined = analyze_all()
    print_summary(combined)
    if not (combined["chronos_180"]["all_trust_gates_passed"] and combined["helios_120"]["all_trust_gates_passed"]):
        print("ERROR: one or more mandatory trust gates failed!", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
