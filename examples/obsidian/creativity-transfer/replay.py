"""Replay the archived production trace experiment without a model or data download."""
import argparse
import gzip
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

import analyze
import twitter_data

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
PROTOCOL_HASH = "8f69ab525a935e94fa7c12abc8ee2f07ff44e0704e8670431f544d1e353aca35"
ARCHIVE_HASH = "b501cb350a5667895d9d3fc5e6a04409bdcfb50f56014fccd6bf6235d56a0686"


def verified_digest(path, expected):
    if hashlib.sha256(path.read_bytes()).hexdigest() != expected:
        raise ValueError(f"digest mismatch for {path.name}")


def replay(evaluator):
    verified_digest(HERE / "protocol.md", PROTOCOL_HASH)
    archive = HERE / "twitter-prefixes.tar.gz"
    verified_digest(archive, ARCHIVE_HASH)
    with tempfile.TemporaryDirectory(prefix="cx-cache-transfer-") as workdir:
        work = Path(workdir)
        if evaluator is None:
            evaluator = work / "cache-eval"
            subprocess.run(["go", "build", "-o", str(evaluator), "./examples/obsidian/creativity-transfer/eval"],
                           cwd=ROOT, check=True)
        traces = work / "traces"
        traces.mkdir()
        twitter_data.unpack(archive, traces)
        policy_file = work / "policies.json"
        policies, _ = analyze.frozen_designs()
        analyze.write(policy_file, policies)
        hits = work / "hits.json"
        with hits.open("wb") as output:
            subprocess.run([str(evaluator), "-traces", str(traces), "-policies", str(policy_file)],
                           stdout=output, check=True)
        if json.loads(gzip.decompress((HERE / "hits.json.gz").read_bytes())) != analyze.read(hits):
            raise ValueError("replay hit counts differ from the recorded experiment")
        result = work / "results.json"
        subprocess.run([sys.executable, str(HERE / "analyze.py"), "score", str(hits),
                        str(traces / "manifest.json"), str(result)], check=True)
        if analyze.read(result) != analyze.read(HERE / "results.json"):
            raise ValueError("paired analysis differs from the recorded experiment")
    print("Verified 80 frozen designs and both baselines on 54 production traces at both capacities.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--evaluator", type=Path, help="existing Go evaluator binary")
    args = parser.parse_args()
    replay(args.evaluator.resolve() if args.evaluator else None)
