import React from "react";
import { Zap, Flame, ShieldAlert, Clock, Database, Layers } from "lucide-react";

export type WorkloadKey =
  | "light_healthz"
  | "light_ping"
  | "medium_product"
  | "medium_history"
  | "medium_order_std"
  | "heavy_analytics"
  | "heavy_cpu"
  | "heavy_lock"
  | "async_queue";

export interface WorkloadOption {
  key: WorkloadKey;
  category: "Light" | "Medium" | "Heavy" | "Async";
  label: string;
  method: "GET" | "POST";
  endpoint: string;
  description: string;
  icon: any;
}

export const WORKLOAD_OPTIONS: WorkloadOption[] = [
  {
    key: "light_healthz",
    category: "Light",
    label: "[Light] Baseline Network Ping (GET /healthz)",
    method: "GET",
    endpoint: "/healthz",
    description: "In-memory status check. Measures baseline kernel network stack & Linkerd proxy sidecar (~0.3-1ms).",
    icon: Zap,
  },
  {
    key: "light_ping",
    category: "Light",
    label: "[Light] Authenticated Stateless Ping (GET /api/v1/ping)",
    method: "GET",
    endpoint: "/api/v1/ping",
    description: "Stateless JWT verification via memory JWKS without database access.",
    icon: Zap,
  },
  {
    key: "medium_product",
    category: "Medium",
    label: "[Medium] Single Product Read (GET /api/v1/products/:id)",
    method: "GET",
    endpoint: "/api/v1/products/1",
    description: "Redis Cache lookup with fallback to PostgreSQL indexed read (TTL 60s).",
    icon: Database,
  },
  {
    key: "medium_history",
    category: "Medium",
    label: "[Medium] User Order History (GET /api/v1/orders/my-history)",
    method: "GET",
    endpoint: "/api/v1/orders/my-history",
    description: "Indexed read with limit 10 across orders table under normal concurrency.",
    icon: Database,
  },
  {
    key: "medium_order_std",
    category: "Medium",
    label: "[Medium] Standard Create Order (POST /api/v1/orders)",
    method: "POST",
    endpoint: "/api/v1/orders",
    description: "Baseline multi-table ACID transaction via PgBouncer without forced lock contention.",
    icon: Layers,
  },
  {
    key: "heavy_analytics",
    category: "Heavy",
    label: "[Heavy - Read] Analytics Aggregated Report (GET /api/v1/analytics/reports)",
    method: "GET",
    endpoint: "/api/v1/analytics/reports?bypass_cache=false&days=7",
    description: "Exhausts PostgreSQL buffer cache with complex multi-table joins & window functions across 30,000+ rows.",
    icon: Database,
  },
  {
    key: "heavy_cpu",
    category: "Heavy",
    label: "[Heavy - CPU] Hash Verify PBKDF2 (POST /api/v1/compute/hash-verify)",
    method: "POST",
    endpoint: "/api/v1/compute/hash-verify?iterations=2000",
    description: "Pure compute-bound recursive PBKDF2+Gzip passes. Drives pod to 500m CPU limit to trigger CFS Quota Throttling.",
    icon: Flame,
  },
  {
    key: "heavy_lock",
    category: "Heavy",
    label: "[Heavy - DB Lock] Sync ACID Order (POST /api/v1/orders/sync)",
    method: "POST",
    endpoint: "/api/v1/orders/sync",
    description: "Redis Idempotency lock + Pessimistic Row Lock (SELECT ... FOR UPDATE) on Hot SKU-0001 to measure lock wait time.",
    icon: ShieldAlert,
  },
  {
    key: "async_queue",
    category: "Async",
    label: "[Async - Queue] Async Buffered Order (POST /api/v1/orders/async)",
    method: "POST",
    endpoint: "/api/v1/orders/async",
    description: "In-memory validation + Redis Stream XADD. Returns 202 Accepted in ~2ms while worker processes asynchronously.",
    icon: Clock,
  },
];

interface WorkloadSelectorProps {
  selectedKey: WorkloadKey;
  onSelect: (key: WorkloadKey) => void;
}

export const WorkloadSelector: React.FC<WorkloadSelectorProps> = ({ selectedKey, onSelect }) => {
  return (
    <div className="space-y-2">
      <label className="block text-xs font-semibold text-slate-400 uppercase tracking-wider">
        Select Benchmark Workload Slice
      </label>
      <div className="relative">
        <select
          value={selectedKey}
          onChange={(e) => onSelect(e.target.value as WorkloadKey)}
          className="w-full bg-slate-900 border border-slate-700 rounded-lg px-3 py-2.5 text-sm font-medium text-slate-200 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:border-indigo-500"
        >
          {WORKLOAD_OPTIONS.map((opt) => (
            <option key={opt.key} value={opt.key}>
              {opt.label}
            </option>
          ))}
        </select>
      </div>
    </div>
  );
};
