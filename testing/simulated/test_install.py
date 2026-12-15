import hashlib
import io
import json
import os
import tempfile
import unittest
import urllib.parse
from contextlib import redirect_stdout
from unittest import mock

import simulated

HOSTED = {"GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted"}
DEB = "https://fw-download.ubnt.com/data/unifi/abc/unifi_11.1.61_amd64.deb"
NETWORK = ("unifi", "11.1.61-38169-1", "3" * 64)


def firmware(**over):
    f = {"product": "unifi", "platform": "uos-deb13-amd64", "channel": "release",
         "version": "v11.1.61-38169-1", "sha256_checksum": NETWORK[2],
         "_links": {"data": {"href": DEB}}}
    f.update(over)
    return {"_embedded": {"firmware": [f]}}


class GuardTest(unittest.TestCase):
    def test_requires_github_hosted(self):
        simulated.guard(HOSTED)
        for env in ({}, {**HOSTED, "GITHUB_ACTIONS": "false"}, {**HOSTED, "RUNNER_ENVIRONMENT": "self-hosted"}):
            with self.assertRaises(simulated.InstallError):
                simulated.guard(env)

    def test_install_refuses_before_any_work(self):
        with mock.patch.dict(os.environ, {}, clear=True), mock.patch.object(simulated, "fetch") as fetch:
            with self.assertRaises(simulated.InstallError):
                simulated.install()
            fetch.assert_not_called()

    def test_install_requires_root(self):
        with mock.patch.dict(os.environ, HOSTED), mock.patch("os.geteuid", return_value=1000), \
                mock.patch.object(simulated, "fetch") as fetch:
            with self.assertRaises(simulated.InstallError):
                simulated.install()
            fetch.assert_not_called()


class LogTest(unittest.TestCase):
    def test_prefix_and_sanitized(self):
        out = io.StringIO()
        with redirect_stdout(out):
            simulated.log("key", "a\nb\x1b[31m$(x)" + "z" * 300)
            simulated.log("empty", "")
        first, second = out.getvalue().splitlines()
        self.assertTrue(first.startswith("[uos] key"))
        self.assertNotIn("\x1b", first)
        self.assertIn("a?b??31m?(x)", first)
        self.assertLessEqual(len(first.split(None, 2)[2]), 200)
        self.assertTrue(second.endswith("none"))


class UrlTest(unittest.TestCase):
    def test_ubiquiti_https_only(self):
        self.assertTrue(simulated.ubnt_https("https://fw-download.ubnt.com/data/unifi-os-server/x-64"))
        self.assertTrue(simulated.ubnt_https("https://dl.ui.com/x.deb"))
        for bad in ("http://dl.ui.com/x", "https://evil.com/x", "https://ui.com.evil.com/x",
                    "https://user@dl.ui.com/x", "https://dl.ui.com:8443/x", "file:///etc/passwd"):
            self.assertFalse(simulated.ubnt_https(bad), bad)

    @mock.patch("simulated.subprocess.run")
    def test_redirect_refused(self, run):
        run.return_value.stdout = "302"
        run.return_value.returncode = 0
        with self.assertRaises(simulated.InstallError):
            simulated.download(DEB, "unused", 1024, 5)
        self.assertNotIn("-L", run.call_args.args[0])


class PickHrefTest(unittest.TestCase):
    def pick(self, meta):
        return simulated.pick_href(meta, *NETWORK)

    def test_exact_match(self):
        self.assertEqual(self.pick(firmware()), DEB)

    def test_refusals(self):
        for over in ({"version": "v11.1.62-1-1"}, {"platform": "uos-deb12-amd64"}, {"channel": "beta"},
                     {"product": "unifi-core"}, {"sha256_checksum": "0" * 64},
                     {"_links": {"data": {"href": "https://evil.com/unifi.deb"}}},
                     {"_links": {"data": {"href": DEB + "?x=1"}}}, {"_links": None}):
            with self.assertRaises(simulated.InstallError, msg=over):
                self.pick(firmware(**over))
        for meta in ({}, {"_embedded": None}, {"_embedded": {"firmware": [None]}}):
            with self.assertRaises(simulated.InstallError):
                self.pick(meta)


