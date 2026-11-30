// Unit tests for the crawler policy endpoint

import { assertEquals, assertStringIncludes } from "@std/assert";
import { app } from "../../src/app.ts";
import { _resetConfig, _setConfigForTest } from "../../src/config.ts";

Deno.test({
  name: "GET /robots.txt - serves the no-crawl policy without auth",
  async fn() {
    // Production mode, so auth middleware does not dev-bypass
    _setConfigForTest({ isDev: false, supabaseUrl: null });
    try {
      const res = await app.fetch(new Request("http://localhost/robots.txt"));
      assertEquals(res.status, 200);
      assertStringIncludes(
        res.headers.get("Content-Type") ?? "",
        "text/plain",
      );
      const body = await res.text();
      assertStringIncludes(body, "User-agent: *");
      assertStringIncludes(body, "Disallow: /");
    } finally {
      _resetConfig();
    }
  },
  sanitizeOps: false,
  sanitizeResources: false,
});
