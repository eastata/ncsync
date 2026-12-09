import importlib.util
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).with_name("workflow_paths.py")
SPEC = importlib.util.spec_from_file_location("workflow_paths", MODULE_PATH)
workflow_paths = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(workflow_paths)


def posix_home(kind, username="fixture-user"):
    return "/" + "/".join((kind, username))


def windows_home(username="fixture-user"):
    return "\\".join(("Q:", "Users", username))


class WorkflowPathsTests(unittest.TestCase):
    def test_physical_checkout_and_symlink_alias_are_both_portable(self):
        with tempfile.TemporaryDirectory(prefix="checkout alias ") as directory:
            root = Path(directory) / "physical"
            root.mkdir()
            alias = Path(directory) / "alias"
            alias.symlink_to(root, target_is_directory=True)
            physical = str(root.resolve()) + "/file"
            home = posix_home("safe", "fixture-home")
            self.assertTrue(workflow_paths.contains_private_path(physical, str(alias), home))
            self.assertEqual(workflow_paths.normalize_paths(physical, str(alias), home), "./file")

    def test_checkout_and_personal_home_normalize_with_spaces(self):
        with tempfile.TemporaryDirectory(prefix="checkout with spaces ") as directory:
            root = Path(directory) / "work tree"
            root.mkdir()
            home = Path(directory) / "private home"
            home.mkdir()
            text = f'checkout="{root}/file.txt" home="{home}/notes.txt"'

            self.assertTrue(workflow_paths.contains_private_path(text, str(root), str(home)))
            self.assertEqual(
                workflow_paths.normalize_paths(text, str(root), str(home)),
                'checkout="./file.txt" home="<HOME>/notes.txt"',
            )
            self.assertFalse(
                workflow_paths.contains_private_path(
                    workflow_paths.normalize_paths(text, str(root), str(home)),
                    str(root),
                    str(home),
                )
            )

    def test_checkout_bind_mount_normalizes_with_spaces(self):
        with tempfile.TemporaryDirectory(prefix="checkout with spaces ") as directory:
            root = Path(directory) / "work tree"
            root.mkdir()
            text = f"docker run -v {root}:/workspace:ro"

            self.assertTrue(
                workflow_paths.contains_private_path(
                    text, str(root), posix_home("home", "fixture-user")
                )
            )
            self.assertEqual(
                workflow_paths.normalize_paths(
                    text, str(root), posix_home("home", "fixture-user")
                ),
                "docker run -v .:/workspace:ro",
            )
            escaped = str(root).replace(" ", "\\ ") + "/file"
            self.assertEqual(
                workflow_paths.normalize_paths(escaped, str(root), posix_home("home")),
                "./file",
            )

    def test_detects_common_macos_linux_and_windows_homes(self):
        root = str(Path.cwd())
        examples = (
            (posix_home("Users"), posix_home("Users") + "/Documents/file"),
            (posix_home("home"), posix_home("home") + "/Documents/file"),
            (windows_home(), windows_home() + "\\Documents\\file"),
        )
        for home, private_path in examples:
            with self.subTest(private_path="constructed fixture"):
                self.assertTrue(
                    workflow_paths.contains_private_path(
                        private_path, root, posix_home("safe", "fixture-home")
                    )
                )
                self.assertEqual(
                    workflow_paths.normalize_paths(
                        private_path, root, posix_home("safe", "fixture-home")
                    ),
                    "<HOME>" + private_path[len(home):],
                )

    def test_preserves_placeholders_relative_and_container_paths(self):
        with tempfile.TemporaryDirectory(prefix="checkout with spaces ") as directory:
            root = str(Path(directory) / "repo")
            home = posix_home("home", "fixture-user")
            text = '$PWD ./relative ${WORKSPACE} /workspace/app /var/lib/container'
            self.assertFalse(workflow_paths.contains_private_path(text, root, home))
            self.assertEqual(workflow_paths.normalize_paths(text, root, home), text)

    def test_normalizes_json_escaped_windows_home(self):
        text = json.dumps({"path": windows_home() + "\\Documents\\file"})
        root = str(Path.cwd())
        home = posix_home("safe", "fixture-home")
        self.assertTrue(workflow_paths.contains_private_path(text, root, home))
        sanitized = workflow_paths.normalize_paths(text, root, home)
        self.assertEqual(json.loads(sanitized)["path"], "<HOME>\\Documents\\file")
        self.assertFalse(workflow_paths.contains_private_path(sanitized, root, home))

    def test_invalid_arguments_fail_closed(self):
        self.assertTrue(
            workflow_paths.contains_private_path(
                None, "/repo", posix_home("home", "fixture-user")
            )
        )
        with self.assertRaises(ValueError):
            workflow_paths.normalize_paths(
                "text", "relative/repo", posix_home("home", "fixture-user")
            )

    def test_cli_reports_only_current_nonignored_relative_filenames(self):
        with tempfile.TemporaryDirectory(prefix="isolated workflow tree ") as directory:
            root = Path(directory)
            (root / ".gitignore").write_text(
                ".idea/\nscripts/tracked_evidence.py\n", encoding="utf-8"
            )
            current = root / "openspec/changes/current"
            archive = root / "openspec/changes/archive"
            ide = root / ".idea"
            scripts = root / "scripts"
            current.mkdir(parents=True)
            archive.mkdir(parents=True)
            ide.mkdir()
            scripts.mkdir()
            personal = windows_home() + "\\Documents\\fixture.txt"
            (current / "evidence.md").write_text("evidence " + personal, encoding="utf-8")
            (current / "clean.md").write_text("portable evidence", encoding="utf-8")
            (current / "windows.json").write_text(json.dumps({"path": personal}), encoding="utf-8")
            (archive / "historic.md").write_text("old " + personal, encoding="utf-8")
            (ide / "workspace.xml").write_text("local " + personal, encoding="utf-8")
            tracked = scripts / "tracked_evidence.py"
            tracked.write_text("tracked evidence " + personal, encoding="utf-8")
            (scripts / "workflow_source.py").write_text(personal, encoding="utf-8")
            (root / "opencode.json").write_text(json.dumps({"example": personal}), encoding="utf-8")

            subprocess.run(["git", "init", "-q", str(root)], check=True)
            subprocess.run(
                ["git", "-C", str(root), "add", ".gitignore", "openspec", "scripts"],
                check=True,
            )
            subprocess.run(
                ["git", "-C", str(root), "add", "-f", str(tracked)],
                check=True,
            )

            git_paths = workflow_paths._git_paths(root)
            self.assertIn("scripts/tracked_evidence.py", git_paths)
            self.assertNotIn(".idea/workspace.xml", git_paths)

            result = subprocess.run(
                [sys.executable, str(MODULE_PATH)],
                cwd=root,
                text=True,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                check=False,
            )

            self.assertEqual(result.returncode, 1, result.stderr)
            self.assertEqual(
                result.stdout.splitlines(),
                [
                    json.dumps("opencode.json"),
                    json.dumps("openspec/changes/current/evidence.md"),
                    json.dumps("openspec/changes/current/windows.json"),
                    json.dumps("scripts/tracked_evidence.py"),
                    json.dumps("scripts/workflow_source.py"),
                ],
            )
            self.assertNotIn(personal, result.stdout)
            self.assertNotIn("archive", result.stdout)
            self.assertNotIn(".idea/workspace.xml", result.stdout)


if __name__ == "__main__":
    unittest.main()