class FetchTest(unittest.TestCase):
    @mock.patch("simulated.download")
    def test_verify_download(self, download):
        with tempfile.NamedTemporaryFile() as f:
            f.write(b"package")
            f.flush()
            simulated.fetch(DEB, f.name, hashlib.sha256(b"package").hexdigest(), 1000, 10)
            download.assert_called_once_with(DEB, f.name, 1000, 10)
            with self.assertRaises(simulated.InstallError):
                simulated.fetch(DEB, f.name, "0" * 64, 1000, 10)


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
        self.assertIsNone(simulated.find_init(self.proc))
        self.add("60", "mnt:[6]", "systemd", "1", STATUS)
        self.assertEqual(simulated.find_init(self.proc), 60)

    def test_installed_versions(self):
        self.assertEqual(simulated.installed(STATUS), {"unifi-core": "6.0.132", "unifi": "10.6.109-36013-1"})


class NsTest(unittest.TestCase):
    def test_prefix(self):
        own = simulated.ns_prefix(42, True)
        self.assertEqual(own[:3], ["nsenter", "--target=42", "--user"])
        self.assertIn("--wd", own)
        self.assertEqual(own[own.index("--") + 1:own.index("--") + 3], ["/usr/bin/env", "-i"])
        self.assertNotIn("--user", simulated.ns_prefix(42, False))

    def test_server_version(self):
        sv = simulated.server_version
        self.assertEqual(sv('{"meta":{"rc":"ok","server_version":"11.1.61"},"data":[]}'), "11.1.61")
        self.assertIsNone(sv(""))
        self.assertIsNone(sv("<html>"))
        self.assertIsNone(sv('{"meta":[]}'))
        self.assertTrue(simulated.network_ready("11.1.61", NETWORK[1]))
        self.assertTrue(simulated.network_ready("11.1.61-38169", NETWORK[1]))
        for v in (None, "11.1.610", "11.1.6", "10.6.109"):
            self.assertFalse(simulated.network_ready(v, NETWORK[1]), v)


def serve(rows):
    """download() stand-in that writes metadata chosen by the query's product filter."""
    calls = []

    def download(url, dest, limit, seconds):
        q = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)
        calls.append(q)
        product = next(f.split("~~")[2] for f in q["filter"] if f.startswith("eq~~product~~"))
        with open(dest, "w") as f:
            json.dump({"_embedded": {"firmware": [rows[product]]}}, f)
    return download, calls


def row(product, platform, version, digest):
    return {"product": product, "platform": platform, "channel": "release", "version": "v" + version,
            "sha256_checksum": digest, "_links": {"data": {"href": DEB}}}


PINS = {"os_server": {"version": "6.0.24", "url": "https://fw-download.ubnt.com/data/unifi-os-server/x-64",
                      "sha256": "1" * 64, "baseline_network": "10.6.109-36013-1"},
        "debs": [{"product": "unifi-matter-controller", "version": "1.0.3", "sha256": "2" * 64},
                 dict(zip(("product", "version", "sha256"), NETWORK))]}
PINNED = {"unifi-os-server": row("unifi-os-server", "linux-x64", "6.0.24", "1" * 64),
          **{d["product"]: row(d["product"], simulated.PLATFORM, d["version"], d["sha256"]) for d in PINS["debs"]}}


