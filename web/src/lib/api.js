function qs(params) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') q.set(k, String(v));
  }
  return q.toString() ? '?' + q.toString() : '';
}

/**
 * @param {{ q?: string, cat?: number|null, kind?: string, poster?: string, tag?: string, sub?: string, limit?: number, offset?: number, sort?: string }} params
 */
export async function getSpots(params = {}) {
  const p = {};
  if (params.q) p.q = params.q;
  if (params.cat != null) p.cat = params.cat;
  if (params.kind) p.kind = params.kind;
  if (params.poster) p.poster = params.poster;
  if (params.tag) p.tag = params.tag;
  if (params.sub) p.sub = params.sub;
  if (params.limit) p.limit = params.limit;
  if (params.offset) p.offset = params.offset;
  if (params.sort) p.sort = params.sort;

  const res = await fetch('/v1/spots' + qs(p));
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return res.json();
}

/** @param {number} id */
export async function getSpot(id) {
  const res = await fetch(`/v1/spots/${id}`);
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return res.json();
}

/**
 * Sends a spot to SABnzbd. The server fetches the NZB itself and uploads the
 * bytes, so no URL is passed — SAB never has to reach back into spottr.
 * @param {number} id
 * @param {{ name?: string, category?: string, password?: string }} [body]
 */
export async function sendToSAB(id, body = {}) {
  const res = await fetch(`/v1/spots/${id}/send-to-sab`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error ?? `HTTP ${res.status}`);
  }
  return res.json();
}

/** The categories configured in SABnzbd ("*" is its default). */
export async function getSabCategories() {
  const res = await fetch('/v1/sab/categories');
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error ?? `HTTP ${res.status}`);
  }
  return (await res.json()).categories ?? [];
}

/** How many jobs SABnzbd's queue holds. */
export async function getQueueCount() {
  const res = await fetch('/v1/queue');
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return (await res.json()).queue?.noofslots ?? 0;
}

/** SABnzbd's queue and newest history, each with its spot where that is known. */
export async function getDownloads() {
  const res = await fetch('/v1/downloads');
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error ?? `HTTP ${res.status}`);
  }
  return res.json();
}
