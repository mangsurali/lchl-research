import React from "react";
import { BenchmarkResponse } from "../lib/api";
import { CheckCircle2, AlertTriangle, XCircle, Clock, Server, Globe, Database } from "lucide-react";

interface RealTimeMetricsPanelProps {
  response: BenchmarkResponse | null;
  isLoading: boolean;
}

export const RealTimeMetricsPanel: React.FC<RealTimeMetricsPanelProps> = ({ response, isLoading }) => {
  if (isLoading) {
    return (
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-8 flex flex-col items-center justify-center space-y-3">
        <div className="w-8 h-8 border-2 border-indigo-500 border-t-transparent rounded-full animate-spin" />
        <p className="text-xs font-mono text-slate-400">Measuring round-trip latency & server timings...</p>
      </div>
    );
  }

  if (!response) {
    return (
      <div className="bg-slate-900/50 border border-slate-800/80 rounded-xl p-8 text-center text-slate-500 text-xs font-mono">
        No benchmark requests dispatched yet. Select a workload and click "Run Benchmark Test".
      </div>
    );
  }

  const isSuccess = response.statusCode >= 200 && response.statusCode < 300;
  const isConflict = response.statusCode === 409;

  // Visual latency proportions
  const total = Math.max(0.1, response.clientRttMs);
  const serverPct = Math.min(100, Math.max(5, (response.serverTimeMs / total) * 100));
  const networkPct = Math.max(0, 100 - serverPct);

  return (
    <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-5">
      {/* Top Bar: Status, RTT, Cache */}
      <div className="flex flex-wrap items-center justify-between gap-4 pb-4 border-b border-slate-800">
        <div className="flex items-center space-x-3">
          <span
            className={`px-3 py-1 rounded-full text-xs font-bold font-mono border flex items-center gap-1.5 ${
              isSuccess
                ? "bg-emerald-500/10 text-emerald-400 border-emerald-500/30"
                : isConflict
                ? "bg-amber-500/10 text-amber-400 border-amber-500/30"
                : "bg-rose-500/10 text-rose-400 border-rose-500/30"
            }`}
          >
            {isSuccess ? <CheckCircle2 className="w-3.5 h-3.5" /> : isConflict ? <AlertTriangle className="w-3.5 h-3.5" /> : <XCircle className="w-3.5 h-3.5" />}
            HTTP {response.statusCode || "ERR"}
          </span>

          {response.cacheStatus !== "N/A" && (
            <span
              className={`px-2.5 py-1 rounded-md text-xs font-bold font-mono border flex items-center gap-1 ${
                response.cacheStatus === "HIT"
                  ? "bg-emerald-500/20 text-emerald-400 border-emerald-500/40"
                  : response.cacheStatus === "MISS"
                  ? "bg-amber-500/20 text-amber-400 border-amber-500/40"
                  : "bg-rose-500/20 text-rose-400 border-rose-500/40"
              }`}
            >
              <Database className="w-3 h-3" />
              CACHE: {response.cacheStatus}
            </span>
          )}
        </div>

        <div className="flex items-center space-x-6 text-xs font-mono">
          <div>
            <span className="text-slate-400 block text-[10px] uppercase">Client RTT</span>
            <span className="text-white font-bold text-base">{response.clientRttMs} ms</span>
          </div>
          <div>
            <span className="text-slate-400 block text-[10px] uppercase">Server Compute</span>
            <span className="text-indigo-400 font-bold text-base">{response.serverTimeMs} ms</span>
          </div>
          <div>
            <span className="text-slate-400 block text-[10px] uppercase">Network / Mesh</span>
            <span className="text-sky-400 font-bold text-base">{response.networkRttMs} ms</span>
          </div>
        </div>
      </div>

      {/* Latency Breakdown Bar */}
      <div className="space-y-2">
        <div className="flex justify-between text-xs font-mono text-slate-400">
          <span className="flex items-center gap-1">
            <Server className="w-3 h-3 text-indigo-400" />
            Server Processing: {response.serverTimeMs} ms ({Math.round(serverPct)}%)
          </span>
          <span className="flex items-center gap-1">
            <Globe className="w-3 h-3 text-sky-400" />
            Network & Linkerd Proxy: {response.networkRttMs} ms ({Math.round(networkPct)}%)
          </span>
        </div>
        <div className="h-3 w-full bg-slate-800 rounded-full overflow-hidden flex">
          <div
            style={{ width: `${serverPct}%` }}
            className="h-full bg-indigo-500 transition-all duration-300"
            title={`Server: ${response.serverTimeMs}ms`}
          />
          <div
            style={{ width: `${networkPct}%` }}
            className="h-full bg-sky-500 transition-all duration-300"
            title={`Network/Proxy: ${response.networkRttMs}ms`}
          />
        </div>
      </div>

      {/* Response Payload Preview */}
      <div className="space-y-1.5">
        <span className="text-xs font-semibold text-slate-400 uppercase tracking-wider block">
          Response Body Preview
        </span>
        <pre className="bg-slate-950 border border-slate-800 rounded-lg p-3 text-xs font-mono text-slate-300 overflow-x-auto max-h-48">
          {JSON.stringify(response.data || response.error, null, 2)}
        </pre>
      </div>
    </div>
  );
};
