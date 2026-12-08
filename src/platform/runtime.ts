import type { FactoryPlan } from '../engine/types';

export type AppRuntimeMode = 'web' | 'standalone' | 'desktop';

export const PUBLIC_WEB_URL = 'https://satisplanner.markmartinez.ca/';

declare global {
  interface Window {
    __SATISPLANNER_RUNTIME__?: {
      mode?: 'standalone';
      version?: string;
    };
    __TAURI_INTERNALS__?: unknown;
  }
}

export function getRuntimeMode(): AppRuntimeMode {
  if (typeof window === 'undefined') return 'web';
  if ('__TAURI_INTERNALS__' in window) return 'desktop';
  if (window.__SATISPLANNER_RUNTIME__?.mode === 'standalone') return 'standalone';
  return 'web';
}

export function isValidFactoryPlan(value: unknown): value is FactoryPlan {
  if (!value || typeof value !== 'object') return false;
  const candidate = value as Partial<FactoryPlan>;
  return Array.isArray(candidate.outposts) && candidate.outposts.length > 0;
}

export async function loadPersistedPlan(): Promise<FactoryPlan | null> {
  const mode = getRuntimeMode();
  if (mode === 'web') return null;

  if (mode === 'standalone') {
    try {
      const res = await fetch('./api/plan', { cache: 'no-store' });
      if (!res.ok || res.status === 204) return null;
      const parsed: unknown = await res.json();
      return isValidFactoryPlan(parsed) ? parsed : null;
    } catch {
      return null;
    }
  }

  try {
    const { invoke } = await import('@tauri-apps/api/core');
    const raw = await invoke<string | null>('load_saved_plan');
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    return isValidFactoryPlan(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

export async function persistPlanExternally(plan: FactoryPlan): Promise<void> {
  const mode = getRuntimeMode();
  if (mode === 'web') return;

  if (mode === 'standalone') {
    try {
      await fetch('./api/plan', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(plan),
      });
    } catch {
      // Ignore network/storage errors; localStorage remains active as fallback
    }
    return;
  }

  try {
    const { invoke } = await import('@tauri-apps/api/core');
    await invoke('save_plan', { contents: JSON.stringify(plan, null, 2) });
  } catch {
    // Ignore native persistence errors
  }
}

export async function exportPlanFile(
  filename: string,
  contents: string,
): Promise<'saved' | 'cancelled'> {
  if (getRuntimeMode() === 'desktop') {
    const { invoke } = await import('@tauri-apps/api/core');
    const savedPath = await invoke<string | null>('save_blueprint_json', {
      suggestedName: filename,
      contents,
    });
    return savedPath ? 'saved' : 'cancelled';
  }

  const blob = new Blob([contents], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
  return 'saved';
}

export function buildShareUrl(encodedPlan: string): string {
  if (getRuntimeMode() === 'web' && typeof window !== 'undefined') {
    const { protocol, hostname, origin, pathname } = window.location;
    if (
      (protocol === 'http:' || protocol === 'https:') &&
      hostname !== 'localhost' &&
      hostname !== '127.0.0.1' &&
      hostname !== '[::1]'
    ) {
      return `${origin}${pathname}#plan=${encodedPlan}`;
    }
  }
  return `${PUBLIC_WEB_URL}#plan=${encodedPlan}`;
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fall through to legacy textarea copy fallback
  }

  if (typeof document === 'undefined') return false;

  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.left = '-9999px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}