class QueryTest(unittest.TestCase):
    def test_exact_version(self):
        q = urllib.parse.parse_qs(simulated.firmware_query("unifi", simulated.PLATFORM, "11.1.61-38169-1"))
        self.assertNotIn("limit", q)
        self.assertNotIn("sort", q)
        self.assertEqual(q["filter"], ["eq~~product~~unifi", f"eq~~platform~~{simulated.PLATFORM}",
                                       "eq~~channel~~release", "eq~~version~~v11.1.61-38169-1"])

    def test_latest(self):
        q = urllib.parse.parse_qs(simulated.firmware_query("unifi-os-server", "linux-x64"))
        self.assertEqual((q["limit"], q["sort"]), (["1"], ["-version"]))
        self.assertEqual(q["filter"], ["eq~~product~~unifi-os-server", "eq~~platform~~linux-x64",
                                       "eq~~channel~~release"])

    def test_fetch_deb_queries_exact_version(self):
        download, calls = serve(PINNED)
        with tempfile.TemporaryDirectory() as d, mock.patch.object(simulated, "download", download), \
                mock.patch.object(simulated, "fetch") as fetch:
            simulated.fetch_deb(*NETWORK, os.path.join(d, "unifi.deb"))
        self.assertIn("eq~~version~~v" + NETWORK[1], calls[0]["filter"])
        self.assertEqual(fetch.call_args.args[:3], (DEB, os.path.join(d, "unifi.deb"), NETWORK[2]))


class CheckVersionsTest(unittest.TestCase):
    def check(self, rows):
        download, calls = serve(rows)
        with mock.patch.object(simulated, "download", download):
            return simulated.check_versions(PINS), calls

    def test_current(self):
        table, calls = self.check(PINNED)
        self.assertEqual(len(calls), 3)
        self.assertTrue(all(q["limit"] == ["1"] and q["sort"] == ["-version"] for q in calls))
        lines = table.splitlines()
        self.assertEqual(lines[0], "| Product | Platform | Pinned | Latest | Status |")
        self.assertIn("| unifi-os-server | linux-x64 | 6.0.24 | 6.0.24 | current |", lines)
        self.assertEqual(len(lines), 5)

    def test_newer_and_drift(self):
        rows = {**PINNED, "unifi": row("unifi", simulated.PLATFORM, "11.2.1-1-1", "a" * 64),
                "unifi-matter-controller": {**PINNED["unifi-matter-controller"], "sha256_checksum": "b" * 64}}
        table, _ = self.check(rows)
        self.assertIn(f"| unifi | {simulated.PLATFORM} | {NETWORK[1]} | 11.2.1-1-1 | differs |", table)
        self.assertIn("| 1.0.3 | 1.0.3 | digest drift |", table)

    def test_rejects_unsafe_metadata(self):
        base = PINNED["unifi"]
        for over in ({"version": "v11.1.61|x"}, {"version": "11.1.61"}, {"version": "v11.1.61-<b>"},
                     {"sha256_checksum": "A" * 64}, {"sha256_checksum": "a" * 63}, {"sha256_checksum": None},
                     {"product": "unifi|x"}, {"platform": "linux-x64"}, {"channel": "beta"}):
            with self.assertRaises(simulated.InstallError, msg=over):
                self.check({**PINNED, "unifi": {**base, **over}})
        with self.assertRaises(simulated.InstallError):
            self.check({**PINNED, "unifi": None})


class MainTest(unittest.TestCase):
    def test_check_versions_skips_guard_and_install(self):
        out = io.StringIO()
        with mock.patch.dict(os.environ, {}, clear=True), redirect_stdout(out), \
                mock.patch.object(simulated, "check_versions", return_value="| table |"), \
                mock.patch.object(simulated, "install") as inst, mock.patch.object(simulated, "setup") as setup:
            simulated.main(["--check-versions"])
        self.assertEqual(out.getvalue(), "| table |\n")
        inst.assert_not_called()
        setup.assert_not_called()

    def test_rejects_unknown_args(self):
        for argv in (["--check"], ["--check-versions", "x"], ["x"]):
            with mock.patch.object(simulated, "check_versions") as check, \
                    mock.patch.object(simulated, "install") as inst, self.assertRaises(SystemExit):
                simulated.main(argv)
            check.assert_not_called()
            inst.assert_not_called()

    def test_default_path_guarded(self):
        with mock.patch.dict(os.environ, {}, clear=True), mock.patch.object(simulated, "install") as inst:
            with self.assertRaises(simulated.InstallError):
                simulated.main([])
            inst.assert_not_called()


if __name__ == "__main__":
    unittest.main()
