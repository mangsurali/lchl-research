import React, { useState, useEffect, useRef } from "react";
import { executeBenchmarkRequest } from "../lib/api";
import {
  Play,
  Square,
  RotateCcw,
  Download,
  Server,
  Zap,
  Flame,
  Clock,
  ShieldAlert,
  Sliders,
  CheckCircle2,
  AlertTriangle,
  XCircle,
  Wifi,
  ChevronDown,
  ChevronUp,
} from "lucide-react";

export interface ScenarioPhaseConfig {
  durationSec: number;
  rps: number;
  baseRps?: number;
  amplitudeRps?: number;
}

export interface ScenarioConfig {
  targetEndpoint: string;
  defaultTargetHost: string;
  hotSkuId: number;
  orderQuantity: number;
  phases: {
    warmup: ScenarioPhaseConfig;
    stepSpike: ScenarioPhaseConfig;
    oscillation: ScenarioPhaseConfig;
    superSpike: ScenarioPhaseConfig;
    cooldown: ScenarioPhaseConfig;
  };
}

export interface TimeSeriesPoint {
  second: number;
  phaseName: string;
  targetRps: number;
  actualRps: number;
  p50: number;
  p95: number;
  p99: number;
  conflicts: number;
  errors: number;
}

export const ScenarioBenchmarkRunner: React.FC = () => {
  // Config state
  const [envDefaults, setEnvDefaults] = useState<ScenarioConfig | null>(null);
  const [targetHost, setTargetHost] = useState<string>("");
  const [connectionStatus, setConnectionStatus] = useState<{
    tested: boolean;
    ok: boolean;
    latencyMs?: number;
    message?: string;
  }>({ tested: false, ok: false });

  // Scenario parameters
  const [targetEndpoint, setTargetEndpoint] = useState<string>("/api/v1/orders/sync");
  const [hotSkuId, setHotSkuId] = useState<number>(1);
  const [orderQuantity, setOrderQuantity] = useState<number>(1);

  // Phase configs
  const [warmup, setWarmup] = useState<ScenarioPhaseConfig>({ durationSec: 5, rps: 5 });
  const [stepSpike, setStepSpike] = useState<ScenarioPhaseConfig>({ durationSec: 10, rps: 45 });
  const [oscillation, setOscillation] = useState<ScenarioPhaseConfig>({
    durationSec: 12,
    rps: 20,
    baseRps: 20,
    amplitudeRps: 10,
  });
  const [superSpike, setSuperSpike] = useState<ScenarioPhaseConfig>({ durationSec: 8, rps: 70 });
  const [cooldown, setCooldown] = useState<ScenarioPhaseConfig>({ durationSec: 5, rps: 5 });

  // Execution state
  const [isRunning, setIsRunning] = useState<boolean>(false);
  const [currentPhase, setCurrentPhase] = useState<string>("IDLE");
  const [elapsedSeconds, setElapsedSeconds] = useState<number>(0);
  const [totalScenarioDuration, setTotalScenarioDuration] = useState<number>(40);
  const [timeSeries, setTimeSeries] = useState<TimeSeriesPoint[]>([]);
  const [showConfigDrawer, setShowConfigDrawer] = useState<boolean>(false);

  // Aggregated results
  const [finalSummary, setFinalSummary] = useState<{
    totalSent: number;
    success: number;
    conflicts: number;
    errors: number;
    p50: number;
    p95: number;
    p99: number;
    maxLatency: number;
  } | null>(null);

  const abortControllerRef = useRef<AbortController | null>(null);

  // 1. Fetch .env defaults from /api/scenario-config
  useEffect(() => {
    fetch("/api/scenario-config")
      .then((res) => res.json())
      .then((data: ScenarioConfig) => {
        setEnvDefaults(data);
        setTargetEndpoint(data.targetEndpoint);
        setTargetHost(data.defaultTargetHost || "");
        setHotSkuId(data.hotSkuId);
        setOrderQuantity(data.orderQuantity);
        setWarmup(data.phases.warmup);
        setStepSpike(data.phases.stepSpike);
        setOscillation(data.phases.oscillation);
        setSuperSpike(data.phases.superSpike);
        setCooldown(data.phases.cooldown);
      })
      .catch((err) => {
        console.warn("Could not load /api/scenario-config, using fallbacks:", err);
      });
  }, []);

  // Update total duration whenever phase durations change
  useEffect(() => {
    setTotalScenarioDuration(
      warmup.durationSec +
        stepSpike.durationSec +
        oscillation.durationSec +
        superSpike.durationSec +
        cooldown.durationSec
    );
  }, [warmup, stepSpike, oscillation, superSpike, cooldown]);

  // Reset to .env defaults
  const handleResetToEnv = () => {
    if (!envDefaults) return;
    setTargetEndpoint(envDefaults.targetEndpoint);
    setTargetHost(envDefaults.defaultTargetHost || "");
    setHotSkuId(envDefaults.hotSkuId);
    setOrderQuantity(envDefaults.orderQuantity);
    setWarmup(envDefaults.phases.warmup);
    setStepSpike(envDefaults.phases.stepSpike);
    setOscillation(envDefaults.phases.oscillation);
    setSuperSpike(envDefaults.phases.superSpike);
    setCooldown(envDefaults.phases.cooldown);
  };

  // Test reachability to target host
  const handleTestConnection = async () => {
    setConnectionStatus({ tested: true, ok: false, message: "Testing connectivity..." });
    const startTime = performance.now();
    try {
      const res = await executeBenchmarkRequest(
        "/healthz",
        "GET",
        undefined,
        undefined,
        undefined,
        targetHost
      );
      const rtt = Math.round((performance.now() - startTime) * 10) / 10;
      if (res.statusCode === 200) {
        setConnectionStatus({
          tested: true,
          ok: true,
          latencyMs: rtt,
          message: `Connected (${rtt} ms RTT to ${targetHost || "local proxy"})`,
        });
      } else {
        setConnectionStatus({
          tested: true,
          ok: false,
          message: `Endpoint returned HTTP ${res.statusCode}: ${res.error || "error"}`,
        });
      }
    } catch (err: any) {
      setConnectionStatus({
        tested: true,
        ok: false,
        message: err.message || "Failed to reach host",
      });
    }
  };

  // Calculate target RPS at current second
  const getPhaseAndTargetRps = (
    sec: number
  ): { phaseName: string; targetRps: number } => {
    const tWarmup = warmup.durationSec;
    const tSpike = tWarmup + stepSpike.durationSec;
    const tOsc = tSpike + oscillation.durationSec;
    const tSuper = tOsc + superSpike.durationSec;

    if (sec < tWarmup) {
      return { phaseName: "Warmup Baseline", targetRps: warmup.rps };
    } else if (sec < tSpike) {
      // Instant Step Spike
      return { phaseName: "Instant Step Spike", targetRps: stepSpike.rps };
    } else if (sec < tOsc) {
      // Step-Down Oscillation: sine wave
      const tInOsc = sec - tSpike;
      const base = oscillation.baseRps || 20;
      const amp = oscillation.amplitudeRps || 10;
      const wave = Math.sin((2 * Math.PI * tInOsc) / 4); // 4-second period oscillation
      const rps = Math.max(5, Math.round(base + amp * wave));
      return { phaseName: "Step-Down Oscillation", targetRps: rps };
    } else if (sec < tSuper) {
      // Secondary Super-Spike
      return { phaseName: "Secondary Super-Spike", targetRps: superSpike.rps };
    } else {
      // Cooldown
      return { phaseName: "Cooldown Recovery", targetRps: cooldown.rps };
    }
  };

  // Run the multi-phase scenario
  const handleStartScenario = async () => {
    setIsRunning(true);
    setTimeSeries([]);
    setFinalSummary(null);
    setElapsedSeconds(0);

    const abortController = new AbortController();
    abortControllerRef.current = abortController;

    const allLatencies: number[] = [];
    let totalSuccess = 0;
    let totalConflicts = 0;
    let totalErrors = 0;

    const totalSec = totalScenarioDuration;
    const historyPoints: TimeSeriesPoint[] = [];

    for (let currentSec = 0; currentSec <= totalSec; currentSec++) {
      if (abortController.signal.aborted) {
        break;
      }

      setElapsedSeconds(currentSec);
      const { phaseName, targetRps } = getPhaseAndTargetRps(currentSec);
      setCurrentPhase(phaseName);

      // Construct order payload
      const payload = {
        items: [
          {
            product_id:
              targetEndpoint === "/api/v1/orders/sync"
                ? hotSkuId
                : targetEndpoint === "/api/v1/orders"
                ? 10
                : 2,
            quantity: orderQuantity,
          },
        ],
      };

      // Dispatch requests for this 1-second interval
      const secStart = performance.now();
      const promises: Promise<any>[] = [];

      for (let i = 0; i < targetRps; i++) {
        promises.push(
          executeBenchmarkRequest(
            targetEndpoint,
            "POST",
            payload,
            undefined,
            undefined,
            targetHost,
            abortController.signal
          )
        );
      }

      const results = await Promise.all(promises);

      // Compute statistics for this second
      const secLatencies = results
        .filter((r) => r.statusCode > 0)
        .map((r) => r.clientRttMs)
        .sort((a, b) => a - b);

      allLatencies.push(...secLatencies);

      let secConflicts = 0;
      let secErrors = 0;
      let secSuccess = 0;

      results.forEach((r) => {
        if (r.statusCode >= 200 && r.statusCode < 300) {
          secSuccess++;
        } else if (r.statusCode === 409) {
          secConflicts++;
        } else if (r.statusCode > 0) {
          secErrors++;
        }
      });

      totalSuccess += secSuccess;
      totalConflicts += secConflicts;
      totalErrors += secErrors;

      const getP = (p: number, arr: number[]) => {
        if (arr.length === 0) return 0;
        const idx = Math.min(arr.length - 1, Math.floor((p / 100) * arr.length));
        return arr[idx] || 0;
      };

      const point: TimeSeriesPoint = {
        second: currentSec,
        phaseName,
        targetRps,
        actualRps: results.length,
        p50: getP(50, secLatencies),
        p95: getP(95, secLatencies),
        p99: getP(99, secLatencies),
        conflicts: secConflicts,
        errors: secErrors,
      };

      historyPoints.push(point);
      setTimeSeries([...historyPoints]);

      // Pace remaining time in the second
      const secElapsed = performance.now() - secStart;
      const delay = Math.max(0, 1000 - secElapsed);
      if (delay > 0 && currentSec < totalSec) {
        await new Promise((res) => setTimeout(res, delay));
      }
    }

    // Compute overall final summary
    allLatencies.sort((a, b) => a - b);
    const getOverallP = (p: number) => {
      if (allLatencies.length === 0) return 0;
      const idx = Math.min(allLatencies.length - 1, Math.floor((p / 100) * allLatencies.length));
      return allLatencies[idx] || 0;
    };

    setFinalSummary({
      totalSent: allLatencies.length,
      success: totalSuccess,
      conflicts: totalConflicts,
      errors: totalErrors,
      p50: getOverallP(50),
      p95: getOverallP(95),
      p99: getOverallP(99),
      maxLatency: allLatencies[allLatencies.length - 1] || 0,
    });

    setIsRunning(false);
    setCurrentPhase("COMPLETED");
  };

  const handleStopScenario = () => {
    if (abortControllerRef.current) {
      abortControllerRef.current.abort();
    }
    setIsRunning(false);
    setCurrentPhase("STOPPED");
  };

  // Export JSON Report
  const handleExportJson = () => {
    const data = {
      timestamp: new Date().toISOString(),
      targetHost: targetHost || "localhost",
      targetEndpoint,
      hotSkuId,
      finalSummary,
      timeSeries,
    };
    const blob = new Blob([JSON.stringify(data, null, 2)], {
      type: "application/json",
    });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `scenario-benchmark-${new Date().toISOString().replace(/[:.]/g, "-")}.json`;
    a.click();
  };

  // SVG Chart Dimensions & Computations
  const chartWidth = 720;
  const chartHeight = 220;
  const maxRpsScale = Math.max(
    80,
    ...timeSeries.map((p) => Math.max(p.targetRps, p.actualRps))
  );
  const maxLatencyScale = Math.max(
    150,
    ...timeSeries.map((p) => p.p99)
  );

  return (
    <div className="bg-slate-900 border border-slate-800 rounded-2xl p-6 space-y-6">
      {/* Header & Target Remote Host Bar */}
      <div className="flex flex-col md:flex-row md:items-center justify-between gap-4 pb-4 border-b border-slate-800">
        <div className="space-y-1">
          <div className="inline-flex items-center gap-2 px-3 py-0.5 rounded-full bg-amber-500/10 border border-amber-500/20 text-amber-400 text-xs font-semibold">
            <Flame className="w-3.5 h-3.5" />
            Multi-Phase Traffic Pattern Generator
          </div>
          <h3 className="text-lg font-bold text-white flex items-center gap-2">
            Instant Step Spike • Oscillation • Super-Spike
          </h3>
          <p className="text-xs text-slate-400">
            Execute complex surge scenarios directly from your remote device browser against the cluster.
          </p>
        </div>

        <div className="flex items-center gap-3">
          <button
            type="button"
            onClick={() => setShowConfigDrawer(!showConfigDrawer)}
            className="px-3 py-2 bg-slate-800 hover:bg-slate-700 text-slate-300 text-xs font-semibold rounded-lg flex items-center gap-1.5 transition-colors"
          >
            <Sliders className="w-3.5 h-3.5 text-indigo-400" />
            <span>Tune Parameters (.env)</span>
            {showConfigDrawer ? <ChevronUp className="w-3.5 h-3.5" /> : <ChevronDown className="w-3.5 h-3.5" />}
          </button>

          {!isRunning ? (
            <button
              type="button"
              onClick={handleStartScenario}
              className="px-5 py-2.5 bg-gradient-to-r from-emerald-600 to-teal-500 hover:from-emerald-500 hover:to-teal-400 text-white text-xs font-bold rounded-lg flex items-center gap-2 shadow-lg shadow-emerald-600/20 transition-all"
            >
              <Play className="w-4 h-4 fill-current" />
              <span>Start Scenario Test</span>
            </button>
          ) : (
            <button
              type="button"
              onClick={handleStopScenario}
              className="px-5 py-2.5 bg-rose-600 hover:bg-rose-500 text-white text-xs font-bold rounded-lg flex items-center gap-2 transition-all animate-pulse"
            >
              <Square className="w-4 h-4 fill-current" />
              <span>Abort Scenario</span>
            </button>
          )}
        </div>
      </div>

      {/* Target Remote Cluster Host Bar */}
      <div className="bg-slate-950 border border-slate-800/90 rounded-xl p-4 space-y-3">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Server className="w-4 h-4 text-indigo-400" />
            <span className="text-xs font-semibold text-slate-300 uppercase tracking-wider">
              Target Cluster / Remote Server Address
            </span>
          </div>
          {connectionStatus.tested && (
            <span
              className={`text-xs font-mono flex items-center gap-1.5 ${
                connectionStatus.ok ? "text-emerald-400" : "text-rose-400"
              }`}
            >
              {connectionStatus.ok ? <CheckCircle2 className="w-3.5 h-3.5" /> : <XCircle className="w-3.5 h-3.5" />}
              {connectionStatus.message}
            </span>
          )}
        </div>

        <div className="flex flex-col sm:flex-row gap-2">
          <input
            type="text"
            value={targetHost}
            onChange={(e) => setTargetHost(e.target.value)}
            placeholder="e.g. http://192.168.1.100:8080 (leave blank to use local Next.js proxy)"
            className="flex-1 bg-slate-900 border border-slate-700 rounded-lg px-3 py-2 text-xs font-mono text-slate-100 placeholder:text-slate-600 focus:outline-none focus:ring-1 focus:ring-indigo-500"
          />
          <button
            type="button"
            onClick={handleTestConnection}
            className="px-4 py-2 bg-slate-800 hover:bg-slate-700 text-slate-200 text-xs font-medium rounded-lg flex items-center justify-center gap-1.5"
          >
            <Wifi className="w-3.5 h-3.5 text-sky-400" />
            <span>Test Ping</span>
          </button>
        </div>
      </div>

      {/* Target Endpoint Strategy Switcher */}
      <div className="space-y-2">
        <label className="text-xs font-semibold text-slate-400 uppercase tracking-wider block">
          Select Target Order Strategy to Stress-Test
        </label>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <button
            type="button"
            onClick={() => setTargetEndpoint("/api/v1/orders/sync")}
            className={`p-3 rounded-xl border text-left transition-all ${
              targetEndpoint === "/api/v1/orders/sync"
                ? "bg-rose-500/10 border-rose-500/50 ring-1 ring-rose-500"
                : "bg-slate-950 border-slate-800 hover:border-slate-700"
            }`}
          >
            <div className="flex items-center gap-1.5 text-xs font-bold text-rose-400">
              <ShieldAlert className="w-4 h-4" />
              <span>Sync Lock Contention</span>
            </div>
            <p className="text-[11px] font-mono text-slate-400 mt-1">
              POST /api/v1/orders/sync
            </p>
            <p className="text-[11px] text-slate-500 mt-1">
              Pessimistic row lock on Hot SKU-0001. Triggers massive lock wait spike.
            </p>
          </button>

          <button
            type="button"
            onClick={() => setTargetEndpoint("/api/v1/orders")}
            className={`p-3 rounded-xl border text-left transition-all ${
              targetEndpoint === "/api/v1/orders"
                ? "bg-indigo-500/10 border-indigo-500/50 ring-1 ring-indigo-500"
                : "bg-slate-950 border-slate-800 hover:border-slate-700"
            }`}
          >
            <div className="flex items-center gap-1.5 text-xs font-bold text-indigo-400">
              <Zap className="w-4 h-4" />
              <span>Standard ACID Order</span>
            </div>
            <p className="text-[11px] font-mono text-slate-400 mt-1">
              POST /api/v1/orders
            </p>
            <p className="text-[11px] text-slate-500 mt-1">
              Baseline PostgreSQL transactions via PgBouncer.
            </p>
          </button>

          <button
            type="button"
            onClick={() => setTargetEndpoint("/api/v1/orders/async")}
            className={`p-3 rounded-xl border text-left transition-all ${
              targetEndpoint === "/api/v1/orders/async"
                ? "bg-teal-500/10 border-teal-500/50 ring-1 ring-teal-500"
                : "bg-slate-950 border-slate-800 hover:border-slate-700"
            }`}
          >
            <div className="flex items-center gap-1.5 text-xs font-bold text-teal-400">
              <Clock className="w-4 h-4" />
              <span>Async Queue Pipeline</span>
            </div>
            <p className="text-[11px] font-mono text-slate-400 mt-1">
              POST /api/v1/orders/async
            </p>
            <p className="text-[11px] text-slate-500 mt-1">
              Redis Streams buffering. Sub-5ms client latency under surge.
            </p>
          </button>
        </div>
      </div>

      {/* Collapsible Tuning Drawer (.env sync) */}
      {showConfigDrawer && (
        <div className="bg-slate-950 border border-slate-800 rounded-xl p-5 space-y-4">
          <div className="flex items-center justify-between pb-3 border-b border-slate-800">
            <div>
              <h4 className="text-xs font-bold text-slate-200 uppercase tracking-wider">
                Scenario Phases Tuning (.env Sync)
              </h4>
              <p className="text-xs text-slate-400">
                Loaded dynamically from <code className="text-indigo-400">/api/scenario-config</code>. Modify here or in your <code className="text-indigo-400">.env.local</code>.
              </p>
            </div>
            <button
              type="button"
              onClick={handleResetToEnv}
              className="px-3 py-1.5 bg-slate-800 hover:bg-slate-700 text-slate-300 text-xs font-semibold rounded-lg flex items-center gap-1.5"
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span>Reset to .env Defaults</span>
            </button>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-5 gap-4 text-xs font-mono">
            {/* Phase 1: Warmup */}
            <div className="bg-slate-900/60 p-3 rounded-lg space-y-2 border border-slate-800">
              <span className="text-slate-400 block font-bold">1. Warmup</span>
              <div>
                <label className="text-[10px] text-slate-500 block">Duration (s)</label>
                <input
                  type="number"
                  min="1"
                  max="30"
                  value={warmup.durationSec}
                  onChange={(e) => setWarmup({ ...warmup, durationSec: parseInt(e.target.value) || 1 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
              <div>
                <label className="text-[10px] text-slate-500 block">RPS</label>
                <input
                  type="number"
                  min="1"
                  max="50"
                  value={warmup.rps}
                  onChange={(e) => setWarmup({ ...warmup, rps: parseInt(e.target.value) || 1 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
            </div>

            {/* Phase 2: Instant Step Spike */}
            <div className="bg-slate-900/60 p-3 rounded-lg space-y-2 border border-amber-500/30">
              <span className="text-amber-400 block font-bold">2. Step Spike</span>
              <div>
                <label className="text-[10px] text-slate-500 block">Duration (s)</label>
                <input
                  type="number"
                  min="1"
                  max="60"
                  value={stepSpike.durationSec}
                  onChange={(e) => setStepSpike({ ...stepSpike, durationSec: parseInt(e.target.value) || 1 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
              <div>
                <label className="text-[10px] text-slate-500 block">Spike RPS</label>
                <input
                  type="number"
                  min="10"
                  max="200"
                  value={stepSpike.rps}
                  onChange={(e) => setStepSpike({ ...stepSpike, rps: parseInt(e.target.value) || 10 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
            </div>

            {/* Phase 3: Oscillation */}
            <div className="bg-slate-900/60 p-3 rounded-lg space-y-2 border border-sky-500/30">
              <span className="text-sky-400 block font-bold">3. Oscillation</span>
              <div>
                <label className="text-[10px] text-slate-500 block">Duration (s)</label>
                <input
                  type="number"
                  min="1"
                  max="60"
                  value={oscillation.durationSec}
                  onChange={(e) => setOscillation({ ...oscillation, durationSec: parseInt(e.target.value) || 1 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
              <div>
                <label className="text-[10px] text-slate-500 block">Base / Amp RPS</label>
                <div className="flex gap-1">
                  <input
                    type="number"
                    min="5"
                    max="100"
                    value={oscillation.baseRps}
                    onChange={(e) => setOscillation({ ...oscillation, baseRps: parseInt(e.target.value) || 5 })}
                    className="w-1/2 bg-slate-950 border border-slate-700 rounded px-1.5 py-1 text-slate-200 text-center"
                  />
                  <input
                    type="number"
                    min="2"
                    max="50"
                    value={oscillation.amplitudeRps}
                    onChange={(e) => setOscillation({ ...oscillation, amplitudeRps: parseInt(e.target.value) || 2 })}
                    className="w-1/2 bg-slate-950 border border-slate-700 rounded px-1.5 py-1 text-slate-200 text-center"
                  />
                </div>
              </div>
            </div>

            {/* Phase 4: Super Spike */}
            <div className="bg-slate-900/60 p-3 rounded-lg space-y-2 border border-rose-500/30">
              <span className="text-rose-400 block font-bold">4. Super-Spike</span>
              <div>
                <label className="text-[10px] text-slate-500 block">Duration (s)</label>
                <input
                  type="number"
                  min="1"
                  max="60"
                  value={superSpike.durationSec}
                  onChange={(e) => setSuperSpike({ ...superSpike, durationSec: parseInt(e.target.value) || 1 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
              <div>
                <label className="text-[10px] text-slate-500 block">Super RPS</label>
                <input
                  type="number"
                  min="10"
                  max="300"
                  value={superSpike.rps}
                  onChange={(e) => setSuperSpike({ ...superSpike, rps: parseInt(e.target.value) || 10 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
            </div>

            {/* Phase 5: Cooldown */}
            <div className="bg-slate-900/60 p-3 rounded-lg space-y-2 border border-slate-800">
              <span className="text-slate-400 block font-bold">5. Cooldown</span>
              <div>
                <label className="text-[10px] text-slate-500 block">Duration (s)</label>
                <input
                  type="number"
                  min="1"
                  max="30"
                  value={cooldown.durationSec}
                  onChange={(e) => setCooldown({ ...cooldown, durationSec: parseInt(e.target.value) || 1 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
              <div>
                <label className="text-[10px] text-slate-500 block">RPS</label>
                <input
                  type="number"
                  min="1"
                  max="50"
                  value={cooldown.rps}
                  onChange={(e) => setCooldown({ ...cooldown, rps: parseInt(e.target.value) || 1 })}
                  className="w-full bg-slate-950 border border-slate-700 rounded px-2 py-1 text-slate-200"
                />
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Active Phase & Timeline Progress Bar */}
      <div className="space-y-2">
        <div className="flex justify-between items-center text-xs font-mono">
          <div className="flex items-center gap-2">
            <span className="text-slate-400">Current Phase:</span>
            <span
              className={`px-2.5 py-0.5 rounded font-bold ${
                currentPhase === "Instant Step Spike"
                  ? "bg-amber-500/20 text-amber-400 border border-amber-500/30 animate-pulse"
                  : currentPhase === "Step-Down Oscillation"
                  ? "bg-sky-500/20 text-sky-400 border border-sky-500/30"
                  : currentPhase === "Secondary Super-Spike"
                  ? "bg-rose-500/20 text-rose-400 border border-rose-500/30 animate-pulse"
                  : currentPhase === "COMPLETED"
                  ? "bg-emerald-500/20 text-emerald-400 border border-emerald-500/30"
                  : "bg-slate-800 text-slate-300"
              }`}
            >
              {currentPhase}
            </span>
          </div>

          <span className="text-slate-400">
            Timeline: {elapsedSeconds}s / {totalScenarioDuration}s
          </span>
        </div>

        <div className="h-2 w-full bg-slate-800 rounded-full overflow-hidden">
          <div
            style={{
              width: `${Math.min(100, (elapsedSeconds / Math.max(1, totalScenarioDuration)) * 100)}%`,
            }}
            className="h-full bg-gradient-to-r from-indigo-500 via-amber-500 to-rose-500 transition-all duration-300"
          />
        </div>
      </div>

      {/* Real-time SVG Telemetry Chart */}
      <div className="space-y-2">
        <div className="flex flex-wrap items-center justify-between text-xs font-mono text-slate-400">
          <span className="font-semibold text-slate-300 uppercase tracking-wider">
            Live Telemetry: Throughput (RPS) & Tail Latency (ms)
          </span>
          <div className="flex items-center space-x-4 text-[11px]">
            <span className="flex items-center gap-1.5">
              <span className="w-2.5 h-0.5 bg-sky-400 inline-block" /> Actual RPS
            </span>
            <span className="flex items-center gap-1.5">
              <span className="w-2.5 h-0.5 bg-amber-400 inline-block" /> p95 Latency
            </span>
            <span className="flex items-center gap-1.5">
              <span className="w-2.5 h-0.5 bg-rose-400 inline-block" /> p99 Tail Latency
            </span>
            <span className="flex items-center gap-1.5">
              <span className="w-2.5 h-2.5 bg-rose-500/40 border border-rose-500 inline-block" /> 409 Lock Contention
            </span>
          </div>
        </div>

        <div className="bg-slate-950 border border-slate-800 rounded-xl p-4 overflow-hidden">
          {timeSeries.length === 0 ? (
            <div className="h-52 flex flex-col items-center justify-center text-slate-500 text-xs font-mono space-y-2">
              <Zap className="w-6 h-6 text-slate-700 animate-pulse" />
              <p>Scenario not running. Click "Start Scenario Test" above to stream live telemetry.</p>
            </div>
          ) : (
            <svg
              viewBox={`0 0 ${chartWidth} ${chartHeight}`}
              className="w-full h-56 overflow-visible"
            >
              {/* Grid Lines */}
              <line x1="0" y1="40" x2={chartWidth} y2="40" stroke="#334155" strokeDasharray="3 3" />
              <line x1="0" y1="90" x2={chartWidth} y2="90" stroke="#334155" strokeDasharray="3 3" />
              <line x1="0" y1="140" x2={chartWidth} y2="140" stroke="#334155" strokeDasharray="3 3" />
              <line x1="0" y1="190" x2={chartWidth} y2="190" stroke="#334155" strokeDasharray="3 3" />

              {/* Conflict Bars (409 errors) */}
              {timeSeries.map((p, idx) => {
                if (p.conflicts <= 0) return null;
                const x = (idx / Math.max(1, totalScenarioDuration)) * chartWidth;
                const barHeight = Math.min(100, p.conflicts * 4);
                return (
                  <rect
                    key={`conflict-${idx}`}
                    x={x - 2}
                    y={190 - barHeight}
                    width="4"
                    height={barHeight}
                    fill="#f43f5e"
                    opacity="0.6"
                  />
                );
              })}

              {/* Throughput Curve (RPS) */}
              <polyline
                fill="none"
                stroke="#38bdf8"
                strokeWidth="2"
                points={timeSeries
                  .map((p, idx) => {
                    const x = (idx / Math.max(1, totalScenarioDuration)) * chartWidth;
                    const y = 190 - (p.actualRps / maxRpsScale) * 150;
                    return `${x},${y}`;
                  })
                  .join(" ")}
              />

              {/* p95 Curve */}
              <polyline
                fill="none"
                stroke="#fbbf24"
                strokeWidth="2"
                points={timeSeries
                  .map((p, idx) => {
                    const x = (idx / Math.max(1, totalScenarioDuration)) * chartWidth;
                    const y = 190 - (Math.min(maxLatencyScale, p.p95) / maxLatencyScale) * 150;
                    return `${x},${y}`;
                  })
                  .join(" ")}
              />

              {/* p99 Tail Latency Curve */}
              <polyline
                fill="none"
                stroke="#f43f5e"
                strokeWidth="2.5"
                points={timeSeries
                  .map((p, idx) => {
                    const x = (idx / Math.max(1, totalScenarioDuration)) * chartWidth;
                    const y = 190 - (Math.min(maxLatencyScale, p.p99) / maxLatencyScale) * 150;
                    return `${x},${y}`;
                  })
                  .join(" ")}
              />

              {/* Latest Data Point Markers */}
              {timeSeries.length > 0 && (
                <>
                  <circle
                    cx={( (timeSeries.length - 1) / Math.max(1, totalScenarioDuration) ) * chartWidth}
                    cy={190 - (timeSeries[timeSeries.length - 1].actualRps / maxRpsScale) * 150}
                    r="4"
                    fill="#38bdf8"
                  />
                  <circle
                    cx={( (timeSeries.length - 1) / Math.max(1, totalScenarioDuration) ) * chartWidth}
                    cy={190 - (Math.min(maxLatencyScale, timeSeries[timeSeries.length - 1].p99) / maxLatencyScale) * 150}
                    r="4"
                    fill="#f43f5e"
                  />
                </>
              )}
            </svg>
          )}
        </div>
      </div>

      {/* Final Summary Cards */}
      {finalSummary && (
        <div className="bg-slate-950 border border-slate-800 rounded-xl p-5 space-y-4 font-mono">
          <div className="flex items-center justify-between">
            <h4 className="text-xs font-bold text-slate-300 uppercase tracking-wider flex items-center gap-1.5">
              <CheckCircle2 className="w-4 h-4 text-emerald-400" />
              Scenario Final Benchmark Report
            </h4>
            <button
              type="button"
              onClick={handleExportJson}
              className="px-3 py-1.5 bg-indigo-600/20 hover:bg-indigo-600/30 border border-indigo-500/40 text-indigo-300 text-xs font-semibold rounded-lg flex items-center gap-1.5"
            >
              <Download className="w-3.5 h-3.5" />
              <span>Export Telemetry (JSON)</span>
            </button>
          </div>

          <div className="grid grid-cols-2 sm:grid-cols-6 gap-3 text-center">
            <div className="bg-slate-900/80 p-2.5 rounded-lg border border-slate-800">
              <span className="text-[10px] text-slate-400 block uppercase">Total Dispatched</span>
              <span className="text-white font-bold text-base">{finalSummary.totalSent}</span>
            </div>
            <div className="bg-slate-900/80 p-2.5 rounded-lg border border-slate-800">
              <span className="text-[10px] text-slate-400 block uppercase">Success Rate</span>
              <span className="text-emerald-400 font-bold text-base">
                {Math.round((finalSummary.success / Math.max(1, finalSummary.totalSent)) * 100)}%
              </span>
            </div>
            <div className="bg-slate-900/80 p-2.5 rounded-lg border border-slate-800">
              <span className="text-[10px] text-slate-400 block uppercase">409 Lock Conflicts</span>
              <span className={`font-bold text-base ${finalSummary.conflicts > 0 ? "text-rose-400" : "text-slate-400"}`}>
                {finalSummary.conflicts}
              </span>
            </div>
            <div className="bg-slate-900/80 p-2.5 rounded-lg border border-indigo-500/30">
              <span className="text-[10px] text-indigo-400 block uppercase font-bold">p50 Latency</span>
              <span className="text-indigo-300 font-bold text-base">{finalSummary.p50} ms</span>
            </div>
            <div className="bg-slate-900/80 p-2.5 rounded-lg border border-amber-500/30">
              <span className="text-[10px] text-amber-400 block uppercase font-bold">p95 Latency</span>
              <span className="text-amber-300 font-bold text-base">{finalSummary.p95} ms</span>
            </div>
            <div className="bg-slate-900/80 p-2.5 rounded-lg border border-rose-500/30">
              <span className="text-[10px] text-rose-400 block uppercase font-bold">p99 Tail</span>
              <span className="text-rose-400 font-bold text-base">{finalSummary.p99} ms</span>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
