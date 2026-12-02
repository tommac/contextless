#!/bin/sh
# Invoke from the original ContextlessAI history with the adjacent adapter.py.
set -eu
adapter=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)/adapter.py
engine=04e171c3a8b80160179ceb84042c23eda2d7d7cb
scripts=12acb1361871495a3754a3962b0ecca2e60c852a
for rev in "$engine" "$scripts"; do
  if ! git cat-file -e "$rev^{commit}" 2>/dev/null; then
    echo "Historical LoCoMo replay requires original-history commit $rev. The fresh public history omits it." >&2
    exit 1
  fi
done

work=${1:-$(mktemp -d)}
mkdir -p "$work"
work=$(CDPATH= cd -- "$work" && pwd)
src=$(mktemp -d "$work/locomo-src.XXXXXXXX")
trap 'rm -rf "$src"' 0
trap 'exit 1' HUP INT TERM
longmem=docs/experiments/longmem
mkdir -p "$src/module/$longmem" "$src/frozen"
git archive -o "$src/engine.tar" "$engine" go.mod go.sum internal
tar -xf "$src/engine.tar" -C "$src/module"
git archive -o "$src/scripts.tar" "$scripts" "$longmem"
tar -xf "$src/scripts.tar" -C "$src/frozen"

release=3eb6f2c585f5e1699204e3c3bdf7adc5c28cb376
repo=https://raw.githubusercontent.com/snap-research/locomo
if [ ! -f "$work/locomo10.json" ]; then
  curl -fsSL --retry 2 "$repo/$release/data/locomo10.json" -o "$src/locomo10.download"
  mv "$src/locomo10.download" "$work/locomo10.json"
fi
python3 "$adapter" prepare "$work/locomo10.json" "$src/frozen/$longmem/main.go" "$work/input.json" "$src/module/$longmem/main.go"
(cd "$src/module" && go run "./$longmem" -data "$work/input.json" > "$work/ranks.jsonl")
python3 "$adapter" score "$work/locomo10.json" "$src/frozen/$longmem" "$work/ranks.jsonl" "$work/cases.json" "$work/results.json"
echo "Saved $work/results.json and $work/cases.json"
