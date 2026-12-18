import { NextRequest, NextResponse } from "next/server";

export const dynamic = "force-dynamic";

async function proxyRequest(request: NextRequest, { params }: { params: { path: string[] } }) {
  const backendBase = (process.env.BACKEND_API_URL || "http://app-backend:8080").replace(/\/+$/, "");
  const subPath = (params.path || []).join("/");
  const search = request.nextUrl.search;
  const targetUrl = `${backendBase}/${subPath}${search}`;

  const headers = new Headers();
  const auth = request.headers.get("authorization");
  if (auth) headers.set("authorization", auth);
  const ct = request.headers.get("content-type");
  if (ct) headers.set("content-type", ct);
  const accept = request.headers.get("accept");
  if (accept) headers.set("accept", accept);
  const xCache = request.headers.get("x-cache-bypass");
  if (xCache) headers.set("x-cache-bypass", xCache);

  try {
    const hasBody = !["GET", "HEAD"].includes(request.method);
    const body = hasBody ? await request.arrayBuffer() : undefined;

    const backendRes = await fetch(targetUrl, {
      method: request.method,
      headers,
      body,
      cache: "no-store",
    });

    const resBody = await backendRes.arrayBuffer();
    const resHeaders = new Headers();
    const contentType = backendRes.headers.get("content-type");
    if (contentType) resHeaders.set("content-type", contentType);
    const serverTime = backendRes.headers.get("x-server-time-ms");
    if (serverTime) resHeaders.set("x-server-time-ms", serverTime);
    const cacheHeader = backendRes.headers.get("x-cache");
    if (cacheHeader) resHeaders.set("x-cache", cacheHeader);

    return new NextResponse(resBody, {
      status: backendRes.status,
      statusText: backendRes.statusText,
      headers: resHeaders,
    });
  } catch (err: any) {
    return NextResponse.json({ error: `Backend proxy error: ${err.message}` }, { status: 502 });
  }
}

export const GET = proxyRequest;
export const POST = proxyRequest;
export const PUT = proxyRequest;
export const DELETE = proxyRequest;
export const PATCH = proxyRequest;
