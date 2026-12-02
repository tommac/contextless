"""Reproduce the no-edge experiment on IANA release announcements. Python 3.9+, make and C."""
import argparse
from contextlib import closing
from datetime import datetime, timezone
from hashlib import sha256
from io import BytesIO
import json
from pathlib import Path
import re
import sqlite3
import subprocess
import tarfile
import tempfile
import unicodedata
from urllib.request import urlopen
from zoneinfo import ZoneInfo

HERE = Path(__file__).resolve().parent
RELEASES = ("2024a", "2024b", "2025a", "2025b", "2025c")
LATER_RELEASES = ("2025c", "2026a", "2026b", "2026c", "2026d", "2026e", "2026f")
LATER_PROTOCOL_SHA = "475aa32736574f76b96e7cb11b2176ae8391f2c83c76fcd4cb48dfbf447a6cc8"
REGIONS = ("africa", "antarctica", "asia", "australasia", "europe", "northamerica",
           "southamerica", "etcetera", "factory", "backward")
STOP = set("about after again all also and are before being but can changes could did does for from had has have into its may more new now old one only other our out over than that the their them then there these they this those through under until use used uses using was were what when where which who will with without would year years".split())
LIMIT = 4096
METHODS = ("bm25", "old-names", "review-all")
PROTOCOL_SHA = "6cdf677f6466eafc9d95d606ff7410e24e7cbef9bbda039288c60205ca3469ce"


def digest(value):
    return sha256(value).hexdigest()


def encoded(obj):
    return json.dumps(obj, separators=(",", ":"), ensure_ascii=False, sort_keys=True).encode()


def norm(text):
    text = unicodedata.normalize("NFKD", text.casefold())
    text = "".join(ch for ch in text if not unicodedata.combining(ch))
    return " ".join(re.findall(r"[^\W_]+", text, re.UNICODE))


def archives(cache, evidence_dir):
    cache.mkdir(parents=True, exist_ok=True)
    for name, expected in json.loads((evidence_dir / "sources.json").read_text()).items():
        path = cache / name
        if not path.exists():
            with urlopen("https://data.iana.org/time-zones/releases/" + name, timeout=45) as response:
                data = response.read()
            if digest(data) != expected:
                raise ValueError("download digest mismatch for " + name)
            path.write_bytes(data)
        if digest(path.read_bytes()) != expected:
            raise ValueError("cached digest mismatch for " + name)


def read_member(archive, name):
    with tarfile.open(archive, "r:gz") as tar:
        with tar.extractfile(name) as stream:
            return stream.read().decode()


def bulletin(cache, release):
    archive = cache / ("tzdata%s.tar.gz" % release)
    if read_member(archive, "version").strip() != release:
        raise ValueError("tarball version mismatch for " + release)
    # The 2026b tarball labels its top NEWS entry 2026a. Select the top release
    # section of each version-checked original archive, retaining its exact text.
    news = read_member(archive, "NEWS")
    match = re.search(r"^Release [^ ]+ - (\d{4}-\d\d-\d\d).*?(?=^Release |\Z)", news,
                      re.MULTILINE | re.DOTALL)
    if not match:
        raise ValueError("missing release header for " + release)
    return match.group(0), datetime.strptime(match.group(1), "%Y-%m-%d")


def inventory(archive):
    countries = {}
    locations = {}
    links = {}
    canonical = set()
    with tarfile.open(archive, "r:gz") as tar:
        def lines(name):
            with tar.extractfile(name) as s:
                return s.read().decode().splitlines()
        for line in lines("iso3166.tab"):
            if line and not line.startswith("#"):
                code, name = line.split("\t", 1)
                countries[code] = name
        for name in REGIONS:
            for line in lines(name):
                f = line.partition("#")[0].split()
                if f[:1] == ["Zone"]:
                    canonical.add(f[1])
                elif f[:1] == ["Link"]:
                    links[f[2]] = f[1]
        for line in lines("zone.tab"):
            if line and not line.startswith("#"):
                fields = line.split("\t")
                code, _, zone = fields[:3]
                if zone in canonical:
                    locations[zone] = {"country": countries[code], "comment": " ".join(fields[3:]),
                                       "aliases": [zone]}
    for link in sorted(links):
        target = links[link]
        seen = {link}
        while target in links and target not in seen:
            seen.add(target)
            target = links[target]
        if target in locations:
            locations[target]["aliases"].append(link)
    return locations


