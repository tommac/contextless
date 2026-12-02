#!/usr/bin/env python3
"""Fetch and project a fixed production trace cohort, or unpack the recorded cohort offline."""

import argparse
import concurrent.futures
import datetime as dt
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import shutil
import struct
import subprocess
import tarfile
import time
import urllib.error
import urllib.request

BASE = "https://cache-datasets.s3.amazonaws.com/cache_dataset_oracleGeneral/2020_twitter"
REQUESTS = 30_000
CLUSTERS = range(1, 55)
RECORD = struct.Struct("<IQIq")
DENSE_ID = struct.Struct("<I")
RANGE = re.compile(r"bytes 0-(\d+)/(\d+)")
NOTICE = """Twitter Twemcache production trace excerpts, March 2020
Original research: Juncheng Yang, Yao Yue, and K. V. Rashmi,
A large scale analysis of hundreds of in-memory cache clusters at Twitter (OSDI 2020).
https://www.usenix.org/conference/osdi20/presentation/yang
Converted trace collection: Juncheng Yang and CacheMon,
https://github.com/cacheMon/cache_dataset
Creative Commons Attribution 4.0 International:
https://creativecommons.org/licenses/by/4.0/

This derivative retains the first 30,000 object-access identifiers from each
available numbered sample10 trace. ContextlessAI renumbered the objects within
each trace by order of first appearance. Times, sizes and future-access fields
are omitted from the binary streams. The manifest identifies the sources and
transformations. The project code has its own license.
"""


def digest(data):
    return hashlib.sha256(data).hexdigest()


def prefix(url, limit, expected_etag):
    headers = {"Range": f"bytes=0-{limit-1}", "Accept-Encoding": "identity"}
    if expected_etag:
        headers["If-Match"] = expected_etag
    for attempt in range(3):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers=headers), timeout=25) as r:
                match = RANGE.fullmatch(r.headers.get("Content-Range", ""))
                if r.status != 206 or not match:
                    raise ValueError("server did not return requested byte range")
                last, total = map(int, match.groups())
                if last + 1 != min(limit, total) or int(r.headers["Content-Length"]) != last + 1:
                    raise ValueError("inconsistent range length")
                payload = r.read(last + 2)
                if len(payload) != last + 1:
                    raise ValueError("short ranged response")
                etag = r.headers["ETag"]
                if not etag or (expected_etag and expected_etag != etag):
                    raise ValueError("remote object changed during acquisition")
                return payload, total, etag, r.headers.get("Last-Modified")
        except urllib.error.HTTPError as e:
            if e.code not in (429, 500, 502, 503, 504) or attempt == 2:
                raise
        except (TimeoutError, urllib.error.URLError) as e:
            if attempt == 2:
                raise
        time.sleep(2 ** attempt)


