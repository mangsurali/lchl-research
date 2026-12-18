import { NextResponse } from "next/server";

export const dynamic = "force-dynamic";

export async function GET() {
  const config = {
    targetEndpoint: process.env.SCENARIO_TARGET_ENDPOINT || "/api/v1/orders/sync",
    defaultTargetHost:
      process.env.NEXT_PUBLIC_DEFAULT_TARGET_HOST ||
      process.env.BACKEND_API_URL ||
      "http://localhost:8080",
    hotSkuId: parseInt(process.env.SCENARIO_HOT_SKU_ID || "1", 10),
    orderQuantity: parseInt(process.env.SCENARIO_ORDER_QUANTITY || "1", 10),
    phases: {
      warmup: {
        durationSec: parseInt(process.env.SCENARIO_WARMUP_DURATION_SEC || "5", 10),
        rps: parseInt(process.env.SCENARIO_WARMUP_RPS || "5", 10),
      },
      stepSpike: {
        durationSec: parseInt(process.env.SCENARIO_STEP_SPIKE_DURATION_SEC || "10", 10),
        rps: parseInt(process.env.SCENARIO_STEP_SPIKE_RPS || "45", 10),
      },
      oscillation: {
        durationSec: parseInt(process.env.SCENARIO_OSCILLATION_DURATION_SEC || "12", 10),
        baseRps: parseInt(process.env.SCENARIO_OSCILLATION_BASE_RPS || "20", 10),
        amplitudeRps: parseInt(process.env.SCENARIO_OSCILLATION_AMPLITUDE_RPS || "10", 10),
      },
      superSpike: {
        durationSec: parseInt(process.env.SCENARIO_SUPER_SPIKE_DURATION_SEC || "8", 10),
        rps: parseInt(process.env.SCENARIO_SUPER_SPIKE_RPS || "70", 10),
      },
      cooldown: {
        durationSec: parseInt(process.env.SCENARIO_COOLDOWN_DURATION_SEC || "5", 10),
        rps: parseInt(process.env.SCENARIO_COOLDOWN_RPS || "5", 10),
      },
    },
  };

  return NextResponse.json(config);
}
