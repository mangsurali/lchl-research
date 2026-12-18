#!/usr/bin/env python3
"""
Open-loop matrix statistical analysis: per-run metrics -> per (scenario, config)
mean, SD, 95% Student-t CI -> exact two-sided permutation tests & Cliff's delta
-> runs.csv, summary.csv, tests.csv, summary.md, and publication-ready
table_results.tex matching Tables VIII-IX of the paper.

Usage:
    python3 openloop-matrix/analyze.py ../results/02-main-openloop-matrix \
      --slo-ms 1000 --include-all [--out-dir /tmp/audit-openloop]

Only the Python standard library is used.
"""
import argparse
import csv
import itertools
import json
import math
import statistics as st
import sys
from collections import defaultdict
from pathlib import Path

T95 = {1: 12.706, 2: 4.303, 3: 3.182, 4: 2.776, 5: 2.571, 6: 2.447, 7: 2.365, 8: 2.306, 9: 2.262,
       10: 2.228, 11: 2.201, 12: 2.179, 13: 2.160, 14: 2.145, 15: 2.131, 16: 2.120, 17: 2.110,
       18: 2.101, 19: 2.093, 20: 2.086, 25: 2.060, 30: 2.042}
PHASES = ["Warmup Baseline", "Instant Step Spike", "Step-Down Oscillation",
          "Secondary Super-Spike", "Cooldown Recovery"]
CONFIG_ORDER = [
    "B0-static", "B1-hpa-cpu", "P0-orch-legacy",
    "P1-orch-tiered",
    "A1-no-tier2", "A2-no-tier3", "A3-no-tier4", "A4-tier4-only",
]
DEFAULT_COMPARATORS = "B0-static,B1-hpa-cpu,P0-orch-legacy,A1-no-tier2,A2-no-tier3,A3-no-tier4,A4-tier4-only"
KEY_METRICS = [
    ("success_rate", "Success rate", "{:.1%}"),
    ("goodput_ratio", "Goodput ratio (2xx within SLO / offered)", "{:.1%}"),
    ("goodput_rps", "Goodput (req/s)", "{:.1f}"),
    ("p50_ms", "p50 latency of 2xx (ms)", "{:.0f}"),
    ("p95_ms", "p95 latency of 2xx (ms)", "{:.0f}"),
    ("p99_ms", "p99 latency of 2xx (ms)", "{:.0f}"),
    ("reject_429_rate", "429 share", "{:.1%}"),
    ("error_rate", "5xx/timeout/conn-error share", "{:.1%}"),
    ("conflict_rate", "409 share", "{:.1%}"),
    ("spike_p95_ms", "p95 of 2xx in super-spike (ms)", "{:.0f}"),
    ("spike_goodput_ratio", "Goodput ratio in super-spike", "{:.1%}"),
    ("recovery_s", "Recovery time after spike (s)", "{:.1f}"),
    ("detect_s", "Detection-to-action time (s)", "{:.1f}"),
    ("oscillations", "Control oscillations (count)", "{:.1f}"),
    ("max_backend_replicas", "Max backend replicas", "{:.1f}"),
]


def config_sort_key(cfg):
    return (CONFIG_ORDER.index(cfg), cfg) if cfg in CONFIG_ORDER else (len(CONFIG_ORDER), cfg)


def scenario_sort_key(scen):
    low = scen.lower()
    if "acid" in low:
        return (0, scen)
    if "async" in low:
        return (1, scen)
    return (2, scen)


def pct(vals, q):
    if not vals:
        return float("nan")
    s = sorted(vals)
    return s[min(len(s) - 1, max(0, math.ceil(q * len(s)) - 1))]


def load_requests(path):
    rows = []
    with open(path, newline="") as f:
        for r in csv.DictReader(f):
            rows.append((float(r["t_offset_s"]), r["phase_name"], r["class"], float(r["latency_ms"]),
                         r["within_slo"] == "1", float(r.get("send_lag_ms", 0.0) or 0.0)))
    return rows


