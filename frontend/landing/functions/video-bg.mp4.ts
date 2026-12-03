const UPSTREAM_VIDEO_URL = 'https://static.pagefault.app/video-bg.mp4';

interface PagesContext {
  request: Request;
}

async function proxyVideo(request: Request, method: 'GET' | 'HEAD'): Promise<Response> {
  const upstreamHeaders = new Headers();
  const range = request.headers.get('range');
  if (range) {
    upstreamHeaders.set('range', range);
  }

  const upstream = await fetch(UPSTREAM_VIDEO_URL, {
    method,
    headers: upstreamHeaders,
  });

  const headers = new Headers();
  for (const key of [
    'content-type',
    'content-length',
    'content-range',
    'accept-ranges',
    'etag',
    'last-modified',
  ]) {
    const val = upstream.headers.get(key);
    if (val) {
      headers.set(key, val);
    }
  }
  headers.set('cache-control', 'public, max-age=2592000, immutable');

  return new Response(method === 'HEAD' ? null : upstream.body, {
    status: upstream.status,
    statusText: upstream.statusText,
    headers,
  });
}

export async function onRequestGet({ request }: PagesContext): Promise<Response> {
  return proxyVideo(request, 'GET');
}

export async function onRequestHead({ request }: PagesContext): Promise<Response> {
  return proxyVideo(request, 'HEAD');
}
