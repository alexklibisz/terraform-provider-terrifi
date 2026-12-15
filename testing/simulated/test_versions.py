import copy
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

OS_URL = "https://fw-download.ubnt.com/data/unifi-os-server/x-linux-x64-6.0.24-y.24-x64"
PINS = {
    "os_server": {"version": "6.0.24", "url": OS_URL, "sha256": "1" * 64, "baseline_network": "10.6.109-36013-1"},
    "debs": [
        {"product": "unifi-matter-controller", "version": "1.0.3", "sha256": "2" * 64},
        {"product": "unifi", "version": "11.1.61-38169-1", "sha256": "3" * 64},
    ],
}


def write(d, pins):
    path = os.path.join(d, "versions.json")
    with open(path, "w") as f:
        json.dump(pins, f)
    return path


class LoadPinsTest(unittest.TestCase):
    def test_bundled_file_is_valid_and_drives_constants(self):
        pins = simulated.load_pins(simulated.VERSIONS)
        self.assertEqual(simulated.PINS, pins)

    def test_round_trip(self):
        with tempfile.TemporaryDirectory() as d:
            self.assertEqual(simulated.load_pins(write(d, PINS)), PINS)

    def test_rejects_malformed(self):
        def mutate(f):
            p = copy.deepcopy(PINS)
            f(p)
            return p
        bad = [
            mutate(lambda p: p.update(extra=1)),
            mutate(lambda p: p.pop("debs")),
            mutate(lambda p: p["os_server"].pop("baseline_network")),
            mutate(lambda p: p["os_server"].update(url="https://evil.com/x")),
            mutate(lambda p: p["os_server"].update(url=OS_URL + "?x=1")),
            mutate(lambda p: p["os_server"].update(version="6.0.24-beta")),
            mutate(lambda p: p["os_server"].update(sha256="A" * 64)),
            mutate(lambda p: p["debs"].reverse()),
            mutate(lambda p: p["debs"].pop()),
            mutate(lambda p: p["debs"][1].update(version="v11")),
            mutate(lambda p: p["debs"][1].update(sha256=None)),
            mutate(lambda p: p["debs"][0].update(extra="x")),
            [],
        ]
        with tempfile.TemporaryDirectory() as d:
            for pins in bad:
                with self.assertRaises(simulated.InstallError, msg=pins):
                    simulated.load_pins(write(d, pins))
            with open(os.path.join(d, "versions.json"), "w") as f:
                f.write("{")
            with self.assertRaises(simulated.InstallError):
                simulated.load_pins(os.path.join(d, "versions.json"))


class UpgradeTest(unittest.TestCase):
    pin = {"version": "11.1.61-38169-1", "sha256": "3" * 64}

    def test_newer(self):
        for v in ("11.1.62-1-1", "11.2.0-1-1", "12.0.0", "11.1.61-38169-2", "11.1.61-38169-1-1"):
            self.assertTrue(simulated.upgrade("unifi", self.pin, v, "4" * 64), v)

    def test_same_version(self):
        self.assertFalse(simulated.upgrade("unifi", self.pin, "11.1.61-38169-1", "3" * 64))
        self.assertFalse(simulated.upgrade("unifi", self.pin, "11.1.61-38169-1"))

    def test_rejects_digest_drift_and_downgrade(self):
        with self.assertRaisesRegex(simulated.InstallError, "sha256"):
            simulated.upgrade("unifi", self.pin, "11.1.61-38169-1", "4" * 64)
        for v in ("11.1.60-99999-1", "10.9.9", "11.1.61", "11.1.61.38169.1"):
            with self.assertRaisesRegex(simulated.InstallError, "not newer", msg=v):
                simulated.upgrade("unifi", self.pin, v, "4" * 64)


CONTROL = ("Package: unifi\nVersion: 11.2.1-1-1\nDepends: binutils, unifi-core (>= 4.0),\n"
           " unifi-matter-controller (= 1.0.4), mongodb-server | mongodb-10gen\n")


