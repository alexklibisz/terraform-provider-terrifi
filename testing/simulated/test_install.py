import hashlib
import io
import os
import tempfile
import time
import unittest
from contextlib import redirect_stdout
from unittest import mock

import install

HOSTED = {"GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted"}
DEB = "https://fw-download.ubnt.com/data/unifi/abc/unifi_11.1.61_amd64.deb"


def firmware(**over):
    f = {"product": "unifi", "platform": "uos-deb13-amd64", "channel": "release",
         "version": "v11.1.61-38169-1", "sha256_checksum": install.DEBS[1][2],
         "_links": {"data": {"href": DEB}}}
    f.update(over)
    return {"_embedded": {"firmware": [f]}}


class GuardTest(unittest.TestCase):
    def test_requires_github_hosted(self):
        install.guard(HOSTED)
        for env in ({}, {**HOSTED, "GITHUB_ACTIONS": "false"}, {**HOSTED, "RUNNER_ENVIRONMENT": "self-hosted"}):
            with self.assertRaises(install.InstallError):
                install.guard(env)

    def test_install_refuses_before_any_work(self):
        with mock.patch.dict(os.environ, {}, clear=True), mock.patch.object(install, "fetch") as fetch:
            with self.assertRaises(install.InstallError):
                install.install()
            fetch.assert_not_called()

    def test_install_requires_root(self):
        with mock.patch.dict(os.environ, HOSTED), mock.patch("os.geteuid", return_value=1000), \
                mock.patch.object(install, "fetch") as fetch:
            with self.assertRaises(install.InstallError):
                install.install()
            fetch.assert_not_called()


class LogTest(unittest.TestCase):
    def test_prefix_and_sanitized(self):
        out = io.StringIO()
        with redirect_stdout(out):
            install.log("key", "a\nb\x1b[31m$(x)" + "z" * 300)
            install.log("empty", "")
        first, second = out.getvalue().splitlines()
        self.assertTrue(first.startswith("[uos] key"))
        self.assertNotIn("\x1b", first)
        self.assertIn("a?b??31m?(x)", first)
        self.assertLessEqual(len(first.split(None, 2)[2]), 200)
        self.assertTrue(second.endswith("none"))


class UrlTest(unittest.TestCase):
    def test_ubiquiti_https_only(self):
        self.assertTrue(install.ubnt_https(install.INSTALLER[0]))
        self.assertTrue(install.ubnt_https("https://dl.ui.com/x.deb"))
        for bad in ("http://dl.ui.com/x", "https://evil.com/x", "https://ui.com.evil.com/x",
                    "https://user@dl.ui.com/x", "https://dl.ui.com:8443/x", "file:///etc/passwd"):
            self.assertFalse(install.ubnt_https(bad), bad)

    def test_redirect_off_host_refused(self):
        with self.assertRaises(install.InstallError):
            install._Redirects().redirect_request(None, None, 302, "", {}, "https://evil.com/x.deb")


class PickHrefTest(unittest.TestCase):
    def pick(self, meta):
        return install.pick_href(meta, *install.DEBS[1])

    def test_exact_match(self):
        self.assertEqual(self.pick(firmware()), DEB)

    def test_refusals(self):
        for over in ({"version": "v11.1.62-1-1"}, {"platform": "uos-deb12-amd64"}, {"channel": "beta"},
                     {"product": "unifi-core"}, {"sha256_checksum": "0" * 64},
                     {"_links": {"data": {"href": "https://evil.com/unifi.deb"}}},
                     {"_links": {"data": {"href": DEB + "?x=1"}}}, {"_links": None}):
            with self.assertRaises(install.InstallError, msg=over):
                self.pick(firmware(**over))
        for meta in ({}, {"_embedded": None}, {"_embedded": {"firmware": [None]}}):
            with self.assertRaises(install.InstallError):
                self.pick(meta)


