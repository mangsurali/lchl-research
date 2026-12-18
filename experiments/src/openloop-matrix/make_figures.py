#!/usr/bin/env python3
"""
Generate all 5 publication PDF figures (Figs. 2-6 of the paper) from the
80-run Open-Loop Matrix dataset (read-only on raw data).

Features:
- Auto-detects scenario folder names (supports both clean-project's
  openloop-order-standard-acid / openloop-order-async-queue and legacy
  v3-order-standard-acid / v3-order-async-queue).
- Computes exact tie-adjusted Spearman rank correlations (average ranks)
  and prints p-values when scipy is available.
- Includes P0-orch-legacy in Fig. 6(a) via pgbouncer_show.txt SHOW CONFIG
  fallback when decisions.jsonl is absent.

Usage:
    python3 openloop-matrix/make_figures.py <matrix_dir> <runs_csv> <out_dir>
"""
import csv
import json
import math
import re
import statistics as st
import sys
from pathlib import Path

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import matplotlib.ticker

if len(sys.argv) != 4:
    sys.exit("Usage: python3 make_figures.py <matrix_dir> <runs_csv> <out_dir>")

M, RUNS, OUT = Path(sys.argv[1]), Path(sys.argv[2]), Path(sys.argv[3])
OUT.mkdir(parents=True, exist_ok=True)
plt.rcParams.update({"font.size": 8, "axes.titlesize": 8, "legend.fontsize": 7, "figure.dpi": 150})

runs = list(csv.DictReader(open(RUNS)))
ORDER = ["B0-static", "B1-hpa-cpu", "P0-orch-legacy", "P1-orch-tiered",
         "A1-no-tier2", "A2-no-tier3", "A3-no-tier4", "A4-tier4-only"]
SHORT = {c: c.split("-")[0] for c in ORDER}
COL = {
    "B0-static": "#7f7f7f", "B1-hpa-cpu": "#bcbd22", "P0-orch-legacy": "#9467bd",
    "P1-orch-tiered": "#1f77b4", "A1-no-tier2": "#17becf", "A2-no-tier3": "#2ca02c",
    "A3-no-tier4": "#ff7f0e", "A4-tier4-only": "#d62728",
}
PH = [(0, 5, "W"), (5, 25, "Step 100"), (25, 73, "Osc. 300±100"),
      (73, 113, "Spike 1000"), (113, 143, "Cooldown")]

# Auto-detect scenario folder names from runs.csv
all_scens = sorted({r["scenario"] for r in runs})
acid_scen = next((s for s in all_scens if "acid" in s.lower()), None)
async_scen = next((s for s in all_scens if "async" in s.lower()), None)
if not acid_scen or not async_scen:
    sys.exit(f"Could not detect ACID and Async scenarios in {RUNS} (found: {all_scens})")
SCN = {"acid": acid_scen, "async": async_scen}


def sel(scen, cfg):
    return [r for r in runs if r["scenario"] == SCN[scen] and r["config"] == cfg]


def run_dir(scen, run_name, cfg=None):
    c = cfg or run_name.split("-multi")[0]
    return M / SCN[scen] / c / run_name


def representative(scen, cfg):
    rs = sel(scen, cfg)
    med = st.median(float(r["goodput_ratio"]) for r in rs)
    return min(rs, key=lambda r: abs(float(r["goodput_ratio"]) - med))["run"]


def shade(ax):
    for i, (a, b, _lab) in enumerate(PH):
        if i % 2:
            ax.axvspan(a, b, color="0.93", lw=0)


def fnum(x):
    try:
        return float(x)
    except Exception:
        return float("nan")


def average_ranks(vals):
    """Assign 1-based average ranks properly handling tied values."""
    n = len(vals)
    order = sorted(range(n), key=lambda i: vals[i])
    rk = [0.0] * n
    i = 0
    while i < n:
        j = i
        while j + 1 < n and vals[order[j + 1]] == vals[order[i]]:
            j += 1
        avg = 0.5 * (i + j) + 1.0
        for k in range(i, j + 1):
            rk[order[k]] = avg
        i = j + 1
    return rk