def rankings(locations, news):
    fts_words = sorted({word for word in norm(news).split() if len(word) >= 3 and word not in STOP})
    announcement = " " + norm(news) + " "
    geo = []
    with closing(sqlite3.connect(":memory:")) as db:
        db.execute("CREATE VIRTUAL TABLE notes USING fts5(zone UNINDEXED,body,tokenize='unicode61')")
        for zone, meta in sorted(locations.items()):
            paths = set(map(norm, meta["aliases"]))
            cities = {norm(name.rsplit("/", 1)[-1]) for name in meta["aliases"]}
            country = norm(meta["country"])
            body = " ".join([*sorted(paths), *sorted(cities), country, norm(meta["comment"])])
            db.execute("INSERT INTO notes VALUES (?,?)", (zone, body))
            weight = max((score for score, names in ((3, paths), (2, cities), (1, {country}))
                          if any(" " + n + " " in announcement for n in names)), default=0)
            if weight:
                geo.append((-weight, zone))
        query = " OR ".join('"' + word + '"' for word in fts_words)
        hits = db.execute("SELECT zone FROM notes WHERE notes MATCH ? ORDER BY rank, zone", (query,)) if query else []
        bm25 = [z for z, in hits]
    return {"bm25": bm25, "old-names": [z for _, z in sorted(geo)],
            "review-all": sorted(locations, key=lambda z: digest(z.encode()))}


def referral(zone, meta):
    return encoded({"zone": zone, "country": meta["country"], "schedule": "fixed-noons-v1"}) + b"\n"


def pack(candidates, locations, budget=LIMIT):
    used = 0
    selected = []
    for zone in candidates:
        size = len(referral(zone, locations[zone]))
        if used + size > budget:
            break
        used += size
        selected.append(zone)
    return selected, used


def schedule(released):
    forward = []
    for n in range(1, 19):
        year, month = divmod(released.year * 12 + released.month - 1 + n, 12)
        forward.append(datetime(year, month + 1, 15, 12))
    past = [datetime(year, month, 15, 12) for year in range(1900, released.year) for month in (1, 4, 7, 10)]
    return [("future", t) for t in forward] + [("historical", t) for t in past]


def verified_times(oldbytes, newbytes, timeline):
    old = ZoneInfo.from_file(BytesIO(oldbytes))
    new = ZoneInfo.from_file(BytesIO(newbytes))
    counts = {"future": 0, "historical": 0}
    first, skipped = {}, 0
    for era, local in timeline:
        a, b = local.replace(tzinfo=old, fold=0), local.replace(tzinfo=new, fold=0)
        ua, ub = a.astimezone(timezone.utc), b.astimezone(timezone.utc)
        if ua.astimezone(old).replace(tzinfo=None) != local or ub.astimezone(new).replace(tzinfo=None) != local:
            skipped += 1
            continue
        if ua != ub:
            counts[era] += 1
            if era not in first:
                first[era] = [local.isoformat(), ua.isoformat(), ub.isoformat()]
    return counts, first, skipped


def compile_all(cache, root, releases):
    build = root / "zic-build"
    build.mkdir()
    # All archive bytes were authenticated against sources.json. Only ordinary flat
    # source files are needed to build zic. Nested files and links are unnecessary.
    for archive in ("tzcode2025c.tar.gz", "tzdata2025c.tar.gz"):
        with tarfile.open(cache / archive, "r:gz") as tar:
            for member in tar:
                if member.isfile() and member.name == Path(member.name).name:
                    with tar.extractfile(member) as f:
                        (build / member.name).write_bytes(f.read())
    subprocess.run(["make", "zic"], cwd=build, check=True, stdout=subprocess.DEVNULL)
    zic = str(build / "zic")
    for release in releases:
        src, out = root / ("src-" + release), root / release
        src.mkdir()
        out.mkdir()
        with tarfile.open(cache / ("tzdata%s.tar.gz" % release), "r:gz") as tar:
            for name in REGIONS:
                with tar.extractfile(name) as f:
                    (src / name).write_bytes(f.read())
        subprocess.run([zic, "-d", str(out), *REGIONS], cwd=src, check=True)
    return subprocess.check_output([zic, "--version"], text=True).strip()


