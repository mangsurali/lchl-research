"use client";

import React, { useState } from "react";
import { Navbar } from "../../components/Navbar";
import { WorkloadSelector, WorkloadKey, WORKLOAD_OPTIONS } from "../../components/WorkloadSelector";
import { ParametersForm } from "../../components/ParametersForm";
import { RealTimeMetricsPanel } from "../../components/RealTimeMetricsPanel";
import { BurstRunner } from "../../components/BurstRunner";
import { ScenarioBenchmarkRunner } from "../../components/ScenarioBenchmarkRunner";
import { executeBenchmarkRequest, BenchmarkResponse } from "../../lib/api";
import { Play, Sparkles, Terminal, Zap, Flame, Radio } from "lucide-react";

export default function DashboardPage() {
  const [activeTab, setActiveTab] = useState<"single" | "scenario">("scenario");

  const [workloadKey, setWorkloadKey] = useState<WorkloadKey>("light_healthz");
  const [productId, setProductId] = useState<number>(1);
  const [bypassCache, setBypassCache] = useState<boolean>(false);
  const [analyticsDays, setAnalyticsDays] = useState<number>(7);
  const [cpuIterations, setCpuIterations] = useState<number>(2000);
  const [isHotSku, setIsHotSku] = useState<boolean>(true);
  const [orderQuantity, setOrderQuantity] = useState<number>(1);

  const [isLoading, setIsLoading] = useState<boolean>(false);
  const [response, setResponse] = useState<BenchmarkResponse | null>(null);

  const getRequestParams = () => {
    switch (workloadKey) {
      case "light_healthz":
        return { endpoint: "/healthz", method: "GET" as const };
      case "light_ping":
        return { endpoint: "/api/v1/ping", method: "GET" as const };
      case "medium_product":
        return { endpoint: `/api/v1/products/${productId}`, method: "GET" as const };
      case "medium_history":
        return { endpoint: "/api/v1/orders/my-history", method: "GET" as const };
      case "medium_order_std":
        return {
          endpoint: "/api/v1/orders",
          method: "POST" as const,
          body: {
            items: [
              { product_id: 5, quantity: orderQuantity },
              { product_id: 12, quantity: 1 },
            ],
          },
        };
      case "heavy_analytics":
        return {
          endpoint: `/api/v1/analytics/reports?bypass_cache=${bypassCache}&days=${analyticsDays}`,
          method: "GET" as const,
        };
      case "heavy_cpu":
        return {
          endpoint: `/api/v1/compute/hash-verify?iterations=${cpuIterations}`,
          method: "POST" as const,
          body: { iterations: cpuIterations },
        };
      case "heavy_lock":
        return {
          endpoint: "/api/v1/orders/sync",
          method: "POST" as const,
          body: {
            items: [
              {
                product_id: isHotSku ? 1 : Math.floor(Math.random() * 40) + 10,
                quantity: 1,
              },
            ],
          },
        };
      case "async_queue":
        return {
          endpoint: "/api/v1/orders/async",
          method: "POST" as const,
          body: {
            items: [
              { product_id: 2, quantity: orderQuantity },
              { product_id: 8, quantity: 1 },
            ],
          },
        };
      default:
        return { endpoint: "/healthz", method: "GET" as const };
    }
  };

  const handleRunSingle = async () => {
    setIsLoading(true);
    const params = getRequestParams();
    const res = await executeBenchmarkRequest(params.endpoint, params.method, params.body);
    setResponse(res);
    setIsLoading(false);
  };

  const activeOption = WORKLOAD_OPTIONS.find((o) => o.key === workloadKey);

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex flex-col">
      <Navbar />

      <main className="flex-1 max-w-7xl w-full mx-auto px-4 sm:px-6 lg:px-8 py-8 space-y-8">
        {/* Header Hero */}
        <div className="bg-gradient-to-r from-slate-900 via-indigo-950/40 to-slate-900 border border-slate-800 rounded-2xl p-6 sm:p-8 flex flex-col md:flex-row justify-between items-start md:items-center gap-6">
          <div className="space-y-2 max-w-2xl">
            <div className="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-indigo-500/10 border border-indigo-500/20 text-indigo-400 text-xs font-semibold">
              <Sparkles className="w-3.5 h-3.5" />
              Interactive Workload Experimentation Studio
            </div>
            <h2 className="text-2xl sm:text-3xl font-extrabold text-white tracking-tight">
              Evaluate Latency, Contention & Throttling
            </h2>
            <p className="text-sm text-slate-400 leading-relaxed">
              Targeted workload slicing across baseline network stack, indexed caching, CPU CFS quota exhaustion, and row-level pessimistic locking contention under the Linkerd service mesh. Run directly or from remote devices across the network.
            </p>
          </div>

          {activeTab === "single" && (
            <div className="flex flex-col sm:flex-row gap-3 w-full md:w-auto">
              <button
                type="button"
                onClick={handleRunSingle}
                disabled={isLoading}
                className="px-6 py-3.5 bg-gradient-to-r from-indigo-600 to-indigo-500 hover:from-indigo-500 hover:to-indigo-400 disabled:from-slate-800 disabled:to-slate-800 text-white font-bold text-sm rounded-xl flex items-center justify-center gap-2 shadow-xl shadow-indigo-500/25 transition-all"
              >
                {isLoading ? (
                  <div className="w-4 h-4 border-2 border-white border-t-transparent rounded-full animate-spin" />
                ) : (
                  <Play className="w-4 h-4 fill-current" />
                )}
                <span>Execute Single Request</span>
              </button>
            </div>
          )}
        </div>

        {/* Tab Switcher Navigation */}
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-800 pb-3">
          <button
            type="button"
            onClick={() => setActiveTab("scenario")}
            className={`px-4 py-2.5 rounded-xl text-xs font-bold flex items-center gap-2 transition-all ${
              activeTab === "scenario"
                ? "bg-amber-500/20 text-amber-300 border border-amber-500/40 ring-1 ring-amber-500/30"
                : "bg-slate-900 text-slate-400 border border-slate-800 hover:border-slate-700 hover:text-slate-200"
            }`}
          >
            <Flame className="w-4 h-4 text-amber-400" />
            <span>Multi-Phase Surge Scenario Engine</span>
            <span className="px-1.5 py-0.5 rounded bg-amber-500/20 text-amber-300 text-[10px] font-mono">
              Remote-Ready (.env)
            </span>
          </button>

          <button
            type="button"
            onClick={() => setActiveTab("single")}
            className={`px-4 py-2.5 rounded-xl text-xs font-bold flex items-center gap-2 transition-all ${
              activeTab === "single"
                ? "bg-indigo-600 text-white shadow-lg shadow-indigo-600/20"
                : "bg-slate-900 text-slate-400 border border-slate-800 hover:border-slate-700 hover:text-slate-200"
            }`}
          >
            <Zap className="w-4 h-4 text-indigo-400" />
            <span>Interactive Route Explorer & Burst</span>
          </button>
        </div>

        {/* TAB 1: Multi-Phase Scenario Engine (Instant Step Spike, Oscillation, Super-Spike) */}
        {activeTab === "scenario" && (
          <div className="space-y-6">
            <ScenarioBenchmarkRunner />
          </div>
        )}

        {/* TAB 2: Single Route Explorer & Simple Burst Runner */}
        {activeTab === "single" && (
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-8">
            {/* Left Column: Workload Selection & Parameters */}
            <div className="lg:col-span-5 space-y-6">
              <div className="bg-slate-900 border border-slate-800 rounded-2xl p-5 space-y-5">
                <WorkloadSelector selectedKey={workloadKey} onSelect={setWorkloadKey} />

                {activeOption && (
                  <div className="p-3 bg-slate-950 border border-slate-800/80 rounded-xl space-y-1 text-xs">
                    <div className="flex items-center justify-between text-slate-400 font-mono">
                      <span className="font-bold text-indigo-400">{activeOption.method}</span>
                      <span className="text-slate-500">{activeOption.category} Tier</span>
                    </div>
                    <p className="text-slate-300 font-mono text-[11px] break-all">{activeOption.endpoint}</p>
                    <p className="text-slate-400 text-xs pt-1">{activeOption.description}</p>
                  </div>
                )}

                <ParametersForm
                  workloadKey={workloadKey}
                  productId={productId}
                  setProductId={setProductId}
                  bypassCache={bypassCache}
                  setBypassCache={setBypassCache}
                  analyticsDays={analyticsDays}
                  setAnalyticsDays={setAnalyticsDays}
                  cpuIterations={cpuIterations}
                  setCpuIterations={setCpuIterations}
                  isHotSku={isHotSku}
                  setIsHotSku={setIsHotSku}
                  orderQuantity={orderQuantity}
                  setOrderQuantity={setOrderQuantity}
                />
              </div>

              {/* Quick CLI Reference */}
              <div className="bg-slate-900/60 border border-slate-800 rounded-2xl p-5 space-y-3">
                <h4 className="text-xs font-semibold text-slate-400 uppercase tracking-wider flex items-center gap-1.5">
                  <Terminal className="w-3.5 h-3.5 text-slate-300" />
                  Live Mesh Observation CLI
                </h4>
                <pre className="bg-slate-950 border border-slate-800 rounded-lg p-3 text-[11px] font-mono text-indigo-300 overflow-x-auto space-y-1">
                  <code># Live deploy stats</code>
                  <br />
                  <code>linkerd viz stat deploy -n benchmark-env</code>
                  <br />
                  <code># Tap real-time HTTP stream</code>
                  <br />
                  <code>linkerd viz tap deploy/app-backend -n benchmark-env</code>
                </pre>
              </div>
            </div>

            {/* Right Column: Real-Time Latency Metrics Panel & Burst Runner */}
            <div className="lg:col-span-7 space-y-6">
              <RealTimeMetricsPanel response={response} isLoading={isLoading} />
              <BurstRunner getRequestParams={getRequestParams} />
            </div>
          </div>
        )}
      </main>

      <footer className="border-t border-slate-900 bg-slate-950 py-6 text-center text-xs text-slate-500">
        High-Complexity Distributed Microservices Latency Benchmark System • Linkerd Service Mesh
      </footer>
    </div>
  );
}
