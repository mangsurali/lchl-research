#!/usr/bin/env python3
"""
Disaggregated Prometheus metrics collector for the microservices benchmark suite.
Preserves service and pod labels without blind aggregation.
Generates:
  1. metrics/<metric>.csv         - Granular per-pod/service time series with service & pod labels
  2. service_metrics.csv          - Long/Tidy format dataset: (timestamp, service, pod, ...metrics)
  3. combined.csv                 - Wide format dataset: workload + <metric>__<service> columns
  4. collection-metadata.json     - Discovery inventory of all services and pods
"""
import argparse, csv, json, os, re, sys, time
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import urlopen, Request

KNOWN_SERVICES = [
    "app-backend",
    "app-worker",
    "app-frontend",
    "holistic-orchestrator",
    "pgbouncer",
    "redis",
    "keycloak",
    "postgres"
]

def parse_env(path):
    out = {}
    for raw in Path(path).read_text().splitlines():
        s = raw.strip()
        if not s or s.startswith("#") or "=" not in s:
            continue
        k, v = s.split("=", 1)
        out[k.strip()] = v.strip().strip('"').strip("'")
    return out

def prom_range(base, query, start, end, step):
    qs = urlencode({"query": query, "start": start, "end": end, "step": step})
    req = Request(base.rstrip("/") + "/api/v1/query_range?" + qs, headers={"User-Agent": "cloud-dynamics-metrics/2.0"})
    with urlopen(req, timeout=30) as r:
        obj = json.load(r)
    if obj.get("status") != "success":
        raise RuntimeError(obj)
    return obj.get("data", {}).get("result", [])

def resolve_service(labels):
    """Deterministically maps Prometheus labels to one of the benchmark services."""
    # 1. Container label
    container = labels.get("container", "")
    if container and container not in ("POD", "linkerd-proxy", "linkerd-init"):
        for svc in ("app-backend", "app-worker", "app-frontend", "holistic-orchestrator", "orchestrator", "pgbouncer", "redis", "keycloak"):
            if svc in container:
                return "holistic-orchestrator" if svc == "orchestrator" else svc
        if "postgres" in container:
            return "postgres"

    # 2. Pod name prefix
    pod = labels.get("pod", "")
    for svc in ("app-backend", "app-worker", "app-frontend", "holistic-orchestrator", "pgbouncer", "redis", "keycloak"):
        if pod.startswith(svc):
            return svc
    if pod.startswith("postgres"):
        return "postgres"

    # 3. Destination or workload labels (Linkerd telemetry)
    for k in ("dst_deployment", "dst_service", "app", "service", "job"):
        val = labels.get(k, "")
        for svc in ("app-backend", "app-worker", "app-frontend", "holistic-orchestrator", "pgbouncer", "redis", "keycloak"):
            if svc in val:
                return svc
        if "postgres" in val:
            return "postgres"

    # 4. Fallback: check query or job
    job = labels.get("job", "")
    if "postgres" in job or "pgbouncer" in job or "redis" in job:
        for svc in ("postgres", "pgbouncer", "redis"):
            if svc in job:
                return svc

    return pod if pod else "infrastructure"

def nearest_val(by_ts, t, tol=2.0):
    if not by_ts:
        return ""
    candidates = [k for k in by_ts if abs(k - t) <= tol]
    if not candidates:
        return ""
    k = min(candidates, key=lambda x: abs(x - t))
    return by_ts[k]

def load_csv(path):
    if not os.path.exists(path):
        return []
    with open(path, newline="") as f:
        return list(csv.DictReader(f))

