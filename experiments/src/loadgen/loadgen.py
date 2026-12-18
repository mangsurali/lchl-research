#!/usr/bin/env python3
"""
Open-loop deterministic workload generator for the microservices benchmark harness.

Design principles (Open-Loop vs Closed-Loop):
  * schedules every request at its intended send time and never waits for
    earlier responses (open loop); the schedule is identical for every run;
  * measures latency from the *intended* send time (no coordinated omission)
    and also records the pure service time from the actual send time;
  * classifies every response (2xx, 409, 429, other 4xx, 5xx, timeout,
    connection error, client overflow) and reports latency per class;
  * computes goodput = 2xx responses with latency <= SLO;
  * writes one raw row per request (requests.csv) so any statistic can be
    recomputed later, plus the per-second workload.csv used by scripts/collect.py.

Column semantics in workload.csv:
  success = 2xx, conflicts = 409, failed = everything else, and
  mean/p50/p95/p99 are computed over *successful (2xx)* requests only.
  Historical closed-loop datasets are NOT directly comparable with open-loop runs.

Requires: Python >= 3.9 and aiohttp  (pip install -r requirements-loadgen.txt)
"""
import argparse
import asyncio
import csv
import json
import math
import random
import sys
import time
from collections import defaultdict

try:
    import aiohttp
except ImportError:  # pragma: no cover
    sys.exit("aiohttp is required: pip install -r requirements-loadgen.txt")


# ----------------------------------------------------------------------------
# CLI
# ----------------------------------------------------------------------------
def parse_args(argv=None):
    p = argparse.ArgumentParser(description="Open-loop multi-phase workload generator")
    p.add_argument("--url", required=True)
    p.add_argument("--method", default="GET")
    p.add_argument("--header", action="append", default=[], help="'Header-Name: value'")
    p.add_argument("--data", default="")
    p.add_argument("--content-type", default="application/json")
    p.add_argument("--profile", default="multi-phase-surge",
                   choices=["multi-phase-surge", "constant", "ramp", "burst", "periodic", "variable"])
    # multi-phase surge
    p.add_argument("--warmup-sec", type=float, default=5)
    p.add_argument("--warmup-rps", type=float, default=5)
    p.add_argument("--step-spike-sec", type=float, default=10)
    p.add_argument("--step-spike-rps", type=float, default=45)
    p.add_argument("--oscillation-sec", type=float, default=12)
    p.add_argument("--oscillation-base-rps", type=float, default=20)
    p.add_argument("--oscillation-amp-rps", type=float, default=10)
    p.add_argument("--oscillation-period-sec", type=float, default=4)
    p.add_argument("--super-spike-sec", type=float, default=8)
    p.add_argument("--super-spike-rps", type=float, default=70)
    p.add_argument("--cooldown-sec", type=float, default=5)
    p.add_argument("--cooldown-rps", type=float, default=5)
    # other profiles
    p.add_argument("--duration", type=float, default=0)
    p.add_argument("--rps", type=float, default=10)
    p.add_argument("--start-rps", type=float, default=5)
    p.add_argument("--end-rps", type=float, default=50)
    p.add_argument("--base-rps", type=float, default=10)
    p.add_argument("--burst-rps", type=float, default=60)
    p.add_argument("--burst-start", type=float, default=10)
    p.add_argument("--burst-duration", type=float, default=10)
    p.add_argument("--min-rps", type=float, default=10)
    p.add_argument("--max-rps", type=float, default=50)
    p.add_argument("--period-seconds", type=float, default=30)
    p.add_argument("--change-interval", type=float, default=10)
    p.add_argument("--seed", type=int, default=42)
    # arrivals / runtime
    p.add_argument("--arrival", choices=["uniform", "poisson"], default="uniform",
                   help="Inter-arrival process. Same seed => identical schedule across runs.")
    p.add_argument("--timeout", type=float, default=5, help="Per-request timeout (s)")
    p.add_argument("--slo-ms", type=float, default=1000, help="Latency SLO used for goodput")
    p.add_argument("--max-inflight", type=int, default=20000,
                   help="Client-side safety cap; requests above it are counted as client_overflow")
    p.add_argument("--drain-sec", type=float, default=None,
                   help="Wait for in-flight requests after the schedule ends (default = timeout + 1)")
    p.add_argument("--sample-interval", type=float, default=1)
    p.add_argument("--workers", type=int, default=0, help="Ignored (kept for CLI compatibility)")
    p.add_argument("--output", help="Per-second workload.csv")
    p.add_argument("--requests-output", help="Raw per-request CSV (default: <output dir>/requests.csv)")
    p.add_argument("--summary-json")
    p.add_argument("--discard-output", action="store_true")
    p.add_argument("--dry-run", action="store_true", help="Only print the schedule size and exit")
    return p.parse_args(argv)


