"""Online integration check, separate from offline unittest discovery."""
import os
import tempfile
import unittest

import simulated


class NetworkPackageTest(unittest.TestCase):
    def test_required_matter_matches_manifest(self):
        matter, network = simulated.DEBS
        with tempfile.TemporaryDirectory() as work:
            path = os.path.join(work, "unifi.deb")
            simulated.fetch_deb(*network, path)
            control = simulated.deb_control(path)
            self.assertEqual(simulated.required_matter(control, network[1]), matter[1])