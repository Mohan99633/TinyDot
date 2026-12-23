"""Exercise catalog browsing against TinyDot, intercepting downloads in Chromium."""

import json
import os
import socket
import subprocess
import tempfile
import time
import unittest
import urllib.request

BINARY = os.getenv("TINYDOT_TEST_BINARY")
CHROMIUM = os.getenv("TINYDOT_TEST_CHROMIUM")


@unittest.skipUnless(BINARY and CHROMIUM, "set TINYDOT_TEST_BINARY and TINYDOT_TEST_CHROMIUM for browser checks")
class CatalogWebTests(unittest.TestCase):
    def test_choose_and_pull(self):
        from playwright.sync_api import expect, sync_playwright

        model = "qwen3-0.6b"
        with tempfile.TemporaryDirectory() as home, sync_playwright() as playwright:
            env = dict(os.environ, TINYDOT_HOME=home)
            expected = json.loads(subprocess.check_output([BINARY, "catalog", model], env=env))
            with socket.socket() as listener:
                listener.bind(("127.0.0.1", 0))
                port = listener.getsockname()[1]
            url = f"http://127.0.0.1:{port}"
            browser = playwright.chromium.launch(executable_path=CHROMIUM)
            with subprocess.Popen([BINARY, "serve", "--port", str(port)], env=env) as runtime:
                try:
                    for _ in range(100):
                        self.assertIsNone(runtime.poll())
                        try:
                            with urllib.request.urlopen(url + "/api/v1/catalog", timeout=1) as response:
                                entries = json.load(response)
                            break
                        except OSError:
                            time.sleep(0.05)
                    else:
                        self.fail("runtime did not start")
                    self.assertGreater(len(entries), 100)
                    page = browser.new_page(viewport={"width": 390, "height": 844})
                    pulls = []

                    def intercept(route):
                        pulls.append(route.request.post_data_json)
                        route.fulfill(content_type="application/x-ndjson", body=json.dumps({
                            "stage": "installed", "model": model,
                        }) + "\n")

                    page.route("**/api/v1/models/pull", intercept)
                    page.route("**/api/v1/models", lambda route: route.fulfill(json=[expected] if pulls else []))
                    page.goto(url)
                    page.get_by_role("button", name="Model hub", exact=True).click()
                    page.get_by_text(f"{len(entries)} of {len(entries)} models").wait_for()
                    search = page.get_by_role("searchbox", name="Filter catalog")
                    selector = page.get_by_role("combobox", name="Catalog model")
                    page.get_by_role("button", name="Everyday chat").click()
                    expect(selector).to_have_value(model)
                    search.fill("Qwen 3 0.6B")
                    expect(selector).to_have_value("")
                    selector.select_option(model)
                    pull = page.get_by_role("button", name="Pull model")
                    expect(pull).to_be_enabled()
                    page.get_by_role("combobox", name="Category").select_option("Coding")
                    expect(pull).to_be_disabled()
                    expect(selector).to_be_disabled()
                    page.get_by_role("combobox", name="Category").select_option("")
                    selector.select_option(model)
                    self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
                    self.assertFalse(pulls)
                    pull.click()
                    expect(page.get_by_text("Installed " + model, exact=True)).to_be_visible()
                    expect(pull).to_be_disabled()
                    self.assertEqual(pulls, [expected])
                    page.get_by_role("button", name="Chat", exact=True).click()
                    expect(page.get_by_role("combobox", name="Chat model")).to_have_value(model)
                finally:
                    runtime.terminate()
                    runtime.wait(timeout=10)
                    browser.close()