def spearman_tie_adjusted(x, y):
    a, b = average_ranks(x), average_ranks(y)
    ma, mb = st.mean(a), st.mean(b)
    num = sum((p - ma) * (q - mb) for p, q in zip(a, b))
    den = math.sqrt(sum((p - ma) ** 2 for p in a) * sum((q - mb) ** 2 for q in b))
    return num / den if den > 0 else float("nan")


def max_pool(scen, run_name, cfg, allow_show_fallback=False):
    d = run_dir(scen, run_name, cfg)
    f = d / "decisions.jsonl"
    vals = []
    if f.exists():
        try:
            ds = [json.loads(l) for l in open(f) if l.strip().startswith("{")]
            vals = [float(x["pool_size"]) for x in ds if x.get("pool_size")]
        except Exception:
            pass
    if vals:
        return max(vals)
    if allow_show_fallback:
        sf = d / "pgbouncer_show.txt"
        if sf.exists():
            m = re.search(r"default_pool_size\s*\|\s*(\d+)", sf.read_text(errors="ignore"))
            if m:
                return float(m.group(1))
    return float("nan")


# Fig 3 (paper): ACID time series of representative runs
fig, axs = plt.subplots(2, 1, figsize=(3.5, 3.6), sharex=True)
for cfg in ["B0-static", "P1-orch-tiered", "A4-tier4-only"]:
    run = representative("acid", cfg)
    w = list(csv.DictReader(open(run_dir("acid", run, cfg) / "workload.csv")))
    t = [fnum(x["elapsed_s"]) for x in w]
    axs[0].plot(t, [fnum(x["goodput"]) for x in w], color=COL[cfg], lw=1, label=SHORT[cfg])
    axs[1].plot(t, [fnum(x["p95_latency_ms"]) / 1000 for x in w], color=COL[cfg], lw=1, label=SHORT[cfg])
w = list(csv.DictReader(open(run_dir("acid", representative("acid", "B0-static"), "B0-static") / "workload.csv")))
ax2 = axs[0].twinx()
ax2.plot([fnum(x["elapsed_s"]) for x in w], [fnum(x["target_rps"]) for x in w], color="k", lw=0.6, ls=":")
ax2.set_ylabel("offered (req/s, dotted)")
for ax in axs:
    shade(ax)
axs[0].set_ylabel("goodput (req/s)")
axs[1].set_ylabel("p95 of 2xx (s)")
axs[1].axhline(1, color="k", lw=0.5, ls="--")
axs[1].set_xlabel("time since start of run (s)")
axs[0].legend(loc="lower center", bbox_to_anchor=(0.5, 1.0), ncol=3, frameon=False)
for a, b, lab in PH:
    axs[1].text((a + b) / 2, axs[1].get_ylim()[1] * 0.99, lab if lab != "W" else "",
                ha="center", va="top", fontsize=5.5)
fig.tight_layout()
fig.savefig(OUT / "fig_acid_timeseries.pdf")
plt.close(fig)

# Fig 2 (paper): goodput per configuration, both scenarios
fig, axs = plt.subplots(1, 2, figsize=(7.0, 2.3))
for ax, scen, title in [(axs[0], "acid", "ACID"), (axs[1], "async", "Async")]:
    for i, cfg in enumerate(ORDER):
        v = [float(r["goodput_ratio"]) * 100 for r in sel(scen, cfg)]
        ax.bar(i, st.mean(v), color=COL[cfg], alpha=0.35, width=0.7)
        ax.scatter([i + (k - 2) * 0.08 for k in range(len(v))], v, color=COL[cfg], s=9, zorder=3)
    ax.set_xticks(range(len(ORDER)), [SHORT[c] for c in ORDER])
    ax.set_title(title)
    ax.set_ylabel("goodput ratio (%)")