class RequiredMatterTest(unittest.TestCase):
    def test_exact_dependency(self):
        self.assertEqual(simulated.required_matter(CONTROL, "11.2.1-1-1"), "1.0.4")

    def test_refusals(self):
        for text in (CONTROL.replace("Package: unifi", "Package: unifi-core"),
                     CONTROL.replace("Version: 11.2.1-1-1", "Version: 11.2.1-1-2"),
                     CONTROL.replace("(= 1.0.4)", "(>= 1.0.4)"),
                     CONTROL.replace("unifi-matter-controller (= 1.0.4)", "foo | unifi-matter-controller (= 1.0.4)"),
                     CONTROL.replace(" unifi-matter-controller (= 1.0.4),", ""),
                     CONTROL + "Depends: unifi-matter-controller (= 1.0.5)\n",
                     CONTROL.replace("(= 1.0.4)", "(= 1.0.4~rc1)"), ""):
            with self.assertRaises(simulated.InstallError, msg=text):
                simulated.required_matter(text, "11.2.1-1-1")

    @mock.patch("simulated.run")
    def test_reads_control_without_installing(self, run):
        run.return_value.returncode, run.return_value.stdout = 0, CONTROL
        self.assertEqual(simulated.deb_control("/tmp/x/unifi.deb"), CONTROL)
        self.assertEqual(run.call_args.args[0], ["dpkg-deb", "-f", "/tmp/x/unifi.deb", "Package", "Version", "Depends"])
        run.return_value.returncode = 2
        with self.assertRaises(simulated.InstallError):
            simulated.deb_control("/tmp/x/unifi.deb")


class WritePinsTest(unittest.TestCase):
    def test_atomic_replace(self):
        with tempfile.TemporaryDirectory() as d:
            path = write(d, PINS)
            os.chmod(path, 0o644)
            new = copy.deepcopy(PINS)
            new["debs"][1]["version"] = "11.2.1-1-1"
            simulated.write_pins(path, new)
            self.assertEqual(simulated.load_pins(path), new)
            self.assertEqual(os.stat(path).st_mode & 0o777, 0o644)
            self.assertEqual(os.listdir(d), ["versions.json"])
            with open(path) as f:
                self.assertTrue(f.read().endswith("}\n"))

    def test_invalid_pins_leave_file_untouched(self):
        with tempfile.TemporaryDirectory() as d:
            path = write(d, PINS)
            bad = copy.deepcopy(PINS)
            bad["os_server"]["url"] = "https://evil.com/x"
            with self.assertRaises(simulated.InstallError):
                simulated.write_pins(path, bad)
            self.assertEqual(simulated.load_pins(path), PINS)
            self.assertEqual(os.listdir(d), ["versions.json"])


def sha(data):
    return hashlib.sha256(data).hexdigest()


class Feed:
    """download() stand-in: firmware metadata keyed by (product, version or None), artifacts by URL."""

    def __init__(self):
        self.rows, self.blobs, self.urls = {}, {}, []

    def release(self, product, platform, version, latest=True, data=None, href=None, digest=None):
        data = data if data is not None else f"{product}-{version}".encode()
        href = href or f"https://fw-download.ubnt.com/data/{product}/{product}_{version}" + \
            ("" if product == simulated.OS_PRODUCT else ".deb")
        row = {"product": product, "platform": platform, "channel": "release", "version": "v" + version,
               "sha256_checksum": digest or sha(data), "_links": {"data": {"href": href}}}
        self.rows[(product, version)] = row
        if latest:
            self.rows[(product, None)] = row
        self.blobs[href] = data
        return row

    def download(self, url, dest, limit, seconds):
        self.urls.append(url)
        if not url.startswith(simulated.FW_API + "?"):
            with open(dest, "wb") as f:
                f.write(self.blobs[url])
            return
        filters = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)["filter"]
        get = lambda k: next((f.split("~~")[2] for f in filters if f.startswith(f"eq~~{k}~~")), None)
        version = get("version")
        row = self.rows.get((get("product"), version and version[1:]))
        with open(dest, "w") as f:
            json.dump({"_embedded": {"firmware": [row] if row else []}}, f)


