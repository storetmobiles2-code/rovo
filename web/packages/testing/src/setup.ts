/**
 * Shared Vitest setup (jsdom): jest-dom matchers, Testing Library cleanup, browser API
 * polyfills Radix needs, English i18n with every namespace loaded, and the time limits below.
 * Use via `test.setupFiles: ['@rovo/testing/setup']`.
 */
import '@testing-library/jest-dom/vitest';
import { cleanup, configure } from '@testing-library/react';
import { afterEach, vi } from 'vitest';
import { i18n, initI18n, NAMESPACES } from '@rovo/i18n';

// These suites render whole routes, type with user-event and run axe. That is CPU work, so it takes
// several times longer on a busy CI runner than on a laptop. The limits exist to stop a hung test,
// not to measure speed: a wait that succeeds still returns at once. `testTimeout` must stay above
// `asyncUtilTimeout`, or a missing element is reported as a bare timeout without the DOM.
configure({ asyncUtilTimeout: 5_000 });
vi.setConfig({ testTimeout: 20_000, hookTimeout: 20_000 });

if (typeof window !== 'undefined') {
  if (!window.matchMedia) {
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        onchange: null,
        addListener: () => {},
        removeListener: () => {},
        addEventListener: () => {},
        removeEventListener: () => {},
        dispatchEvent: () => false,
      }) as MediaQueryList;
  }
  if (!('ResizeObserver' in window)) {
    class ResizeObserverStub {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    (window as unknown as { ResizeObserver: unknown }).ResizeObserver = ResizeObserverStub;
  }
  const proto = window.HTMLElement.prototype as unknown as Record<string, unknown>;
  proto.scrollIntoView ??= () => {};
  proto.hasPointerCapture ??= () => false;
  proto.releasePointerCapture ??= () => {};
}

await initI18n({ namespaces: [...NAMESPACES], language: 'en' });

afterEach(async () => {
  cleanup();
  try {
    localStorage.clear();
  } catch {
    /* ignore */
  }
  if (i18n.language !== 'en') await i18n.changeLanguage('en');
});