def recovery_time(rows, slo, spike_end):
    """Seconds after the end of the super-spike until p95(2xx) <= SLO and
    error share < 5% hold for 3 consecutive seconds."""
    per = defaultdict(lambda: [[], 0, 0])
    for t, _ph, cls, lat, _ok, _lag in rows:
        if t < spike_end:
            continue
        b = per[int(t - spike_end)]
        b[2] += 1
        if cls == "2xx":
            b[0].append(lat)
        elif cls != "409":
            b[1] += 1
    streak = 0
    for sec in sorted(per):
        lats, bad, n = per[sec]
        good = lats and pct(lats, .95) <= slo and bad / max(1, n) < 0.05
        streak = streak + 1 if good else 0
        if streak == 3:
            return float(sec - 2)
    return float("nan")


def decision_metrics(path):
    out = {"detect_s": float("nan"), "oscillations": 0.0, "max_backend_replicas": float("nan"),
           "shedding_share": float("nan")}
    if not path.exists() or path.stat().st_size == 0:
        return out
    ds = [json.loads(l) for l in path.read_text().splitlines() if l.strip().startswith("{")]
    if not ds:
        return out
    onset = None
    for d in ds:
        edge = (d.get("pressure") or {}).get("edge", 0)
        if onset is None and edge > 1:
            onset = d["unix_ms"]
        if onset is not None and d.get("actions"):
            out["detect_s"] = (d["unix_ms"] - onset) / 1000.0
            break
    toggles, last_dir = 0, 0
    for d in ds:
        for a in d.get("actions") or []:
            if a in ("T4:engage", "T4:release"):
                toggles += 1
            dirn = 1 if "scale-out" in a else (-1 if "scale-in" in a else 0)
            if dirn and last_dir and dirn != last_dir:
                toggles += 1
            if dirn:
                last_dir = dirn
    out["oscillations"] = float(max(0, toggles - 1))  # one engage alone is not an oscillation
    reps = [d.get("backend_replicas", 0) for d in ds if d.get("backend_replicas")]
    out["max_backend_replicas"] = float(max(reps)) if reps else float("nan")
    out["shedding_share"] = sum(1 for d in ds if d.get("shedding")) / len(ds)
    return out


def run_metrics(run_dir, slo):
    meta = json.loads((run_dir / "metadata.json").read_text()) if (run_dir / "metadata.json").exists() else {}
    summ = json.loads((run_dir / "summary.json").read_text())
    rows = load_requests(run_dir / "requests.csv")
    n = len(rows)
    dur = summ.get("duration_s") or (max(r[0] for r in rows) if rows else 1)
    ok = [r for r in rows if r[2] == "2xx"]
    lags = [r[5] for r in rows]
    m = {
        "run": run_dir.name,
        "valid": bool(summ.get("generator_ok", True)) and meta.get("loadgen", {}).get("exit_code", 0) == 0,
        "offered": n,
        "success_rate": len(ok) / max(1, n),
        "goodput_ratio": sum(1 for r in ok if r[3] <= slo) / max(1, n),
        "goodput_rps": sum(1 for r in ok if r[3] <= slo) / dur,
        "p50_ms": pct([r[3] for r in ok], .50),
        "p95_ms": pct([r[3] for r in ok], .95),
        "p99_ms": pct([r[3] for r in ok], .99),
        "reject_429_rate": sum(1 for r in rows if r[2] == "429") / max(1, n),
        "error_rate": sum(1 for r in rows if r[2] in ("5xx", "timeout", "conn_error", "other", "client_overflow")) / max(1, n),
        "conflict_rate": sum(1 for r in rows if r[2] == "409") / max(1, n),
        "lag_p99_ms": pct(lags, .99),
    }
    spike = [r for r in rows if r[1] == "Secondary Super-Spike"]
    sok = [r for r in spike if r[2] == "2xx"]
    m["spike_p95_ms"] = pct([r[3] for r in sok], .95)
    m["spike_goodput_ratio"] = sum(1 for r in sok if r[3] <= slo) / max(1, len(spike))
    spike_end = max((r[0] for r in spike), default=float("nan"))
    m["recovery_s"] = recovery_time(rows, slo, spike_end) if spike else float("nan")
    for ph in PHASES:
        pr = [r for r in rows if r[1] == ph]
        pok = [r[3] for r in pr if r[2] == "2xx"]
        m[f"phase_p95_ms::{ph}"] = pct(pok, .95)
        m[f"phase_goodput::{ph}"] = sum(1 for x in pok if x <= slo) / max(1, len(pr))
    m.update(decision_metrics(run_dir / "decisions.jsonl"))
    return m