def acquire(cluster, out, zstd):
    name = f"cluster{cluster:02d}.bin"
    url = f"{BASE}/cluster{cluster}.oracleGeneral.sample10.zst"
    needed = REQUESTS * RECORD.size
    etag = None
    # A bounded prefix permits real production data without a multi-GB download.
    # The zstd CLI may emit complete records even when it stops inside its last frame.
    for width in (256 << 10, 512 << 10, 1 << 20, 2 << 20, 4 << 20):
        data, total, etag, modified = prefix(url, width, etag)
        process = subprocess.Popen([zstd, "-d", "-c"], stdin=subprocess.PIPE,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        raw, err = process.communicate(data, timeout=90)
        if process.returncode and not (len(data) < total and process.returncode == 1
                                       and b"premature end" in err.lower()):
            raise ValueError(f"unexpected zstd error {process.returncode}: {err[:200]!r}")
        if len(raw) >= needed:
            break
        if len(data) == total:
            raise ValueError(f"source has only {len(raw) // RECORD.size} complete records")
    else:
        raise ValueError("fixed maximum byte range exhausted")
    records = raw[:needed]
    identifiers = {}
    dense = bytearray(REQUESTS * DENSE_ID.size)
    first_time = last_time = None
    zero_size = zero_key = 0
    for row, (timestamp, obj, size, _) in enumerate(RECORD.iter_unpack(records)):
        if first_time is None:
            first_time = timestamp
        if last_time is not None and timestamp < last_time:
            raise ValueError(f"timestamp order inversion at record {row}")
        last_time = timestamp
        zero_size += size == 0
        zero_key += obj == 0
        remapped = identifiers.setdefault(obj, len(identifiers) + 1)
        DENSE_ID.pack_into(dense, row * DENSE_ID.size, remapped)
    (out / name).write_bytes(dense)
    return {"cluster": cluster, "file": name, "requests": REQUESTS,
            "objects": len(identifiers), "source_url": url, "source_length": total,
            "source_etag": etag, "source_last_modified": modified,
            "range_bytes": len(data), "range_sha256": digest(data),
            "first_timestamp": first_time, "last_timestamp": last_time,
            "zero_size_records": zero_size, "zero_id_records": zero_key,
            "raw_sha256": digest(records), "sha256": digest(dense)}


def put(tar, name, data):
    info = tarfile.TarInfo(name)
    info.size = len(data)
    info.mode = 0o644
    tar.addfile(info, io.BytesIO(data))


def pack(path, out, manifest):
    with path.open("xb") as f, gzip.GzipFile(filename="", fileobj=f, mode="wb", mtime=0) as gz:
        with tarfile.open(fileobj=gz, mode="w|", format=tarfile.USTAR_FORMAT) as tar:
            for name in ["NOTICE.txt", "manifest.json"] + [c["file"] for c in manifest["clusters"]]:
                put(tar, name, (out/name).read_bytes())


def fetch(out, archive):
    zstd = shutil.which("zstd")
    if not zstd:
        raise ValueError("fetch requires the zstd command")
    completed = []
    unavailable = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
        futures = {pool.submit(acquire, c, out, zstd): c for c in CLUSTERS}
        for future in concurrent.futures.as_completed(futures):
            c = futures[future]
            try:
                completed.append(future.result())
            except (OSError, ValueError, subprocess.SubprocessError) as exc:
                unavailable.append({"cluster": c, "error": str(exc)})
    manifest = {"schema": 1, "collection": "CacheMon Twitter 2020 sample10",
                "source_license": "CC BY 4.0", "acquired_utc": dt.datetime.now(dt.timezone.utc).isoformat(),
                "method": "First 30000 time-ordered accesses of each numbered trace 1 through 54; "
                          "all operations, zero IDs and zero sizes retained. Object IDs are mapped to 1-based "
                          "IDs by first appearance within each cluster. Each file is a sequence of "
                          "little-endian uint32 IDs with no header. Raw SHA-256 covers the first 30000 "
                          "24-byte oracleGeneral source records, including fields discarded by the transformation.",
                "clusters": sorted(completed, key=lambda c: c["cluster"]),
                "unavailable": sorted(unavailable, key=lambda c: c["cluster"])}
    (out/"manifest.json").write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n")
    (out/"NOTICE.txt").write_text(NOTICE)
    if archive:
        pack(archive, out, manifest)
    print(f"{len(completed)} traces available, {len(unavailable)} unavailable; see {out/'manifest.json'}")


def unpack(path, out):
    # Only read specific regular files with bounded sizes. Never extract an arbitrary pathname.
    with tarfile.open(path, "r:gz") as tar:
        def member(name, limit):
            info = tar.getmember(name)
            if not info.isfile() or info.size > limit:
                raise ValueError(f"unexpected archive member {name}")
            with tar.extractfile(info) as f:
                return f.read(limit + 1)
        raw = member("manifest.json", 100_000)
        data = json.loads(raw)
        seen = set()
        for item in data["clusters"]:
            c = item["cluster"]
            name = f"cluster{c:02d}.bin"
            if c not in CLUSTERS or c in seen or item["file"] != name:
                raise ValueError("invalid cluster identity")
            stream = member(name, REQUESTS * DENSE_ID.size)
            if len(stream) != REQUESTS * DENSE_ID.size or digest(stream) != item["sha256"]:
                raise ValueError(f"stream differs: {name}")
            (out/name).write_bytes(stream)
            seen.add(c)
        (out/"manifest.json").write_bytes(raw)
        (out/"NOTICE.txt").write_bytes(member("NOTICE.txt", 16 << 10))
    print(f"Verified {len(seen)} recorded traces in {out}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="mode", required=True)
    download = sub.add_parser("fetch")
    download.add_argument("directory", type=Path)
    download.add_argument("--pack", type=Path)
    replay = sub.add_parser("unpack")
    replay.add_argument("archive", type=Path)
    replay.add_argument("directory", type=Path)
    args = parser.parse_args()
    args.directory.mkdir(parents=True, exist_ok=True)
    if any(args.directory.iterdir()):
        parser.error("use a new or empty output directory")
    if args.mode == "fetch":
        fetch(args.directory, args.pack)
    else:
        unpack(args.archive, args.directory)


if __name__ == "__main__":
    main()