class CopyVerifiedTest(unittest.TestCase):
    data = b"x" * 3_000_000

    def copy(self, digest, limit=10**8, deadline=None):
        out = io.BytesIO()
        n = install.copy_verified(io.BytesIO(self.data), out, digest, limit, deadline or time.monotonic() + 60)
        return n, out.getvalue()

    def test_ok(self):
        self.assertEqual(self.copy(hashlib.sha256(self.data).hexdigest()), (len(self.data), self.data))

    def test_digest_size_and_time(self):
        good = hashlib.sha256(self.data).hexdigest()
        for kw in ({"digest": "0" * 64}, {"digest": good, "limit": 1000}, {"digest": good, "deadline": 1}):
            with self.assertRaises(install.InstallError, msg=kw):
                self.copy(**kw)


STATUS = "Package: unifi-core\nStatus: install ok installed\nVersion: 6.0.132\n\nPackage: unifi\nStatus: install ok installed\nVersion: 10.6.109-36013-1\n"


class FindInitTest(unittest.TestCase):
    def setUp(self):
        self.proc = tempfile.mkdtemp()
        self.addCleanup(__import__("shutil").rmtree, self.proc)
        self.add("self", "mnt:[1]", "python3", "1", None)

    def add(self, pid, mnt, comm, nspid, status):
        d = os.path.join(self.proc, pid)
        os.makedirs(os.path.join(d, "ns"))
        os.symlink(mnt, os.path.join(d, "ns", "mnt"))
        with open(os.path.join(d, "comm"), "w") as f:
            f.write(comm + "\n")
        with open(os.path.join(d, "status"), "w") as f:
            f.write(f"Name:\t{comm}\nNSpid:\t{pid}\t{nspid}\n" if nspid != "host" else f"NSpid:\t{pid}\n")
        if status is not None:
            os.makedirs(os.path.join(d, "root/var/lib/dpkg"))
            with open(os.path.join(d, "root/var/lib/dpkg/status"), "w") as f:
                f.write(status)

    def test_finds_namespace_init_with_unifi_core(self):
        self.add("10", "mnt:[1]", "systemd", "host", STATUS)            # host init
        self.add("20", "mnt:[2]", "systemd", "1", "Package: bash\nStatus: install ok installed\n")
        self.add("30", "mnt:[3]", "systemd", "2", STATUS)               # not pid 1 in its ns
        self.add("40", "mnt:[4]", "bash", "1", STATUS)                  # not systemd
        self.add("50", "mnt:[5]", "systemd", "1", STATUS.replace("ok installed", "ok half-installed", 1))
        self.assertIsNone(install.find_init(self.proc))
        self.add("60", "mnt:[6]", "systemd", "1", STATUS)
        self.assertEqual(install.find_init(self.proc), 60)

    def test_installed_versions(self):
        self.assertEqual(install.installed(STATUS), {"unifi-core": "6.0.132", "unifi": "10.6.109-36013-1"})


class NsTest(unittest.TestCase):
    def test_prefix(self):
        own = install.ns_prefix(42, True)
        self.assertEqual(own[:3], ["nsenter", "--target=42", "--user"])
        self.assertIn("--wd", own)
        self.assertEqual(own[own.index("--") + 1:own.index("--") + 3], ["/usr/bin/env", "-i"])
        self.assertNotIn("--user", install.ns_prefix(42, False))

    def test_server_version(self):
        sv = install.server_version
        self.assertEqual(sv('{"meta":{"rc":"ok","server_version":"11.1.61"},"data":[]}'), "11.1.61")
        self.assertIsNone(sv(""))
        self.assertIsNone(sv("<html>"))
        self.assertIsNone(sv('{"meta":[]}'))
        self.assertTrue(install.network_ready("11.1.61"))
        self.assertTrue(install.network_ready("11.1.61-38169"))
        for v in (None, "11.1.610", "11.1.6", "10.6.109"):
            self.assertFalse(install.network_ready(v), v)


if __name__ == "__main__":
    unittest.main()