# ----------------------------------------------------------------------------
# Load profile
# ----------------------------------------------------------------------------
def multi_phase(elapsed, a):
    t1 = a.warmup_sec
    t2 = t1 + a.step_spike_sec
    t3 = t2 + a.oscillation_sec
    t4 = t3 + a.super_spike_sec
    t5 = t4 + a.cooldown_sec
    if elapsed < t1:
        return "Warmup Baseline", a.warmup_rps
    if elapsed < t2:
        return "Instant Step Spike", a.step_spike_rps
    if elapsed < t3:
        wave = math.sin(2 * math.pi * (elapsed - t2) / max(a.oscillation_period_sec, 1e-6))
        return "Step-Down Oscillation", max(1.0, a.oscillation_base_rps + a.oscillation_amp_rps * wave)
    if elapsed < t4:
        return "Secondary Super-Spike", a.super_spike_rps
    if elapsed < t5:
        return "Cooldown Recovery", a.cooldown_rps
    return "Complete", 0.0


def rate_at(elapsed, a, rng, var_state):
    if a.profile == "multi-phase-surge":
        return multi_phase(elapsed, a)
    if a.profile == "constant":
        return "Constant Load", a.rps
    if a.profile == "ramp":
        f = min(1.0, max(0.0, elapsed / max(a.duration, 1e-9)))
        return "Ramp Load", a.start_rps + (a.end_rps - a.start_rps) * f
    if a.profile == "burst":
        inside = a.burst_start <= elapsed < a.burst_start + a.burst_duration
        return ("Burst Load" if inside else "Base Load"), (a.burst_rps if inside else a.base_rps)
    if a.profile == "periodic":
        mid, amp = (a.min_rps + a.max_rps) / 2, (a.max_rps - a.min_rps) / 2
        return "Periodic Wave", mid + amp * math.sin(2 * math.pi * elapsed / max(a.period_seconds, 1e-9))
    if a.profile == "variable":
        b = int(elapsed // max(a.change_interval, 1e-9))
        if var_state[0] != b:
            var_state[:] = [b, rng.uniform(a.min_rps, a.max_rps)]
        return "Variable Load", var_state[1]
    return "Unknown", 0.0


def build_schedule(a):
    """Return a list of (t_offset_s, phase_name, target_rps). Deterministic for a given seed."""
    if a.profile == "multi-phase-surge":
        a.duration = a.warmup_sec + a.step_spike_sec + a.oscillation_sec + a.super_spike_sec + a.cooldown_sec
    elif a.duration <= 0:
        a.duration = 30.0
    rng = random.Random(a.seed)
    arr_rng = random.Random(a.seed + 1)
    var_state = [-1, 0.0]
    sched = []
    t = 0.0
    while t < a.duration:
        phase, r = rate_at(t, a, rng, var_state)
        if r <= 0:
            t += 0.01
            continue
        sched.append((t, phase, r))
        gap = arr_rng.expovariate(r) if a.arrival == "poisson" else 1.0 / r
        t += gap
    return sched


# ----------------------------------------------------------------------------
# Execution
# ----------------------------------------------------------------------------
def classify(status, err):
    if err == "timeout":
        return "timeout"
    if err == "overflow":
        return "client_overflow"
    if err:
        return "conn_error"
    if 200 <= status < 300:
        return "2xx"
    if status == 409:
        return "409"
    if status == 429:
        return "429"
    if 500 <= status < 600:
        return "5xx"
    return "other"


async def run(a, sched, headers, body):
    loop = asyncio.get_running_loop()
    timeout = aiohttp.ClientTimeout(total=a.timeout)
    connector = aiohttp.TCPConnector(limit=0, ttl_dns_cache=300, force_close=False)
    results = [None] * len(sched)
    inflight = 0
    max_inflight_seen = 0
    max_lag_ms = 0.0
    send_kw = {"data": body} if body is not None and a.method.upper() in ("POST", "PUT", "PATCH") else {}

    async with aiohttp.ClientSession(connector=connector, timeout=timeout, headers=headers) as session:
        start = loop.time()
        wall0 = time.time()

        async def one(i, t_off):
            nonlocal inflight
            sent_at = loop.time()
            status, err = 0, ""
            try:
                async with session.request(a.method, a.url, **send_kw) as resp:
                    status = resp.status
                    await resp.read()
            except asyncio.TimeoutError:
                err = "timeout"
            except Exception as exc:  # noqa: BLE001
                err = type(exc).__name__ or "error"
            done = loop.time()
            inflight -= 1
            results[i] = (t_off, (sent_at - start - t_off) * 1000.0,
                          (done - start - t_off) * 1000.0, (done - sent_at) * 1000.0, status, err)

        tasks = []
        for i, (t_off, _phase, _r) in enumerate(sched):
            delay = start + t_off - loop.time()
            if delay > 0:
                await asyncio.sleep(delay)
            lag = (loop.time() - start - t_off) * 1000.0
            max_lag_ms = max(max_lag_ms, lag)
            if inflight >= a.max_inflight:
                results[i] = (t_off, lag, 0.0, 0.0, 0, "overflow")
                continue
            inflight += 1
            max_inflight_seen = max(max_inflight_seen, inflight)
            tasks.append(asyncio.create_task(one(i, t_off)))
        drain = a.drain_sec if a.drain_sec is not None else a.timeout + 1
        await asyncio.sleep(0)
        pending = [t for t in tasks if not t.done()]
        if pending:
            await asyncio.wait(pending, timeout=drain)
    return results, wall0, max_lag_ms, max_inflight_seen


def pct(vals, q):
    if not vals:
        return 0.0
    s = sorted(vals)
    idx = min(len(s) - 1, max(0, math.ceil(q * len(s)) - 1))
    return round(s[idx], 2)


def summarise(a, sched, results, wall0, max_lag_ms, max_inflight_seen):
    per_sec = defaultdict(lambda: defaultdict(list))
    counts = defaultdict(int)
    lat = defaultdict(list)
    goodput = 0
    rows = []
    for (t_off, phase, r), res in zip(sched, results):
        if res is None:  # still running after drain -> treat as timeout
            res = (t_off, 0.0, a.timeout * 1000.0, a.timeout * 1000.0, 0, "timeout")
        _, lag, latency, service, status, err = res
        cls = classify(status, err)
        counts[cls] += 1
        if cls not in ("client_overflow",):
            lat[cls].append(latency)
        ok_slo = cls == "2xx" and latency <= a.slo_ms
        goodput += ok_slo
        sec = int(t_off // a.sample_interval)
        b = per_sec[sec]
        b["phase"] = phase
        b["target"].append(r)
        b[cls].append(latency)
        b["all"].append(latency)
        b["good"].append(1 if ok_slo else 0)
        rows.append((round(wall0 + t_off, 3), round(t_off, 4), phase, cls, status, round(lag, 2),
                     round(latency, 2), round(service, 2), int(ok_slo), err))

    total = len(sched)
    succ = counts["2xx"]
    summary = {
        "generator": "open-loop-v3",
        "arrival": a.arrival,
        "seed": a.seed,
        "slo_ms": a.slo_ms,
        "duration_s": round(a.duration, 2),
        "total_sent": total,                       # == planned offered load (open loop)
        "total_success": succ,
        "total_conflicts": counts["409"],
        "total_rejected_429": counts["429"],
        "total_5xx": counts["5xx"],
        "total_timeouts": counts["timeout"],
        "total_conn_errors": counts["conn_error"],
        "total_other": counts["other"],
        "total_client_overflow": counts["client_overflow"],
        "total_failed": total - succ - counts["409"],
        "success_rate": round(succ / max(1, total), 4),
        "goodput_total": goodput,
        "goodput_ratio": round(goodput / max(1, total), 4),
        "goodput_rps_mean": round(goodput / max(a.duration, 1e-9), 2),
        # success-only latency (backward-compatible keys)
        "mean_latency_ms": round(sum(lat["2xx"]) / len(lat["2xx"]), 2) if lat["2xx"] else 0.0,
        "p50_latency_ms": pct(lat["2xx"], .50),
        "p95_latency_ms": pct(lat["2xx"], .95),
        "p99_latency_ms": pct(lat["2xx"], .99),
        "p95_latency_all_responses_ms": pct([x for k, v in lat.items() for x in v], .95),
        "p50_latency_429_ms": pct(lat["429"], .50),
        "generator_max_send_lag_ms": round(max_lag_ms, 2),
        "generator_max_inflight": max_inflight_seen,
        "generator_ok": max_lag_ms < 50 and counts["client_overflow"] == 0,
    }
    return summary, per_sec, rows


def write_outputs(a, summary, per_sec, rows, wall0):
    if a.discard_output:
        return
    import os
    if a.output:
        with open(a.output, "w", newline="") as f:
            w = csv.writer(f)
            w.writerow(["timestamp_epoch", "elapsed_s", "phase_name", "target_rps", "sent", "success",
                        "conflicts", "failed", "achieved_rps", "mean_latency_ms", "p50_latency_ms",
                        "p95_latency_ms", "p99_latency_ms",
                        "rejected_429", "errors_5xx", "timeouts", "conn_errors", "client_overflow",
                        "goodput", "p95_all_ms"])
            for sec in sorted(per_sec):
                b = per_sec[sec]
                s2 = b["2xx"]
                sent = len(b["all"]) + len(b["client_overflow"])
                failed = sent - len(s2) - len(b["409"])
                w.writerow([int(wall0 + sec * a.sample_interval), round(sec * a.sample_interval, 1), b["phase"],
                            round(sum(b["target"]) / len(b["target"]), 1), sent, len(s2), len(b["409"]), failed,
                            round(sent / a.sample_interval, 1),
                            round(sum(s2) / len(s2), 2) if s2 else 0.0, pct(s2, .5), pct(s2, .95), pct(s2, .99),
                            len(b["429"]), len(b["5xx"]), len(b["timeout"]), len(b["conn_error"]),
                            len(b["client_overflow"]), sum(b["good"]), pct(b["all"], .95)])
    req_path = a.requests_output or (os.path.join(os.path.dirname(a.output), "requests.csv") if a.output else None)
    if req_path:
        with open(req_path, "w", newline="") as f:
            w = csv.writer(f)
            w.writerow(["scheduled_epoch", "t_offset_s", "phase_name", "class", "status", "send_lag_ms",
                        "latency_ms", "service_ms", "within_slo", "error"])
            w.writerows(rows)
    if a.summary_json:
        with open(a.summary_json, "w") as f:
            json.dump(summary, f, indent=2)


def main(argv=None):
    a = parse_args(argv)
    headers = {"User-Agent": "cloud-dynamics-loadgen/3.0", "Accept": "application/json"}
    if a.data:
        headers["Content-Type"] = a.content_type
    for h in a.header:
        if ":" in h:
            k, v = h.split(":", 1)
            headers[k.strip()] = v.strip()
    body = a.data.encode() if a.data else None
    sched = build_schedule(a)
    print("=================================================================")
    print(" Open-loop load generator v3")
    print(f" Target   : {a.method} {a.url}")
    print(f" Profile  : {a.profile} ({a.duration:.1f}s, arrivals={a.arrival}, seed={a.seed})")
    print(f" Planned  : {len(sched)} requests | SLO {a.slo_ms:.0f} ms | timeout {a.timeout}s")
    print("=================================================================")
    if a.dry_run:
        return 0
    results, wall0, lag, maxinf = asyncio.run(run(a, sched, headers, body))
    summary, per_sec, rows = summarise(a, sched, results, wall0, lag, maxinf)
    write_outputs(a, summary, per_sec, rows, wall0)
    print(json.dumps(summary, indent=2))
    if not summary["generator_ok"]:
        print("WARNING: generator fell behind its schedule (send lag >= 50 ms or client overflow). "
              "Run the generator on a stronger machine or split the load; this run is not valid.",
              file=sys.stderr)
        return 3
    return 0


if __name__ == "__main__":
    sys.exit(main())
