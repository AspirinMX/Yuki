// Keep standard JavaScript, web data APIs and the Deno console. The runtime's
// permission container and module loader enforce the underlying restrictions.
for (const name of [
  "Deno", "process", "Worker", "SharedWorker", "SharedArrayBuffer",
  "WebAssembly", "fetch", "WebSocket", "WebTransport", "EventSource",
  "navigator", "caches", "localStorage", "sessionStorage",
]) {
  Object.defineProperty(globalThis, name, {
    value: undefined,
    configurable: true,
    writable: false,
  });
}
