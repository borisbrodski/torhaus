// The language service in its own thread, so typing never waits for it.
import { createService } from "./yamlService.js";

let svc = null;
self.onmessage = async ({ data }) => {
  const { id, op } = data;
  try {
    if (op === "init") {
      svc = createService(data.schema);
      self.postMessage({ id, result: true });
      return;
    }
    const result = await svc[op](data.text, data.position);
    self.postMessage({ id, result: result ?? null });
  } catch (e) {
    self.postMessage({ id, error: String(e?.message ?? e) });
  }
};
