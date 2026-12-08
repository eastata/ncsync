import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parent.parent


class CollectLicensesTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="license test ")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name) / "repository"
        (self.root / "scripts").mkdir(parents=True)
        shutil.copy(ROOT / "scripts/collect-licenses.sh", self.root / "scripts")
        shutil.copytree(ROOT / "third_party", self.root / "third_party")
        shutil.copy(ROOT / "LICENSE", self.root / "LICENSE")
        (self.root / ".go-version").write_text("1.27.4\n")

        self.goroot = self.root / "tool chain"
        self.goroot.mkdir()
        for path in ("LICENSE", "PATENTS"):
            (self.goroot / path).write_text("Go " + path)
        for name in ("crypto", "net", "text"):
            directory = self.goroot / "src/vendor/golang.org/x" / name
            directory.mkdir(parents=True)
            for path in ("LICENSE", "PATENTS"):
                (directory / path).write_text(name + " " + path)

        entries = []
        for line in (self.root / "third_party/modules.txt").read_text().splitlines():
            module, version, _, files = line.split("|")
            directory = self.root / "module cache" / (module + "@" + version)
            for path in files.split():
                file = directory / path
                file.parent.mkdir(parents=True, exist_ok=True)
                file.write_text(module + " " + path)
            entries.append(f"{module}|{version}|{directory}")
        self.listing = self.root / "listing"
        self.listing.write_text("\n".join(entries) + "\n")

        bindir = self.root / "bin"
        bindir.mkdir()
        go = bindir / "go"
        go.write_text(
            "#!/bin/sh\n"
            'case "$1 $2" in\n'
            '  "env GOVERSION") echo "${FAKE_VERSION:-go1.27.4}" ;;\n'
            '  "env GOROOT") printf "%s\\n" "$FAKE_GOROOT" ;;\n'
            '  "list -deps") cat "$FAKE_LISTING" ;;\n'
            '  *) exit 1 ;;\n'
            "esac\n"
        )
        go.chmod(0o755)
        self.env = os.environ.copy()
        self.env.update(
            PATH=str(bindir) + os.pathsep + self.env["PATH"],
            FAKE_GOROOT=str(self.goroot),
            FAKE_LISTING=str(self.listing),
        )
        self.output = self.root / "output with spaces"

    def run_collector(self):
        return subprocess.run(
            ["sh", str(self.root / "scripts/collect-licenses.sh"), str(self.output)],
            cwd=self.root,
            env=self.env,
            text=True,
            capture_output=True,
            check=False,
        )

    def test_copies_reviewed_and_nested_notices(self):
        result = self.run_collector()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.output / "LICENSE").read_bytes(), (self.root / "LICENSE").read_bytes())
        self.assertTrue((self.output / "go/vendor/golang.org/x/net/PATENTS").is_file())
        self.assertTrue(
            (self.output / "modules/modernc.org/sqlite@v1.64.0/LICENSE-3RD-PARTY.md").is_file()
        )
        self.assertTrue(
            (self.output / "modules/modernc.org/mathutil@v1.7.1/mersenne/LICENSE").is_file()
        )

    def test_rejects_changed_modules_and_replacements(self):
        self.listing.write_text(self.listing.read_text() + "new.example/module|v1.0.0|/missing\n")
        result = self.run_collector()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("linked modules changed", result.stderr)
        self.assertFalse(self.output.exists())

        listing = self.listing.read_text().splitlines()
        listing[0] = "REPLACED|" + listing[0]
        self.listing.write_text("\n".join(listing[:-1]) + "\n")
        result = self.run_collector()
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(self.output.exists())

    def test_rejects_unreviewed_toolchain_and_existing_output(self):
        self.env["FAKE_VERSION"] = "go1.27.5"
        result = self.run_collector()
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(self.output.exists())
        del self.env["FAKE_VERSION"]
        self.output.mkdir()
        marker = self.output / "keep"
        marker.write_text("keep")
        result = self.run_collector()
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(marker.read_text(), "keep")

    def test_missing_required_notice_fails(self):
        (self.root / "module cache/github.com/gorilla/websocket@v1.5.3/LICENSE").unlink()
        result = self.run_collector()
        self.assertNotEqual(result.returncode, 0)


if __name__ == "__main__":
    unittest.main()
