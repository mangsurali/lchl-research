import React, { useState } from "react";
import { executeBenchmarkRequest, BenchmarkResponse } from "../lib/api";
import { Zap, Play, CheckCircle, AlertTriangle } from "lucide-react";

interface BurstRunnerProps {
  getRequestParams: () => {
    endpoint: string;
    method: "GET" | "POST";
    body?: any;
    headers?: Record<string, string>;
  };
}

interface BurstStats {
  total: number;
  success: number;
  conflicts: number;
  errors: number;
  min: number;
  avg: number;
  p50: number;
  p95: number;
  p99: number;
  max: number;
  latencies: number[];
}

export const BurstRunner: React.FC<BurstRunnerProps> = ({ getRequestParams }) => {
  const [concurrency, setConcurrency] = useState<number>(20);
  const [isRunning, setIsRunning] = useState<boolean>(false);
  const [stats, setStats] = useState<BurstStats | null>(null);

  const runBurst = async () => {
    setIsRunning(true);
    const { endpoint, method, body, headers } = getRequestParams();

    const promises: Promise<BenchmarkResponse>[] = [];
    for (let i = 0; i < concurrency; i++) {
      promises.push(executeBenchmarkRequest(endpoint, method, body, undefined, headers));
    }

    const results = await Promise.all(promises);

    const latencies = results.map((r) => r.clientRttMs).sort((a, b) => a - b);
    const success = results.filter((r) => r.statusCode >= 200 && r.statusCode < 300).length;
    const conflicts = results.filter((r) => r.statusCode === 409).length;
    const errors = results.length - success - conflicts;

    const sum = latencies.reduce((acc, curr) => acc + curr, 0);
    const avg = Math.round((sum / latencies.length) * 100) / 100;
    const min = latencies[0] || 0;
    const max = latencies[latencies.length - 1] || 0;

    const getPercentile = (p: number) => {
      const idx = Math.min(latencies.length - 1, Math.floor((p / 100) * latencies.length));
      return latencies[idx] || 0;
    };

    setStats({
      total: concurrency,
      success,
      conflicts,
      errors,
      min,
      avg,
      p50: getPercentile(50),
      p95: getPercentile(95),
      p99: getPercentile(99),
      max,
      latencies,
    });

    setIsRunning(false);
  };

  return (
    <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h3 className="text-xs font-semibold text-slate-400 uppercase tracking-wider flex items-center gap-1.5">
            <Zap className="w-3.5 h-3.5 text-amber-400" />
            Parallel Concurrency Burst Test
          </h3>
          <p className="text-xs text-slate-400">
            Dispatch concurrent requests simultaneously to measure lock contention & p95/p99 tail latency.
          </p>
        </div>

        <div className="flex items-center space-x-3">
          <div className="flex items-center space-x-1.5 bg-slate-950 border border-slate-800 rounded-lg p-1 text-xs">
            {[5, 10, 20, 50].map((num) => (
              <button
                key={num}
                type="button"
                onClick={() => setConcurrency(num)}
                className={`px-2.5 py-1 rounded font-mono font-medium ${
                  concurrency === num
                    ? "bg-indigo-600 text-white"
                    : "text-slate-400 hover:text-slate-200"
                }`}
              >
                {num}x
              </button>
            ))}
          </div>

          <button
            type="button"
            disabled={isRunning}
            onClick={runBurst}
            className="px-4 py-2 bg-indigo-600 hover:bg-indigo-500 disabled:bg-slate-800 text-white text-xs font-bold rounded-lg flex items-center gap-1.5 transition-colors shadow-lg shadow-indigo-600/20"
          >
            {isRunning ? (
              <div className="w-3.5 h-3.5 border-2 border-white border-t-transparent rounded-full animate-spin" />
            ) : (
              <Play className="w-3.5 h-3.5 fill-current" />
            )}
            <span>{isRunning ? "Testing..." : `Fire ${concurrency} Requests`}</span>
          </button>
        </div>
      </div>

      {stats && (
        <div className="bg-slate-950 border border-slate-800 rounded-lg p-4 space-y-3 font-mono">
          <div className="grid grid-cols-2 sm:grid-cols-6 gap-3 text-center">
            <div className="bg-slate-900/60 p-2 rounded-md">
              <span className="text-[10px] text-slate-400 block uppercase">Min RTT</span>
              <span className="text-slate-200 font-bold text-sm">{stats.min} ms</span>
            </div>
            <div className="bg-slate-900/60 p-2 rounded-md">
              <span className="text-[10px] text-slate-400 block uppercase">Avg RTT</span>
              <span className="text-slate-200 font-bold text-sm">{stats.avg} ms</span>
            </div>
            <div className="bg-slate-900/60 p-2 rounded-md border border-indigo-500/30">
              <span className="text-[10px] text-indigo-400 block uppercase font-bold">p50</span>
              <span className="text-indigo-300 font-bold text-sm">{stats.p50} ms</span>
            </div>
            <div className="bg-slate-900/60 p-2 rounded-md border border-amber-500/30">
              <span className="text-[10px] text-amber-400 block uppercase font-bold">p95</span>
              <span className="text-amber-300 font-bold text-sm">{stats.p95} ms</span>
            </div>
            <div className="bg-slate-900/60 p-2 rounded-md border border-rose-500/30">
              <span className="text-[10px] text-rose-400 block uppercase font-bold">p99</span>
              <span className="text-rose-300 font-bold text-sm">{stats.p99} ms</span>
            </div>
            <div className="bg-slate-900/60 p-2 rounded-md">
              <span className="text-[10px] text-slate-400 block uppercase">Max RTT</span>
              <span className="text-slate-200 font-bold text-sm">{stats.max} ms</span>
            </div>
          </div>

          <div className="flex items-center justify-between text-xs pt-1 border-t border-slate-900">
            <div className="flex items-center space-x-4">
              <span className="text-emerald-400 flex items-center gap-1">
                <CheckCircle className="w-3.5 h-3.5" /> Success: {stats.success}
              </span>
              {stats.conflicts > 0 && (
                <span className="text-amber-400 flex items-center gap-1">
                  <AlertTriangle className="w-3.5 h-3.5" /> 409 Lock Contention: {stats.conflicts}
                </span>
              )}
              {stats.errors > 0 && <span className="text-rose-400">Errors: {stats.errors}</span>}
            </div>
            <span className="text-slate-500 text-[11px]">
              Lock wait time amplification observable in p95/p99
            </span>
          </div>
        </div>
      )}
    </div>
  );
};
