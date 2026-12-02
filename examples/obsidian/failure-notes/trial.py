"""Deterministic ranked-list simulator. No model or project note text enters scoring."""
import hashlib
import random
from statistics import mean

LANES = ("text", "thread", "reply", "value", "recent")
ARMS = ("success_failure", "two_successes", "no_notes")
REPEATS = 2
N_CASES = 96
TEXT = {"reserve": [], "weights": dict.fromkeys(LANES, 0)}
TEXT["weights"]["text"] = 1
EQUAL = {"reserve": [], "weights": dict.fromkeys(LANES, 1)}


def validate(proposal):
    if not isinstance(proposal, dict) or set(proposal) != {"specific", "broad", "prediction"}:
        return False
    if not isinstance(proposal["prediction"], str) or not 1 <= len(proposal["prediction"].split()) <= 80:
        return False
    for layout in ("specific", "broad"):
        rule = proposal[layout]
        if not isinstance(rule, dict) or set(rule) != {"reserve", "weights"}:
            return False
        lanes, weights = rule["reserve"], rule["weights"]
        if not isinstance(lanes, list) or len(lanes) > 2 or any(lane not in LANES for lane in lanes):
            return False
        if not isinstance(weights, dict) or set(weights) != set(LANES):
            return False
        if any(type(w) is not int or not 0 <= w <= 6 for w in weights.values()) or not any(weights.values()):
            return False
    return True


def cases(seed, brief):
    """Assign truth and trap first, then generate correlated rankings from noisy scores."""
    name, specialist, cap, _ = brief
    rng = random.Random(hashlib.sha256(f"{seed}|{name}".encode()).digest())
    # Each quarter is either a specific or broad request, with a useful or misleading specialist.
    # Increase the reliability of the specialist for specific queries; hold all other arms fixed.
    for i in range(N_CASES):
        layout = "specific" if i % 2 == 0 else "broad"
        trap = (i // 2) % 8 < ((2 + cap % 2) if layout == "specific" else (5 + cap % 2))
        ids = list(range(24))
        first, second, decoy = rng.sample(ids, 3)
        lexical_strength = {j: rng.uniform(-1.3, 1.3) for j in ids}
        rankings = {}
        for lane in LANES:
            scores = {j: rng.uniform(-1.1, 1.1) + lexical_strength[j] * (1 if lane == "text" else .32)
                      for j in ids}
            if lane == "text":
                scores[first] += rng.uniform(1.5, 3.5)
                scores[second] += rng.uniform(.8, 2.9) if trap else rng.uniform(0, 1.5)
                scores[decoy] += rng.uniform(0, 1.2)
            elif lane == specialist:
                scores[first] += rng.uniform(.4, 1.5)
                if trap:
                    scores[decoy] = max(scores.values()) + 1
                    scores[second] += rng.uniform(-1, .5)
                else:
                    scores[second] = max(scores.values()) + 1
            else:
                scores[first] += rng.uniform(0, 1.7)
                scores[second] += rng.uniform(.1, 1.8)
            rankings[lane] = sorted(ids, key=lambda j: (-scores[j], j))
        yield layout, rankings, {first, second}, decoy, trap


def select(rule, rankings, cap):
    chosen = []
    for lane in rule["reserve"]:
        chosen.append(next(j for j in rankings[lane] if j not in chosen))
    scores = dict.fromkeys(rankings["text"], 0.)
    for lane, ids in rankings.items():
        for rank, j in enumerate(ids, 1):
            scores[j] += rule["weights"][lane] / (2 + rank)
    for j in sorted(scores, key=lambda j: (-scores[j], j)):
        if j not in chosen:
            chosen.append(j)
            if len(chosen) == cap:
                break
    return set(chosen)


def score_policy(proposal, cases_for_brief, cap):
    valid = validate(proposal)
    n_complete = n_repeated = n_traps = 0
    for layout, rankings, gold, decoy, trap in cases_for_brief:
        chosen = select(proposal[layout], rankings, cap) if valid else set()
        complete = gold <= chosen
        n_complete += complete
        n_traps += trap
        # Unusable plans fail every challenge, preventing a penalty advantage from an empty response.
        n_repeated += trap and not complete and (not valid or decoy in chosen)
    return {"valid": valid, "complete": n_complete, "repeat_error": n_repeated, "traps": n_traps}


def constant(rule):
    return {"specific": rule, "broad": rule, "prediction": "Fixed reference rule."}


def aggregate(rows):
    def summaries(group):
        return {"designs": len(group), "valid": sum(r["valid"] for r in group),
                "passes": sum(r["passes"] for r in group),
                "complete_pct": 100 * mean(r["complete"] / N_CASES for r in group),
                "repeat_error_pct": 100 * mean(r["repeat_error"] / r["traps"] for r in group)}
    by_arm = {arm: summaries([r for r in rows if r["arm"] == arm]) for arm in (*ARMS, "text", "equal", "specialist")}
    by_family = {}
    for lane in LANES[1:]:
        group = [r for r in rows if r["lane"] == lane]
        by_family[lane] = {a: summaries([r for r in group if r["arm"] == a]) for a in ARMS}
    deltas = {}
    for field in ("repeat_error_pct", "complete_pct"):
        # Positive means the failure-note arm's rate is higher, in both tables.
        diffs = [v["success_failure"][field] - v["two_successes"][field] for v in by_family.values()]
        deltas[field] = mean(diffs)
    kept = deltas["repeat_error_pct"] <= -5 and deltas["complete_pct"] >= 0
    return {"by_arm": by_arm, "by_family": by_family, "paired_difference_pp": deltas,
            "meets_pilot_threshold": kept}
