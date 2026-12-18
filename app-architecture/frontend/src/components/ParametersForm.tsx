import React from "react";
import { WorkloadKey } from "./WorkloadSelector";

interface ParametersFormProps {
  workloadKey: WorkloadKey;
  productId: number;
  setProductId: (id: number) => void;
  bypassCache: boolean;
  setBypassCache: (b: boolean) => void;
  analyticsDays: number;
  setAnalyticsDays: (d: number) => void;
  cpuIterations: number;
  setCpuIterations: (iter: number) => void;
  isHotSku: boolean;
  setIsHotSku: (hot: boolean) => void;
  orderQuantity: number;
  setOrderQuantity: (qty: number) => void;
}

export const ParametersForm: React.FC<ParametersFormProps> = ({
  workloadKey,
  productId,
  setProductId,
  bypassCache,
  setBypassCache,
  analyticsDays,
  setAnalyticsDays,
  cpuIterations,
  setCpuIterations,
  isHotSku,
  setIsHotSku,
  orderQuantity,
  setOrderQuantity,
}) => {
  return (
    <div className="bg-slate-900/60 border border-slate-800 rounded-xl p-4 space-y-4">
      <h3 className="text-xs font-semibold text-slate-400 uppercase tracking-wider">
        Workload Tuning & Parameters
      </h3>

      {/* Product Read */}
      {workloadKey === "medium_product" && (
        <div className="space-y-2">
          <label className="text-xs text-slate-300 font-medium">Product ID (1 to 50):</label>
          <div className="flex items-center space-x-3">
            <input
              type="number"
              min="1"
              max="50"
              value={productId}
              onChange={(e) => setProductId(Math.max(1, Math.min(50, parseInt(e.target.value) || 1)))}
              className="w-28 bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-sm font-mono text-white focus:ring-1 focus:ring-indigo-500"
            />
            <span className="text-xs text-slate-500">
              ID 1 is Hot SKU-0001 (High Contention Target)
            </span>
          </div>
        </div>
      )}

      {/* Analytics Reports */}
      {workloadKey === "heavy_analytics" && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div className="space-y-2">
            <label className="text-xs text-slate-300 font-medium">Bypass Redis Cache:</label>
            <div className="flex items-center space-x-3">
              <button
                type="button"
                onClick={() => setBypassCache(!bypassCache)}
                className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                  bypassCache
                    ? "bg-rose-500/20 text-rose-400 border border-rose-500/30"
                    : "bg-emerald-500/20 text-emerald-400 border border-emerald-500/30"
                }`}
              >
                {bypassCache ? "Bypass ENABLED (Force Heavy DB Aggregation)" : "Bypass DISABLED (Allow Redis Cache)"}
              </button>
            </div>
          </div>
          <div className="space-y-2">
            <label className="text-xs text-slate-300 font-medium">History Window (Days):</label>
            <select
              value={analyticsDays}
              onChange={(e) => setAnalyticsDays(parseInt(e.target.value))}
              className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-xs text-slate-200"
            >
              <option value={7}>7 Days (Default window)</option>
              <option value={14}>14 Days</option>
              <option value={30}>30 Days (Maximum buffer scan)</option>
            </select>
          </div>
        </div>
      )}

      {/* CPU Bound Compute */}
      {workloadKey === "heavy_cpu" && (
        <div className="space-y-3">
          <div className="flex justify-between items-center text-xs">
            <span className="text-slate-300 font-medium">Compute Iterations (PBKDF2):</span>
            <span className="font-mono text-amber-400 font-bold">{cpuIterations} rounds</span>
          </div>
          <input
            type="range"
            min="500"
            max="5000"
            step="250"
            value={cpuIterations}
            onChange={(e) => setCpuIterations(parseInt(e.target.value))}
            className="w-full accent-amber-500 cursor-pointer"
          />
          <p className="text-xs text-slate-400">
            Higher iterations saturate the 500m CPU limit, triggering CFS scheduler throttling.
          </p>
        </div>
      )}

      {/* Heavy Lock Order (Row Locking) */}
      {workloadKey === "heavy_lock" && (
        <div className="space-y-3">
          <label className="text-xs text-slate-300 font-medium">Target Row Lock Contention SKU:</label>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              onClick={() => setIsHotSku(true)}
              className={`px-3 py-2 rounded-lg text-xs font-semibold border ${
                isHotSku
                  ? "bg-rose-500/20 text-rose-300 border-rose-500/50 ring-1 ring-rose-500"
                  : "bg-slate-950 text-slate-400 border-slate-800 hover:border-slate-700"
              }`}
            >
              🔥 Hot SKU-0001 (High Contention & Lock Wait)
            </button>
            <button
              type="button"
              onClick={() => setIsHotSku(false)}
              className={`px-3 py-2 rounded-lg text-xs font-semibold border ${
                !isHotSku
                  ? "bg-indigo-500/20 text-indigo-300 border-indigo-500/50 ring-1 ring-indigo-500"
                  : "bg-slate-950 text-slate-400 border-slate-800 hover:border-slate-700"
              }`}
            >
              🎲 Random SKU (Distributed Row Locks)
            </button>
          </div>
          <p className="text-xs text-slate-400">
            {isHotSku
              ? "All concurrent requests will compete for the exact same row lock (SKU-0001, id 1). High p99 tail latency expected."
              : "Requests target random SKUs, dispersing row locks across different rows."}
          </p>
        </div>
      )}

      {/* Orders creation (Standard / Async) */}
      {(workloadKey === "medium_order_std" || workloadKey === "async_queue") && (
        <div className="flex items-center space-x-4">
          <div className="space-y-1">
            <label className="text-xs text-slate-300 font-medium">Order Quantity:</label>
            <input
              type="number"
              min="1"
              max="10"
              value={orderQuantity}
              onChange={(e) => setOrderQuantity(Math.max(1, parseInt(e.target.value) || 1))}
              className="w-24 bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-xs font-mono text-white"
            />
          </div>
          <p className="text-xs text-slate-400 pt-5">
            {workloadKey === "async_queue"
              ? "Will return 202 Accepted immediately; background worker will consume from Redis Stream."
              : "Synchronous multi-table insert and stock deduction via PgBouncer."}
          </p>
        </div>
      )}

      {/* Light endpoints */}
      {(workloadKey === "light_healthz" || workloadKey === "light_ping" || workloadKey === "medium_history") && (
        <p className="text-xs text-slate-400 italic">
          No external parameters required for this endpoint. Measures raw latency and overhead.
        </p>
      )}
    </div>
  );
};