def mean_ci(vals):
    v = [x for x in vals if not (isinstance(x, float) and math.isnan(x))]
    if not v:
        return float("nan"), float("nan"), float("nan"), 0
    mu = st.mean(v)
    if len(v) < 2:
        return mu, float("nan"), float("nan"), len(v)
    sd = st.stdev(v)
    df = len(v) - 1
    t = T95.get(df) or T95[min(T95, key=lambda k: abs(k - df))]
    return mu, sd, t * sd / math.sqrt(len(v)), len(v)


def perm_test(a, b, max_exact=200000):
    """Two-sided exact permutation test on the difference of means."""
    a = [x for x in a if not math.isnan(x)]
    b = [x for x in b if not math.isnan(x)]
    if len(a) < 2 or len(b) < 2:
        return float("nan")
    pooled = a + b
    obs = abs(st.mean(a) - st.mean(b))
    combos = math.comb(len(pooled), len(a))
    if combos > max_exact:
        import random
        rng = random.Random(0)
        hits = 0
        for _ in range(max_exact):
            rng.shuffle(pooled)
            if abs(st.mean(pooled[:len(a)]) - st.mean(pooled[len(a):])) >= obs - 1e-12:
                hits += 1
        return (hits + 1) / (max_exact + 1)
    hits = 0
    idx = range(len(pooled))
    for sel in itertools.combinations(idx, len(a)):
        s = set(sel)
        x = [pooled[i] for i in sel]
        y = [pooled[i] for i in idx if i not in s]
        if abs(st.mean(x) - st.mean(y)) >= obs - 1e-12:
            hits += 1
    return hits / combos


