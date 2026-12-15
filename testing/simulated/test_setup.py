import unittest

from simulated import ready, environment


class SetupTests(unittest.TestCase):
    def test_require_real_default_site(self):
        for body in ({}, {"data": []}, {"meta": {"rc": "ok"}, "data": [{"name": "other"}]},
                     {"meta": {"rc": "error"}, "data": [{"name": "default"}]}):
            self.assertFalse(ready(body))
        self.assertTrue(ready({"meta": {"rc": "ok"}, "data": [{"name": "default"}]}))

    def test_no_environment_injection(self):
        for invalid in ("", "a" * 32 + "\nUNIFI_API=other", None):
            with self.assertRaises(ValueError):
                environment(invalid)
        self.assertIn("UNIFI_API=https://127.0.0.1:11443\n", environment("a" * 32))
