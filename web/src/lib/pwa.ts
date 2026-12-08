// registerPWA installs the service worker that makes lirik installable as
// an app (it needs a secure origin: https, or localhost).
export function registerPWA() {
  if (!import.meta.env.PROD || !('serviceWorker' in navigator) || !window.isSecureContext) return
  addEventListener('load', () => navigator.serviceWorker.register('/sw.js', { scope: '/' }).catch(() => {}))
}
