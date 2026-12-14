// Same-origin edge adapter. Never forward credentials to a user-selected host.
const BACKEND = 'https://codementor-backend-ip6k.onrender.com';
const LIMIT = 256 * 1024;
const methods = new Set(['GET', 'HEAD', 'POST', 'PATCH', 'PUT', 'DELETE']);
const security = {
  'Cache-Control': 'no-store',
  'X-Content-Type-Options': 'nosniff',
  'X-Frame-Options': 'DENY',
  'Referrer-Policy': 'no-referrer',
  'Content-Security-Policy': "default-src 'none'; frame-ancestors 'none'; base-uri 'none'",
};
function fail(status, error, head = false) {
  return new Response(head ? null : JSON.stringify({error}), {
    status, headers: {...security, 'Content-Type': 'application/json; charset=utf-8'},
  });
}
async function readBounded(request) {
  if (!request.body) return undefined;
  const length = request.headers.get('content-length');
  if (length !== null && (!/^\d+$/.test(length) || Number(length) > LIMIT)) throw new Error('size');
  const reader = request.body.getReader();
  const chunks = [];
  let size = 0;
  try {
    while (true) {
      const {done, value} = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > LIMIT) { await reader.cancel(); throw new Error('size'); }
      chunks.push(value);
    }
  } finally { reader.releaseLock(); }
  const data = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { data.set(chunk, offset); offset += chunk.byteLength; }
  return data;
}
export async function onRequest({request}) {
  const url = new URL(request.url);
  const head = request.method === 'HEAD';
  if (!/^\/api\/v1\/[a-zA-Z0-9_/-]+$/.test(url.pathname) || url.pathname.includes('//')) {
    return fail(404, 'Not found', head);
  }
  if (!methods.has(request.method)) return fail(405, 'Method not allowed', head);
  const origin = request.headers.get('Origin');
  if (origin && origin !== url.origin) return fail(403, 'Origin not allowed', head);
  const headers = new Headers();
  for (const key of ['authorization', 'content-type', 'accept']) {
    const value = request.headers.get(key);
    if (value !== null) headers.set(key, value);
  }
  let body;
  try {
    if (!['GET', 'HEAD'].includes(request.method)) body = await readBounded(request);
  } catch { return fail(413, 'Request body too large or unreadable', head); }
  if (body?.byteLength && !/^application\/json(?:\s*;|$)/i.test(headers.get('content-type') || '')) {
    return fail(415, 'JSON required', head);
  }
  let upstream;
  try {
    upstream = await fetch(BACKEND + url.pathname + url.search, {
      method: request.method, headers, body, redirect: 'manual',
      cf: {cacheTtl: 0, cacheEverything: false},
    });
  } catch { return fail(502, 'Backend unavailable', head); }
  if (upstream.status >= 300 && upstream.status < 400) return fail(502, 'Unexpected upstream redirect', head);
  const out = new Headers(security);
  const retry = upstream.headers.get('retry-after');
  if (retry !== null) out.set('Retry-After', retry);
  if (head || [204, 205].includes(upstream.status)) return new Response(null, {status: upstream.status, headers: out});
  const type = upstream.headers.get('content-type') || '';
  // Render cold starts or errors can return HTML. Never relay that as same-origin HTML.
  if (!/^application\/(?:json|[a-z0-9.+-]+\+json)(?:\s*;|$)/i.test(type)) {
    return fail(upstream.status >= 500 ? 503 : 502, 'Backend returned a non-JSON response', head);
  }
  out.set('Content-Type', type);
  return new Response(upstream.body, {status: upstream.status, headers: out});
}