def main():
    p = argparse.ArgumentParser(description="Collect disaggregated multi-service Prometheus metrics")
    p.add_argument("--experiment", required=True, help="Path to experiment results directory")
    p.add_argument("--prometheus-url", required=True, help="Prometheus base URL")
    p.add_argument("--namespace", default="benchmark-env", help="Kubernetes namespace")
    p.add_argument("--queries", required=True, help="Path to metrics.env query definitions")
    p.add_argument("--app", help="Application name override (optional, defaults to entire namespace)")
    args = p.parse_args()

    exp = Path(args.experiment)
    win = parse_env(exp / "measurement-window.env")
    start = float(win["MEASUREMENT_START_EPOCH"])
    end = float(win["MEASUREMENT_END_EPOCH"])
    step = float(win.get("SAMPLE_INTERVAL", "1"))
    qenv = parse_env(args.queries)

    outdir = exp / "metrics"
    outdir.mkdir(exist_ok=True)

    # Discovered inventory
    discovered_services = set()
    discovered_pods = {}   # service -> set of pods
    status = []

    # Data structures:
    # raw_by_metric: metric_name -> list of dict(epoch, elapsed, service, pod, val)
    raw_by_metric = {}
    
    # service_time_series: (round(epoch), service) -> dict(metric_name -> sum/agg value)
    service_summary = {}

    # pod_time_series: (round(epoch), service, pod) -> dict(metric_name -> val)
    pod_time_series = {}

    print(f"--> Collecting Prometheus metrics for window: {start} to {end} (step: {step}s)...")

    for metric_name, query_tpl in qenv.items():
        q = query_tpl.replace("__NAMESPACE__", args.namespace)
        if args.app:
            q = q.replace("__APP__", re.escape(args.app))
        
        parsed_rows = []
        try:
            results = prom_range(args.prometheus_url, q, start, end, step)
            for item in results:
                labels = item.get("metric", {})
                svc = resolve_service(labels)
                pod = labels.get("pod", svc)
                
                discovered_services.add(svc)
                discovered_pods.setdefault(svc, set()).add(pod)

                for ts, val in item.get("values", []):
                    try:
                        fv = float(val)
                    except (ValueError, TypeError):
                        continue
                    ts_f = float(ts)
                    elapsed = round(ts_f - start, 1)
                    parsed_rows.append({
                        "timestamp_epoch": int(ts_f),
                        "elapsed_s": elapsed,
                        "service": svc,
                        "pod": pod,
                        "value": fv
                    })

                    # Index per pod
                    pod_key = (int(ts_f), svc, pod)
                    pod_time_series.setdefault(pod_key, {})[metric_name] = fv

                    # Aggregate per service (for wide format combined.csv)
                    svc_key = (int(ts_f), svc)
                    svc_summary_dict = service_summary.setdefault(svc_key, {})
                    # For rates and usages, accumulate per service; for latencies, take max
                    if "latency" in metric_name.lower():
                        svc_summary_dict[metric_name] = max(svc_summary_dict.get(metric_name, 0.0), fv)
                    elif "ratio" in metric_name.lower() or "success" in metric_name.lower():
                        # average ratio if multiple pods
                        curr = svc_summary_dict.setdefault(metric_name, [])
                        if isinstance(curr, list):
                            curr.append(fv)
                    else:
                        svc_summary_dict[metric_name] = svc_summary_dict.get(metric_name, 0.0) + fv

            # Resolve any list averages for ratios
            for (ts_val, svc_val), mdict in service_summary.items():
                if metric_name in mdict and isinstance(mdict[metric_name], list):
                    arr = mdict[metric_name]
                    mdict[metric_name] = sum(arr) / len(arr) if arr else 0.0

            raw_by_metric[metric_name] = parsed_rows
            status.append((metric_name, "ok", len(parsed_rows), q))

            # Write individual raw CSV with service & pod labels
            with open(outdir / f"{metric_name.lower()}.csv", "w", newline="") as f:
                w = csv.writer(f)
                w.writerow(["timestamp_epoch", "elapsed_s", "service", "pod", "value"])
                for r in parsed_rows:
                    w.writerow([r["timestamp_epoch"], r["elapsed_s"], r["service"], r["pod"], r["value"]])

        except Exception as e:
            status.append((metric_name, "error", 0, f"{q} | {str(e)}"))
            with open(outdir / f"{metric_name.lower()}.csv", "w", newline="") as f:
                w = csv.writer(f)
                w.writerow(["timestamp_epoch", "elapsed_s", "service", "pod", "value"])

    # Write collection status
    with open(outdir / "collection-status.csv", "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(["metric", "status", "rows", "query"])
        w.writerows(status)

    # -------------------------------------------------------------
    # 1. Generate service_metrics.csv [Long / Tidy Format per Service & Pod]
    # -------------------------------------------------------------
    # Load workload to map phase_name by timestamp/elapsed if available
    workload = load_csv(exp / "workload.csv")
    phase_by_epoch = {}
    for row in workload:
        phase_by_epoch[int(float(row["timestamp_epoch"]))] = row.get("phase_name", "Running")

    all_metric_names = list(qenv.keys())
    service_metrics_path = exp / "service_metrics.csv"
    with open(service_metrics_path, "w", newline="") as f:
        fieldnames = ["timestamp_epoch", "elapsed_s", "phase_name", "service", "pod"] + all_metric_names
        w = csv.DictWriter(f, fieldnames=fieldnames)
        w.writeheader()

        sorted_pod_keys = sorted(pod_time_series.keys(), key=lambda k: (k[0], k[1], k[2]))
        for (epoch_sec, svc, pod) in sorted_pod_keys:
            mvals = pod_time_series.get((epoch_sec, svc, pod), {})
            row_dict = {
                "timestamp_epoch": epoch_sec,
                "elapsed_s": round(epoch_sec - start, 1),
                "phase_name": phase_by_epoch.get(epoch_sec, ""),
                "service": svc,
                "pod": pod
            }
            for m in all_metric_names:
                row_dict[m] = mvals.get(m, "")
            w.writerow(row_dict)

    print(f"--> Created Long/Tidy multi-service dataset: {service_metrics_path}")

    # -------------------------------------------------------------
    # 2. Generate combined.csv [Wide Format with Service Labels]
    # -------------------------------------------------------------
    # Build per-service columns: <metric_name>__<service_name>
    discovered_known = sorted(list(discovered_services))
    wide_columns = []
    for svc in discovered_known:
        for m in all_metric_names:
            wide_columns.append(f"{m.lower()}__{svc.replace('-', '_')}")

    combined_path = exp / "combined.csv"
    with open(combined_path, "w", newline="") as f:
        base_cols = list(workload[0].keys()) if workload else ["timestamp_epoch", "elapsed_s"]
        fieldnames = base_cols + wide_columns
        w = csv.DictWriter(f, fieldnames=fieldnames)
        w.writeheader()

        # Build lookup: (metric, service) -> dict(epoch -> val)
        metric_svc_lookup = {}
        for (epoch_sec, svc), mdict in service_summary.items():
            for m, val in mdict.items():
                metric_svc_lookup.setdefault((m, svc), {})[epoch_sec] = val

        for row in workload:
            t = int(float(row["timestamp_epoch"]))
            out_row = dict(row)
            for svc in discovered_known:
                for m in all_metric_names:
                    col_name = f"{m.lower()}__{svc.replace('-', '_')}"
                    by_ts = metric_svc_lookup.get((m, svc), {})
                    out_row[col_name] = nearest_val(by_ts, t, tol=max(step, 1.0) * 2.0)
            w.writerow(out_row)

    print(f"--> Created Wide multi-service dataset: {combined_path}")

    # -------------------------------------------------------------
    # 3. Collection Metadata & Inventory
    # -------------------------------------------------------------
    discovered_pods_json = {k: sorted(list(v)) for k, v in discovered_pods.items()}
    summary = {
        "experiment_id": win.get("EXPERIMENT_ID", exp.name),
        "namespace": args.namespace,
        "prometheus_url": args.prometheus_url,
        "start_epoch": start,
        "end_epoch": end,
        "step": step,
        "discovered_services": sorted(list(discovered_services)),
        "discovered_pods": discovered_pods_json,
        "metrics_status": {n: {"status": s, "rows": r} for n, s, r, _ in status}
    }
    (outdir / "collection-metadata.json").write_text(json.dumps(summary, indent=2))
    print(f"--> Discovered Services ({len(discovered_services)}): {sorted(list(discovered_services))}")

if __name__ == "__main__":
    main()
