export interface BenchmarkResponse {
  statusCode: number;
  clientRttMs: number;
  serverTimeMs: number;
  networkRttMs: number;
  cacheStatus: "HIT" | "MISS" | "BYPASS" | "N/A";
  data: any;
  error?: string;
}

export async function executeBenchmarkRequest(
  endpoint: string,
  method: "GET" | "POST" = "GET",
  body?: any,
  token?: string,
  extraHeaders?: Record<string, string>,
  targetBaseUrl?: string,
  signal?: AbortSignal
): Promise<BenchmarkResponse> {
  let url = endpoint;
  if (!endpoint.startsWith("http")) {
    if (targetBaseUrl && targetBaseUrl.trim() !== "") {
      const cleanBase = targetBaseUrl.trim().replace(/\/+$/, "");
      url = `${cleanBase}${endpoint}`;
    } else {
      url = `/api/backend${endpoint}`;
    }
  }

  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...extraHeaders,
  };

  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  } else {
    // Default benchmark dev token
    headers["Authorization"] = "Bearer benchmark-dev-token";
  }

  const startTime = performance.now();
  try {
    const res = await fetch(url, {
      method,
      headers,
      body: body ? JSON.stringify(body) : undefined,
      cache: "no-store",
      signal,
    });

    const endTime = performance.now();
    const clientRttMs = Math.round((endTime - startTime) * 100) / 100;

    const serverHeaderTime = res.headers.get("X-Server-Time-Ms");
    const serverTimeMs = serverHeaderTime
      ? parseFloat(serverHeaderTime)
      : Math.round(clientRttMs * 0.7 * 100) / 100;

    const rawCache = res.headers.get("X-Cache") || "N/A";
    const cacheStatus = ["HIT", "MISS", "BYPASS"].includes(rawCache)
      ? (rawCache as "HIT" | "MISS" | "BYPASS")
      : "N/A";

    const networkRttMs = Math.max(0, Math.round((clientRttMs - serverTimeMs) * 100) / 100);

    let data = null;
    try {
      data = await res.json();
    } catch {
      data = { raw: await res.text() };
    }

    return {
      statusCode: res.status,
      clientRttMs,
      serverTimeMs,
      networkRttMs,
      cacheStatus,
      data,
      error: res.ok ? undefined : data?.error || `HTTP ${res.status}`,
    };
  } catch (err: any) {
    const endTime = performance.now();
    const clientRttMs = Math.round((endTime - startTime) * 100) / 100;

    if (err.name === "AbortError") {
      return {
        statusCode: 0,
        clientRttMs,
        serverTimeMs: 0,
        networkRttMs: 0,
        cacheStatus: "N/A",
        data: null,
        error: "Aborted by user",
      };
    }

    return {
      statusCode: 0,
      clientRttMs,
      serverTimeMs: 0,
      networkRttMs: clientRttMs,
      cacheStatus: "N/A",
      data: null,
      error: err.message || "Network Error / Connection Refused",
    };
  }
}