def current_feed():
    """A feed whose latest releases exactly match PINS (artifact bytes are never fetched)."""
    feed = Feed()
    feed.release(simulated.OS_PRODUCT, simulated.OS_PLATFORM, "6.0.24", digest="1" * 64)
    for d in PINS["debs"]:
        feed.release(d["product"], simulated.PLATFORM, d["version"], digest=d["sha256"])
    return feed


class UpdateVersionsTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = write(tmp.name, PINS)
        with open(self.path, "rb") as f:
            self.original = f.read()
        self.feed = current_feed()
        self.control = None
        self.install = self.enterContext(mock.patch.object(simulated, "install", return_value=(123, "10.6.109-36013-1")))

    def update(self):
        def run(args, seconds, *a, **kw):
            self.assertEqual(args[:2], ["dpkg-deb", "-f"])
            with open(args[2], "rb") as f:
                self.assertEqual(f.read(), self.feed.blobs[self.network["_links"]["data"]["href"]])
            return mock.Mock(returncode=0, stdout=self.control)
        with mock.patch.object(simulated, "download", self.feed.download), mock.patch.object(simulated, "run", run):
            return simulated.update_versions(self.path)

    def new_network(self, version="11.2.1-1-1", matter="1.0.4"):
        self.network = self.feed.release("unifi", simulated.PLATFORM, version)
        self.control = f"Package: unifi\nVersion: {version}\nDepends: unifi-core, unifi-matter-controller (= {matter})\n"

    def assertUntouched(self):
        with open(self.path, "rb") as f:
            self.assertEqual(f.read(), self.original)

    def test_noop_when_current(self):
        self.feed.release("unifi-matter-controller", simulated.PLATFORM, "9.9.9")  # newer Matter is ignored
        summary = self.update()
        self.install.assert_not_called()
        self.assertIn("unchanged", summary)
        self.assertUntouched()
        self.assertTrue(all(u.startswith(simulated.FW_API) for u in self.feed.urls))
        products = [u for u in self.feed.urls if "unifi-matter-controller" in urllib.parse.unquote(u)]
        self.assertEqual(products, [])

    def test_network_upgrade_pulls_required_matter(self):
        self.feed.release("unifi-matter-controller", simulated.PLATFORM, "1.0.4", latest=False)
        self.feed.release("unifi-matter-controller", simulated.PLATFORM, "1.0.9")  # latest, but not required
        self.new_network()
        summary = self.update()
        pins = simulated.load_pins(self.path)
        self.assertEqual(pins["os_server"], PINS["os_server"])
        self.assertEqual(pins["debs"], [
            {"product": "unifi-matter-controller", "version": "1.0.4", "sha256": sha(b"unifi-matter-controller-1.0.4")},
            {"product": "unifi", "version": "11.2.1-1-1", "sha256": sha(b"unifi-11.2.1-1-1")}])
        self.assertIn("unifi 11.1.61-38169-1 -> 11.2.1-1-1", summary)
        self.assertIn("unifi-matter-controller 1.0.3 -> 1.0.4", summary)
        self.assertIn("https://fw-download.ubnt.com/data/unifi-matter-controller/unifi-matter-controller_1.0.4.deb",
                      self.feed.urls)
        self.assertNotIn("https://fw-download.ubnt.com/data/unifi-matter-controller/unifi-matter-controller_1.0.9.deb",
                         self.feed.urls)

    def test_network_upgrade_with_same_matter(self):
        self.new_network(matter="1.0.3")
        summary = self.update()
        pins = simulated.load_pins(self.path)
        self.assertEqual(pins["debs"][0], PINS["debs"][0])
        self.assertEqual(pins["debs"][1]["version"], "11.2.1-1-1")
        self.assertNotIn("unifi-matter-controller 1.0.3 ->", summary)

    def test_os_only_rechecks_pinned_network_dependency(self):
        self.feed.release(simulated.OS_PRODUCT, simulated.OS_PLATFORM, "6.0.30")
        self.new_network(PINS["debs"][1]["version"], "1.0.3")
        self.network["sha256_checksum"] = PINS["debs"][1]["sha256"]
        def fetch(product, version, digest, dest):
            self.assertEqual(version, PINS["debs"][1]["version"])
            self.feed.download(self.network["_links"]["data"]["href"], dest, 100, 10)
        with mock.patch.object(simulated, "fetch_deb", fetch):
            self.update()
        self.assertTrue(self.install.call_args.kwargs["discover"])
        self.assertEqual(simulated.load_pins(self.path)["debs"], PINS["debs"])

    def test_failed_upgrade_never_writes(self):
        self.new_network(matter="1.0.3")
        self.install.side_effect = simulated.InstallError("not ready")
        with self.assertRaisesRegex(simulated.InstallError, "not ready"):
            self.update()
        self.assertUntouched()

    def test_os_upgrade_records_observed_baseline(self):
        self.new_network(matter="1.0.3")
        self.install.return_value = (123, "10.6.110-1")
        row = self.feed.release(simulated.OS_PRODUCT, simulated.OS_PLATFORM, "6.0.30")
        summary = self.update()
        os_pin = simulated.load_pins(self.path)["os_server"]
        self.assertEqual(os_pin, {"version": "6.0.30", "url": row["_links"]["data"]["href"],
                                  "sha256": sha(b"unifi-os-server-6.0.30"), "baseline_network": "10.6.110-1"})
        self.assertIn("unifi-os-server 6.0.24 -> 6.0.30", summary)
        self.assertIn("baseline", summary)
        self.assertEqual(self.install.call_args.args[0], simulated.load_pins(self.path))

    def test_refusals_leave_file_untouched(self):
        def drift(): self.feed.release("unifi", simulated.PLATFORM, "11.1.61-38169-1", digest="4" * 64)
        def downgrade(): self.feed.release("unifi", simulated.PLATFORM, "11.1.60-1-1")
        def os_downgrade(): self.feed.release(simulated.OS_PRODUCT, simulated.OS_PLATFORM, "6.0.23")
        def bad_artifact(): self.new_network(); self.feed.blobs[self.network["_links"]["data"]["href"]] = b"evil"
        def bad_os_url(): self.feed.release(simulated.OS_PRODUCT, simulated.OS_PLATFORM, "6.0.30",
                                            href="https://evil.com/installer")
        def os_url_query(): self.feed.release(simulated.OS_PRODUCT, simulated.OS_PLATFORM, "6.0.30",
                                              href=OS_URL + "?x=1")
        def older_matter(): self.new_network(matter="1.0.2")
        def missing_matter(): self.new_network(matter="1.0.4")
        def wrong_matter_row():
            self.new_network(matter="1.0.4")
            self.feed.rows[("unifi-matter-controller", "1.0.4")] = self.feed.release(
                "unifi-matter-controller", simulated.PLATFORM, "1.0.5", latest=False)
        def wrong_control(): self.new_network(); self.control = self.control.replace("11.2.1-1-1", "11.2.1-1-2")
        for case in (drift, downgrade, os_downgrade, bad_artifact, bad_os_url, os_url_query, older_matter,
                     missing_matter, wrong_matter_row, wrong_control):
            with self.subTest(case.__name__):
                self.feed, self.control = current_feed(), None
                case()
                with self.assertRaises(simulated.InstallError):
                    self.update()
                self.assertUntouched()


class MainUpdateTest(unittest.TestCase):
    def test_update_versions_skips_guard_and_install(self):
        out = io.StringIO()
        with mock.patch.dict(os.environ, {}, clear=True), redirect_stdout(out), \
                mock.patch.object(simulated, "update_versions", return_value="summary") as update, \
                mock.patch.object(simulated, "install") as inst:
            simulated.main(["--update-versions"])
        update.assert_called_once_with()
        self.assertEqual(out.getvalue(), "summary\n")
        inst.assert_not_called()

    def test_publisher_validates_before_writing(self):
        with mock.patch.dict(os.environ, {"VERIFIED_PINS": "{}"}), mock.patch.object(simulated, "write_pins") as write:
            with self.assertRaises(simulated.InstallError):
                simulated.main(["--apply-versions"])
            write.assert_not_called()

    def test_rejects_extra_args(self):
        with mock.patch.object(simulated, "update_versions") as update, self.assertRaises(SystemExit):
            simulated.main(["--update-versions", "x"])
        update.assert_not_called()


if __name__ == "__main__":
    unittest.main()