"""Exercise the release packager with real plugin trees and a recording Go driver."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent
TARGETS = ["darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64"]


class PackagingTest(unittest.TestCase):
    def setUp(self):
        sandbox = tempfile.TemporaryDirectory()
        self.addCleanup(sandbox.cleanup)
        self.root = Path(sandbox.name) / "SideRead source"
        (self.root / "scripts").mkdir(parents=True)
        (self.root / "assets").mkdir()
        for name in ("scripts/package", "scripts/reader", "assets/logo.svg",
                     "LICENSE", "UI-SDK-LICENSE", "PRIVACY.md"):
            shutil.copy(ROOT / name, self.root / name)
        self.out = self.root / "build" / "marketplace"
        driver = self.root / "go"
        driver.write_text("""#!/bin/sh
set -eu
[ "$1" = build ]
while [ "$1" != -o ]; do shift; done
echo "$GOOS-$GOARCH" >> builds
echo "$GOOS-$GOARCH" > "$2"
chmod +x "$2"
""")
        driver.chmod(0o755)

    def package(self, *args, success=True):
        result = subprocess.run([self.root / "scripts/package", *args, self.out],
                                cwd=self.root, capture_output=True, text=True,
                                env=dict(os.environ, PATH=str(self.root) + os.pathsep + os.environ["PATH"]))
        self.assertEqual(result.returncode == 0, success, result.stderr)

    def test_agy_without_codex(self):
        self.check_host("agy")

    def test_codex_without_agy(self):
        self.check_host("codex")

    def test_combined_build(self):
        self.check_host("all")

    def check_host(self, host):
        plugins = []
        if host != "codex":
            shutil.copytree(ROOT / "plugins/agy", self.root / "plugins/agy")
            plugins.append("agy")
        if host != "agy":
            shutil.copytree(ROOT / "plugins/codex", self.root / "plugins/codex")
            plugins.append("sideread")
        if host == "all":
            self.package()
        else:
            self.package("--host", host)
        self.assertEqual(sorted(p.name for p in (self.out / "plugins").iterdir()), plugins)
        self.assertEqual((self.out / ".agents/plugins/marketplace.json").exists(), "sideread" in plugins)
        builds = self.root / "builds"
        self.assertEqual(sorted(builds.read_text().splitlines()), TARGETS)
        for name in plugins:
            plugin = self.out / "plugins" / name
            for target in TARGETS:
                binary = plugin / "scripts" / target
                self.assertEqual(binary.read_text().strip(), target)
                self.assertTrue(os.access(binary, os.X_OK))
            if name == "agy":
                server = json.loads((plugin / "mcp_config.json").read_text())["mcpServers"]["sideread"]
                self.assertIn("${PLUGIN_ROOT}/scripts/reader", server["args"])
            else:
                server = json.loads((plugin / ".mcp.json").read_text())["mcpServers"]["sideread"]
                manifest = json.loads((plugin / ".codex-plugin/plugin.json").read_text())
                self.assertEqual(server["env"]["SIDEREAD_PLUGIN_VERSION"], manifest["version"])

    def test_missing_manifest_or_existing_destination(self):
        shutil.copytree(ROOT / "plugins/agy", self.root / "plugins/agy")
        self.package(success=False)
        self.assertFalse(self.out.exists())
        self.out.mkdir()
        self.package("--host", "agy", success=False)
        self.assertFalse((self.root / "builds").exists())


if __name__ == "__main__":
    unittest.main()
