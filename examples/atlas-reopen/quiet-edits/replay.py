"""Run the original frozen evaluator against the separately frozen follow-up material."""
from collections import Counter
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

if __name__ == "__main__":
    here = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="cx-atlas-panel-") as temp:
        stage = Path(temp)
        shutil.copy2(here.parent / "study.py", stage / "study.py")
        for name in ("protocol.md", "cases.json"):
            shutil.copy2(here / name, stage / name)
        command = [sys.executable, str(stage / "study.py"), *sys.argv[1:]]
        if sys.argv[1:2] == ["replay"]:
            report = json.loads(subprocess.check_output(command))
            for row in report["rows"] + report["decisions"]:
                row["paired"] = row.pop("omitted")
            report["decision_counts"] = Counter(
                ("paired" if d["paired"] else "filler") + ("_open" if d["requested"] else "_skip")
                for d in report["decisions"]
            )
            print(json.dumps(report, ensure_ascii=False, sort_keys=True, indent=2))
        else:
            subprocess.run(command, check=True)