fig.tight_layout()
fig.savefig(OUT / "fig_goodput_by_config.pdf")
plt.close(fig)

# Fig 4 (paper): per-phase goodput (operational boundary), ACID
fig, ax = plt.subplots(figsize=(3.5, 2.0))
phases = ["Warmup Baseline", "Instant Step Spike", "Step-Down Oscillation",
          "Secondary Super-Spike", "Cooldown Recovery"]
labels = ["25", "100", "300±100", "1000", "25 (cool)"]
for j, cfg in enumerate(["B0-static", "P1-orch-tiered", "A4-tier4-only"]):
    v = [st.mean(float(r["phase_goodput::" + p]) * 100 for r in sel("acid", cfg)) for p in phases]
    ax.bar([i + (j - 1) * 0.27 for i in range(5)], v, width=0.27, color=COL[cfg], label=SHORT[cfg])
ax.set_xticks(range(5), labels)
ax.set_xlabel("phase (offered req/s)")
ax.set_ylabel("goodput ratio (%)")
ax.legend()
fig.tight_layout()
fig.savefig(OUT / "fig_acid_phase_goodput.pdf")
plt.close(fig)

# Fig 6 (paper): inter-variable relationships
POOL_DEC = []
POOL_ALL = []
for r in [x for x in runs if x["scenario"] == SCN["acid"]]:
    d = run_dir("acid", r["run"], r["config"])
    try:
        rows = list(csv.DictReader(open(d / "pg_stat_statements.csv")))
        up = float([x for x in rows if x["query"].startswith("UPDATE products SET stock_quantity")][0]["mean_exec_ms"])
    except Exception:
        continue
    mp_dec = max_pool("acid", r["run"], r["config"], allow_show_fallback=False)
    mp_all = max_pool("acid", r["run"], r["config"], allow_show_fallback=True)
    if mp_dec == mp_dec:
        POOL_DEC.append((r["config"], mp_dec, up, float(r["goodput_ratio"])))
    if mp_all == mp_all:
        POOL_ALL.append((r["config"], mp_all, up, float(r["goodput_ratio"])))

fig, axs = plt.subplots(1, 3, figsize=(7.16, 2.35))
for cfg in ORDER:
    xs = [p[1] for p in POOL_ALL if p[0] == cfg]
    if xs:
        axs[0].scatter(xs, [p[2] for p in POOL_ALL if p[0] == cfg], color=COL[cfg], s=12, label=SHORT[cfg])
axs[0].set_xscale("log")
axs[0].set_xticks([25, 50, 100, 200, 400, 800], ["25", "50", "100", "200", "400", "800"])
axs[0].xaxis.set_minor_locator(matplotlib.ticker.NullLocator())
axs[0].set_xlabel("max PgBouncer pool size")
axs[0].set_ylabel("mean stock UPDATE time (ms)")
axs[0].set_title("(a) pool size vs. lock wait")

for cfg in ORDER:
    rs = sel("acid", cfg)
    axs[1].scatter([float(r["reject_429_rate"]) * 100 for r in rs],
                   [float(r["goodput_ratio"]) * 100 for r in rs],
                   color=COL[cfg], s=12, label=SHORT[cfg])
axs[1].legend(ncol=2, fontsize=5.5, loc="upper left")
axs[1].set_xlabel("rejected with 429 (%)")
axs[1].set_ylabel("goodput ratio (%)")
axs[1].set_title("(b) admission vs. goodput")

lag = []
for r in runs:
    sc_key = "acid" if r["scenario"] == SCN["acid"] else "async"
    s = json.load(open(run_dir(sc_key, r["run"], r["config"]) / "summary.json"))
    lag.append((r["scenario"], s["generator_max_inflight"], float(r["lag_p99_ms"])))
for sc, c, lab in [(SCN["acid"], "#1f77b4", "ACID"), (SCN["async"], "#ff7f0e", "Async")]:
    axs[2].scatter([l[1] for l in lag if l[0] == sc], [l[2] for l in lag if l[0] == sc],
                   s=8, color=c, label=lab)
