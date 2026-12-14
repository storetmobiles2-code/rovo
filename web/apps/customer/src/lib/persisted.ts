import { useSyncExternalStore } from 'react';

/**
 * A tiny client store persisted in `localStorage` (doc 17 §4: client state is the cart, the
 * location and preferences). Every storage read and write is wrapped so a private window or a
 * full quota falls back to memory. A stored value that fails `parse` is treated as absent.
 */
export interface PersistedStore<T> {
  get(): T;
  set(next: T | ((prev: T) => T)): void;
  reset(): void;
  subscribe(listener: () => void): () => void;
  use(): T;
}

export function createPersistedStore<T>(
  key: string,
  initial: T,
  parse: (raw: unknown) => T | undefined,
): PersistedStore<T> {
  const listeners = new Set<() => void>();
  let loaded = false;
  let value = initial;

  function read(): T {
    if (loaded) return value;
    loaded = true;
    try {
      const raw = globalThis.localStorage?.getItem(key);
      if (raw) value = parse(JSON.parse(raw)) ?? initial;
    } catch {
      value = initial;
    }
    return value;
  }

  function write(next: T) {
    value = next;
    loaded = true;
    try {
      globalThis.localStorage?.setItem(key, JSON.stringify(next));
    } catch {
      // Memory only.
    }
    for (const l of listeners) l();
  }

  const store: PersistedStore<T> = {
    get: read,
    set(next) {
      write(typeof next === 'function' ? (next as (prev: T) => T)(read()) : next);
    },
    reset() {
      try {
        globalThis.localStorage?.removeItem(key);
      } catch {
        // Memory only.
      }
      value = initial;
      loaded = true;
      for (const l of listeners) l();
    },
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    use() {
      return useSyncExternalStore(store.subscribe, read, read);
    },
  };

  // Another tab changed the value: drop the cached copy and tell subscribers.
  globalThis.addEventListener?.('storage', (e: StorageEvent) => {
    if (e.key !== key) return;
    loaded = false;
    for (const l of listeners) l();
  });

  return store;
}

export const isObject = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);