def cliffs_delta(a, b):
    a = [x for x in a if not math.isnan(x)]
    b = [x for x in b if not math.isnan(x)]
    if not a or not b:
        return float("nan")
    gt = sum(1 for x in a for y in b if x > y)
    lt = sum(1 for x in a for y in b if x < y)
    return (gt - lt) / (len(a) * len(b))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("matrix_dir")
    ap.add_argument("--slo-ms", type=float, default=1000)
    ap.add_argument("--proposed", default="P1-orch-tiered")
    ap.add_argument("--baselines", default=DEFAULT_COMPARATORS,
                    help="Comma-separated configs to test against --proposed (defaults to all 7 baselines/ablations)")
    ap.add_argument("--include-all", action="store_true",
                    help="Include runs even when generator_ok=false (recommended for full 80-run audit)")
    ap.add_argument("--out-dir", default="",
                    help="Optional output directory for generated CSV/MD/TeX summaries (defaults to matrix_dir)")
    args = ap.parse_args()
    root = Path(args.matrix_dir)
    out_dir = Path(args.out_dir) if args.out_dir else root
    out_dir.mkdir(parents=True, exist_ok=True)

    runs = []
    for summ in sorted(root.glob("*/*/*/summary.json")):
        run_dir = summ.parent
        scen, cfg = run_dir.parent.parent.name, run_dir.parent.name
        if not (run_dir / "requests.csv").exists():
            print(f"skip {run_dir} (no requests.csv: non open-loop run?)", file=sys.stderr)
            continue
        m = run_metrics(run_dir, args.slo_ms)
        m["scenario"], m["config"] = scen, cfg
        runs.append(m)
    if not runs:
        sys.exit("no open-loop matrix runs found")

    cols = ["scenario", "config", "run", "valid"] + [k for k in runs[0] if k not in ("scenario", "config", "run", "valid")]
    with open(out_dir / "runs.csv", "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=cols)
        w.writeheader()
        w.writerows(runs)

    groups = defaultdict(list)
    invalid = defaultdict(int)
    for r in runs:
        if r["valid"] or args.include_all:
            groups[(r["scenario"], r["config"])].append(r)
        if not r["valid"]:
            invalid[(r["scenario"], r["config"])] += 1

    ordered_keys = sorted(groups.keys(), key=lambda x: (scenario_sort_key(x[0]), config_sort_key(x[1])))
    summary_rows = []
    for scen, cfg in ordered_keys:
        rs = groups[(scen, cfg)]
        row = {"scenario": scen, "config": cfg, "n": len(rs), "invalid_runs": invalid[(scen, cfg)]}
        for key, _label, _fmt in KEY_METRICS:
            mu, sd, ci, cnt = mean_ci([r[key] for r in rs])
            row[f"{key}_mean"], row[f"{key}_sd"], row[f"{key}_ci95"] = mu, sd, ci
            if key == "recovery_s":
                row["recovery_n"] = cnt
        summary_rows.append(row)
    if not summary_rows:
        sys.exit("no valid runs (all generator_ok=false; pass --include-all to inspect anyway)")
    with open(out_dir / "summary.csv", "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(summary_rows[0].keys()))
        w.writeheader()
        w.writerows(summary_rows)

    # pairwise tests: proposed vs each baseline & ablation
    tests = []
    scenarios = sorted({s for s, _ in groups}, key=scenario_sort_key)
    for scen in scenarios:
        prop = groups.get((scen, args.proposed), [])
        for base in [b.strip() for b in args.baselines.split(",") if b.strip()]:
            if base == args.proposed:
                continue
            other = groups.get((scen, base), [])
            if not prop or not other:
                continue
            for key in ("goodput_ratio", "success_rate", "p95_ms", "spike_p95_ms", "recovery_s"):
                a = [r[key] for r in prop]
                b = [r[key] for r in other]
                tests.append({
                    "scenario": scen, "metric": key, "proposed": args.proposed, "baseline": base,
                    "mean_proposed": st.mean([x for x in a if not math.isnan(x)] or [float("nan")]),
                    "mean_baseline": st.mean([x for x in b if not math.isnan(x)] or [float("nan")]),
                    "p_value_perm": perm_test(a, b), "cliffs_delta": cliffs_delta(a, b),
                    "n_proposed": len(a), "n_baseline": len(b),
                })
    if tests:
        with open(out_dir / "tests.csv", "w", newline="") as f:
            w = csv.DictWriter(f, fieldnames=list(tests[0].keys()))
            w.writeheader()
            w.writerows(tests)

    # Markdown summary (ordered logically: Baselines/Legacy | Proposed | Ablations)
    scope_note = "all replicates (--include-all)" if args.include_all else "valid replicates only"
    md = ["# Open-Loop Matrix Summary", "", f"SLO = {args.slo_ms:.0f} ms. Values: mean ± 95% Student-t CI over {scope_note}.", ""]
    for scen in scenarios:
        scen_rows = [r for r in summary_rows if r["scenario"] == scen]
        md += [f"## {scen}", "", "| Metric | " + " | ".join(r["config"] for r in scen_rows) + " |",
               "|---|" + "---|" * len(scen_rows)]
        for key, label, fmt in KEY_METRICS:
            cells = []
            for row in scen_rows:
                mu, ci = row[f"{key}_mean"], row[f"{key}_ci95"]
                if math.isnan(mu):
                    cell = "–"
                else:
                    cell = fmt.format(mu) + ("" if math.isnan(ci) else " ± " + fmt.format(ci).rstrip("%"))
                    if key == "recovery_s":
                        cell += f" ({row['recovery_n']}/{row['n']})"
                cells.append(cell)
            md.append(f"| {label} | " + " | ".join(cells) + " |")
        md.append("")
    (out_dir / "summary.md").write_text("\n".join(md))

    # Publication-ready LaTeX tables matching Tables VIII-IX of the paper
    tex = []
    for scen in scenarios:
        scen_rows = [r for r in summary_rows if r["scenario"] == scen]
        label_short = "ACID" if "acid" in scen.lower() else ("Async" if "async" in scen.lower() else scen)
        n_rep = scen_rows[0]["n"] if scen_rows else 0
        has_409_note = False
        tex += [
            r"\begin{table*}[t]",
            r"\centering",
            rf"\caption{{Results for scenario {label_short} (mean $\pm$ 95\% symmetric Student-$t$ CI over $n={n_rep}$ replicates; all runs included, see Section~\ref{{sec:threats}}). Success, goodput, 429 and Err (5xx + timeouts) are in \%; p95 covers 2xx responses only; recovery averages over the $(k/{n_rep})$ runs that recovered within 30\,s. Physical lower bound is 0 where $\text{{mean}}-\text{{CI}}<0$.}}",
            rf"\label{{tab:res-{scen}}}",
            r"\footnotesize",
            r"\setlength{\tabcolsep}{5pt}",
            r"\begin{tabular}{lrrrrrrr}",
            r"\toprule",
            r"Config & Success (\%) & Goodput (\%) & p95 (ms) & Spike p95 (ms) & 429 (\%) & Err (\%) & Recovery (s) \\",
            r"\midrule",
        ]
        prev_group = None
        for row in scen_rows:
            cfg = row["config"]
            grp = 0 if cfg in ("B0-static", "B1-hpa-cpu", "P0-orch-legacy") else (1 if cfg == args.proposed else 2)
            if prev_group is not None and grp != prev_group:
                tex.append(r"\midrule")
            prev_group = grp

            def fmt_pct(k):
                mu, ci = row[f"{k}_mean"], row[f"{k}_ci95"]
                return "--" if math.isnan(mu) else (f"{mu*100:.1f}" + ("" if math.isnan(ci) else rf"$\pm${ci*100:.1f}"))

            def fmt_int(k):
                mu, ci = row[f"{k}_mean"], row[f"{k}_ci95"]
                return "--" if math.isnan(mu) else (f"{mu:.0f}" + ("" if math.isnan(ci) else rf"$\pm${ci:.0f}"))

            err_cell = fmt_pct("error_rate")
            c409 = row.get("conflict_rate_mean", 0.0)
            if not math.isnan(c409) and c409 > 0.01:
                err_cell += r"$^\dagger$"
                has_409_note = (c409 * 100.0)

            rec_cell = fmt_int("recovery_s")
            if rec_cell != "--":
                rec_cell += f" ({row['recovery_n']}/{row['n']})"

            tex.append(
                f"{cfg} & {fmt_pct('success_rate')} & {fmt_pct('goodput_ratio')} & "
                f"{fmt_int('p95_ms')} & {fmt_int('spike_p95_ms')} & {fmt_pct('reject_429_rate')} & "
                f"{err_cell} & {rec_cell} " + r"\\"
            )
        tex.append(r"\bottomrule")
        if has_409_note:
            tex.append(
                rf"\multicolumn{{8}}{{l}}{{\scriptsize $^\dagger$Excludes {has_409_note:.1f}\% DB-connection errors "
                r"(pool 200 $>$ \cfg{max\_connections}=100) misclassified as HTTP 409 by \cfg{OrderHandler} (Section~\ref{sec:threats}).}"
            )
        tex += [r"\end{tabular}", r"\end{table*}", ""]
    (out_dir / "table_results.tex").write_text("\n".join(tex))
    print(f"wrote runs.csv, summary.csv, tests.csv, summary.md, table_results.tex in {out_dir}")


if __name__ == "__main__":
    main()
