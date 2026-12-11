import {test as nodeTest} from "node:test";

const maxAttempts = 3;

export function test(name, options, body) {
  if (typeof options === "function") {
    body = options;
    options = {};
  }
  return nodeTest(name, options, async context => {
    for (let attempt = 1; attempt <= maxAttempts; attempt++) {
      try {
        await body(context);
        if (attempt > 1) context.diagnostic(`Passed on attempt ${attempt}/${maxAttempts}`);
        return;
      } catch (error) {
        context.diagnostic(`Attempt ${attempt}/${maxAttempts} failed: ${error?.stack ?? error}`);
        if (attempt === maxAttempts) throw error;
        context.diagnostic(`Retrying ${name} (attempt ${attempt + 1}/${maxAttempts})`);
      }
    }
  });
}