axs[2].set_yscale("log")
axs[2].axhline(50, color="k", lw=0.5, ls="--")
axs[2].set_xlabel("max outstanding requests")
axs[2].set_ylabel("p99 send lag (ms)")
axs[2].set_title("(c) backlog vs. generator lag")
axs[2].legend(fontsize=6)
fig.tight_layout()
fig.savefig(OUT / "fig_relationships.pdf")
plt.close(fig)

# Fig 5 (paper): P1 decision timeline (representative ACID run)
run = representative("acid", "P1-orch-tiered")
ds = [json.loads(l) for l in open(run_dir("acid", run, "P1-orch-tiered") / "decisions.jsonl") if l.strip().startswith("{")]
meta = json.load(open(run_dir("acid", run, "P1-orch-tiered") / "metadata.json"))
start = meta["measurement_start_epoch"] * 1000
t = [(d["unix_ms"] - start) / 1000 for d in ds]
fig, axs = plt.subplots(3, 1, figsize=(3.5, 3.4), sharex=True)
axs[0].plot(t, [d.get("edge_p95_ms", 0) / 1000 for d in ds], lw=1, color="#1f77b4")
axs[0].set_ylabel("edge p95 (s)")
axs[1].step(t, [d.get("backend_replicas", 0) for d in ds], where="post", lw=1, color="#2ca02c", label="backend replicas")
axs[1].step(t, [d.get("pool_size", 0) / 10 for d in ds], where="post", lw=1, color="#9467bd", label="pool size / 10")
axs[1].legend(fontsize=6)
axs[2].step(t, [d.get("admission_cap", 0) if d.get("shedding") else 0 for d in ds], where="post", lw=1, color="#d62728")
axs[2].set_ylabel("admission cap")
axs[2].set_xlabel("time since start of run (s)")
for ax in axs:
    shade(ax)
    ax.set_xlim(0, 150)
fig.tight_layout()
fig.savefig(OUT / "fig_p1_decisions.pdf")
plt.close(fig)

# Print exact tie-adjusted Spearman correlations
try:
    from scipy.stats import spearmanr
    has_scipy = True
except ImportError:
    has_scipy = False

ac = [r for r in runs if r["scenario"] == SCN["acid"]]
print("Scenarios detected:", SCN)
print("Representative ACID runs:", {c: representative("acid", c) for c in ["B0-static", "P1-orch-tiered", "A4-tier4-only"]})
for name, xs, ys in [
    ("Rel 1a (decisions only, n=33)", [p[1] for p in POOL_DEC], [p[2] for p in POOL_DEC]),
    ("Rel 1b (incl. P0 via pgbouncer_show, n=37)", [p[1] for p in POOL_ALL], [p[2] for p in POOL_ALL]),
    ("Rel 2 (429 vs goodput, n=40)", [float(r["reject_429_rate"]) for r in ac], [float(r["goodput_ratio"]) for r in ac]),
    ("Rel 3 (inflight vs lag, n=80)", [l[1] for l in lag], [l[2] for l in lag]),
]:
    rho = spearman_tie_adjusted(xs, ys)
    if has_scipy:
        sr = spearmanr(xs, ys)
        print(f"{name}: rho={rho:.4f} (scipy={sr.statistic:.4f}, p={sr.pvalue:.3e})")
    else:
        print(f"{name}: rho={rho:.4f}")
lo_all = [p[2] for p in POOL_ALL if p[1] <= 25]
hi_all = [p[2] for p in POOL_ALL if p[1] > 25]
print(f"All ACID (n={len(POOL_ALL)}): pool<=25 n={len(lo_all)} med={round(st.median(lo_all))} [{round(min(lo_all))}-{round(max(lo_all))}] | pool>25 n={len(hi_all)} med={round(st.median(hi_all))} [{round(min(hi_all))}-{round(max(hi_all))}]")
print(f"Wrote 5 PDF figures to {OUT}")
