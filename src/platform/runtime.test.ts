import { afterEach, describe, expect, it, vi } from 'vitest';
import { createInitialPlan } from '../data/presets';
import {
  buildShareUrl,
  getRuntimeMode,
  isValidFactoryPlan,
  loadPersistedPlan,
  persistPlanExternally,
  PUBLIC_WEB_URL,
} from './runtime';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('runtime abstraction', () => {
  it('detects web, standalone, and desktop runtime modes', () => {
    expect(getRuntimeMode()).toBe('web');

    vi.stubGlobal('window', {
      __SATISPLANNER_RUNTIME__: { mode: 'standalone', version: '0.1.0' },
      location: { protocol: 'http:', hostname: '127.0.0.1', origin: 'http://127.0.0.1:41731', pathname: '/' },
    });
    expect(getRuntimeMode()).toBe('standalone');

    vi.stubGlobal('window', {
      __TAURI_INTERNALS__: {},
      location: { protocol: 'tauri:', hostname: 'localhost', origin: 'tauri://localhost', pathname: '/' },
    });
    expect(getRuntimeMode()).toBe('desktop');
  });

  it('builds share URLs using current host on public web and canonical site on local runtimes', () => {
    vi.stubGlobal('window', {
      location: {
        protocol: 'https:',
        hostname: 'satisplanner.markmartinez.ca',
        origin: 'https://satisplanner.markmartinez.ca',
        pathname: '/',
      },
    });
    expect(buildShareUrl('abc123')).toBe('https://satisplanner.markmartinez.ca/#plan=abc123');

    vi.stubGlobal('window', {
      __SATISPLANNER_RUNTIME__: { mode: 'standalone' },
      location: {
        protocol: 'http:',
        hostname: '127.0.0.1',
        origin: 'http://127.0.0.1:41731',
        pathname: '/',
      },
    });
    expect(buildShareUrl('abc123')).toBe(`${PUBLIC_WEB_URL}#plan=abc123`);
  });

  it('skips external network calls in web mode and reads/writes via /api/plan in standalone mode', async () => {
    const fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);

    expect(await loadPersistedPlan()).toBeNull();
    const initial = createInitialPlan();
    await persistPlanExternally(initial);
    expect(fetchSpy).not.toHaveBeenCalled();

    vi.stubGlobal('window', {
      __SATISPLANNER_RUNTIME__: { mode: 'standalone' },
      location: {
        protocol: 'http:',
        hostname: '127.0.0.1',
        origin: 'http://127.0.0.1:41731',
        pathname: '/',
      },
    });

    fetchSpy.mockResolvedValueOnce(
      new Response(JSON.stringify(initial), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    const loaded = await loadPersistedPlan();
    expect(loaded).not.toBeNull();
    expect(isValidFactoryPlan(loaded)).toBe(true);
    expect(fetchSpy).toHaveBeenCalledWith('./api/plan', { cache: 'no-store' });

    fetchSpy.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await persistPlanExternally(initial);
    expect(fetchSpy).toHaveBeenLastCalledWith('./api/plan', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(initial),
    });
  });
});