def run(cache, output, confirmation=False):
    evidence_dir = HERE / "confirmation" if confirmation else HERE
    releases = LATER_RELEASES if confirmation else RELEASES
    protocol_sha = LATER_PROTOCOL_SHA if confirmation else PROTOCOL_SHA
    methods = (*METHODS, "names-then-bm25") if confirmation else METHODS
    if digest((evidence_dir / "protocol.md").read_bytes()) != protocol_sha:
        raise ValueError("the protocol has changed")
    archives(cache, evidence_dir)
    output.mkdir(parents=True, exist_ok=True)
    old_metadata, dates, sealed = {}, {}, {}
    for old, new in zip(releases, releases[1:]):
        news, dates[new] = bulletin(cache, new)
        locs = inventory(cache / ("tzdata%s.tar.gz" % old))
        old_metadata[new] = locs
        orders = rankings(locs, news)
        if confirmation:
            orders["names-then-bm25"] = list(dict.fromkeys(orders["old-names"] + orders["bm25"]))
        sealed[new] = {"old": old, "bulletin_sha256": digest(news.encode()), "bulletin_bytes": len(news.encode()),
                       "ordered": orders, "packed": {m: pack(orders[m], locs)[0] for m in methods}}
    # Do not access compiled new rules, gold changes, or new zone inventory before this seal.
    sealed_bytes = encoded(sealed) + b"\n"
    (output / "rankings.json").write_bytes(sealed_bytes)
    results = {"protocol_sha256": protocol_sha, "rankings_sha256": digest(sealed_bytes), "releases": {}}
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        results["compiler"] = compile_all(cache, root, releases)
        for old, new in zip(releases, releases[1:]):
            old_locs = old_metadata[new]
            new_locs = inventory(cache / ("tzdata%s.tar.gz" % new))
            eligible = old_locs.keys() & new_locs.keys()
            timeline = schedule(dates[new])
            def verify(chosen):
                changes = {}
                volume = skips = opens = checked = 0
                for zone in chosen:
                    if zone not in eligible:
                        continue
                    a, b = (root / old / zone).read_bytes(), (root / new / zone).read_bytes()
                    opens += 2
                    volume += len(a) + len(b)
                    counts, samples, invalid = verified_times(a, b, timeline)
                    skips += invalid
                    checked += len(timeline)
                    if any(counts.values()):
                        changes[zone] = {"changed": counts, "first": samples}
                return changes, {"locations": opens // 2, "tzif_opens": opens, "tzif_bytes": volume,
                                 "local_noons_checked": checked, "nonexistent_excluded": skips}
            gold, oracle = verify(sorted(eligible))
            rows = {}
            for method in methods:
                order = sealed[new]["ordered"][method]
                chosen, size = pack(order, old_locs)
                assert chosen == sealed[new]["packed"][method]
                found, cost = verify(chosen)
                assert found == {z: gold[z] for z in chosen if z in gold}
                rows[method] = {"ranked": len(order), "packed": len(chosen), "packet_bytes": size,
                    "confirmed_unchanged": cost["locations"] - len(found), "cost": cost}
                for stage, ids in (("before_ceiling", order), ("after_ceiling", chosen)):
                    misses = sorted(gold.keys() - set(ids))
                    hits = sorted(gold.keys() & set(ids))
                    rows[method][stage] = {"changed_locations_found": len(hits), "missed_locations": misses,
                        "appointments_found": {era: sum(gold[z]["changed"][era] for z in hits) for era in ("future", "historical")},
                        "appointments_missed": {era: sum(gold[z]["changed"][era] for z in misses) for era in ("future", "historical")}}
            results["releases"][new] = {"old": old, "bulletin_date": dates[new].date().isoformat(),
                "bulletin_bytes": sealed[new]["bulletin_bytes"], "eligible": len(eligible), "removed": sorted(old_locs.keys()-eligible),
                "new_locations": sorted(new_locs.keys()-eligible), "full_scan_cost": oracle,
                "dates_per_location": len(timeline), "gold": gold, "methods": rows}
    (output / "results.json").write_text(json.dumps(results, indent=2, sort_keys=True) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cache", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--confirmation", action="store_true", help="run separately frozen six-transition 2026 cohort")
    args = parser.parse_args()
    run(args.cache.resolve(), args.out.resolve(), args.confirmation)
