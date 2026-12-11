import hashlib
import os
import pathlib
import platform
import subprocess
import tarfile
import tempfile
import unittest
import zipfile


ROOT = pathlib.Path(__file__).resolve().parents[1]
VERSION = os.environ.get("AIS_VERSION", "0.1.0-rc10")
ARCHIVE = ROOT / "dist" / f"ais-macos-universal-{VERSION}.tar.gz"
WIN_ARCHIVE = ROOT / "dist" / f"ais-windows-{VERSION}.zip"


class PackageAcceptance(unittest.TestCase):
    def test_macos_universal_archive_installs_and_uninstalls_offline(self):
        self.assertTrue((ROOT / "scripts/package.sh").is_file(), "package builder is missing")
        subprocess.run(["sh", str(ROOT / "scripts/package.sh")], cwd=ROOT, check=True)
        self.assertTrue(ARCHIVE.is_file())
        for checksum_file in ("SHA256SUMS", "PACKAGE_SHA256SUMS"):
            subprocess.run(["shasum", "-a", "256", "-c", checksum_file], cwd=ROOT / "dist", check=True, capture_output=True)
        digest = hashlib.sha256(ARCHIVE.read_bytes()).hexdigest()
        self.assertIn(digest, (ROOT / "dist/PACKAGE_SHA256SUMS").read_text())

        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            with tarfile.open(ARCHIVE, "r:gz") as archive:
                members = archive.getmembers()
                names = [member.name for member in members]
                self.assertEqual(len(names), len(set(names)))
                self.assertTrue(all(not pathlib.PurePosixPath(n).is_absolute() and ".." not in pathlib.PurePosixPath(n).parts for n in names))
                self.assertTrue(all(member.isdir() or member.isfile() for member in members))
                archive.extractall(tmp)
            bundle = tmp / f"ais-macos-universal-{VERSION}"
            for name in ("ais", "install.sh", "uninstall.sh", "README.txt", "README.md"):
                self.assertTrue((bundle / name).is_file(), name)
            archs = subprocess.check_output(["lipo", "-archs", str(bundle / "ais")], text=True).split()
            self.assertEqual(set(archs), {"arm64", "x86_64"})
            runnable_archs = ("arm64", "x86_64") if platform.machine() == "arm64" else ("x86_64",)
            for arch in runnable_archs:
                version = subprocess.check_output(["arch", f"-{arch}", str(bundle / "ais"), "--version"], text=True).strip()
                self.assertEqual(version, f"ais {VERSION}")

            home = tmp / "home"
            home.mkdir()
            native = home / ".local/bin/codex"
            native.parent.mkdir(parents=True)
            native.write_text("native remains unchanged\n")
            before = native.read_bytes()
            data = home / ".ais"
            data.mkdir()
            (data / "keep").write_text("account data")
            prefix = home / "ais install"
            rc = home / ".zshrc"
            rc.write_text("export AIS_USER_SENTINEL=1\n")
            env = dict(os.environ, HOME=str(home), AIS_INSTALL_DIR=str(prefix), SHELL="/bin/zsh")
            subprocess.run(["sh", str(bundle / "install.sh")], cwd=tmp, env=env, check=True, capture_output=True)
            self.assertEqual(rc.read_text().count("AIS_MANAGED_PATH"), 1)
            self.assertEqual(subprocess.check_output([str(prefix / "bin/ais"), "--version"], env=env, text=True).strip(), f"ais {VERSION}")
            for name in ("codex", "claude", "agy"):
                self.assertEqual((prefix / "bin" / name).readlink(), pathlib.Path("ais"))
            subprocess.run(["sh", str(bundle / "uninstall.sh")], cwd=tmp, env=env, check=True, capture_output=True)
            self.assertEqual(rc.read_text(), "export AIS_USER_SENTINEL=1\n")
            self.assertFalse((prefix / "bin/ais").exists())
            self.assertEqual(native.read_bytes(), before)
            self.assertEqual((data / "keep").read_text(), "account data")

    def test_windows_archive_contents(self):
        subprocess.run(["sh", str(ROOT / "scripts/package.sh")], cwd=ROOT, check=True)
        self.assertTrue(WIN_ARCHIVE.is_file())
        win_digest = hashlib.sha256(WIN_ARCHIVE.read_bytes()).hexdigest()
        self.assertIn(win_digest, (ROOT / "dist/PACKAGE_SHA256SUMS").read_text())
        with zipfile.ZipFile(WIN_ARCHIVE) as zf:
            names = set(zf.namelist())
        prefix = f"ais-windows-{VERSION}/"
        for name in ("ais-windows-amd64.exe", "ais-windows-arm64.exe", "install.ps1", "uninstall.ps1", "README.txt", "README.md"):
            self.assertIn(prefix + name, names)


if __name__ == "__main__":
    unittest.main(verbosity=2)
