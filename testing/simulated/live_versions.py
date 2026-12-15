"""Live upgrade on a disposable GitHub-hosted runner, outside offline discovery."""
import json
import os
import tempfile
import unittest

import simulated


class NetworkPackageTest(unittest.TestCase):
    def test_discover_bundled_network_and_upgrade(self):
        with tempfile.TemporaryDirectory() as work:
            path = os.path.join(work, "versions.json")
            pins = simulated.load_pins(simulated.VERSIONS)
            pins["os_server"]["baseline_network"] = "0"
            with open(path, "w", encoding="utf-8") as f:
                json.dump(pins, f)
            print(simulated.update_versions(path, verify_current=True))
            result = simulated.load_pins(path)
            self.assertNotEqual(result["os_server"]["baseline_network"], "0")
            if result["os_server"]["version"] == simulated.PINS["os_server"]["version"]:
                self.assertEqual(result["os_server"], simulated.PINS["os_server"])
