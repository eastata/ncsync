"""Positive/negative offline gate fixtures; no Jekyll, browser, or network."""

import importlib.util
from pathlib import Path
import shutil
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("check_docs", Path(__file__).with_name("check_docs.py"))
docs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(docs)
ROOT = Path(__file__).resolve().parent.parent


class DocumentationFixtures(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.repo = Path(self.temp.name)
        self.site = self.repo / "site"
        self.site.mkdir()
        # Reuse the accepted theme, not a second copy of its colors or fonts.
        shutil.copytree(ROOT / "docs/assets", self.site / "assets")
        self.write("index.html", '<h1 id="start">Home</h1>')
        self.write("guide/index.html", '<h1 id="setup">Guide</h1>')

    def write(self, route, body, *, prefix="", redirect=None, canonical=None):
        path = self.site / route
        path.parent.mkdir(parents=True, exist_ok=True)
        url = "/" + route.removesuffix("index.html")
        expected = docs.PUBLIC_ORIGIN + prefix + url
        if redirect:
            expected = docs.urljoin(docs.PUBLIC_ORIGIN + "/", redirect)
            body += (f'<meta http-equiv="refresh" content="0; url={redirect}">'
                     f'<meta name="robots" content="noindex">'
                     f'<a href="{redirect}">Continue to the guide</a>')
        path.write_text(f'<link rel="canonical" href="{canonical or expected}">{body}')
        return path

    def test_root_and_subpath_redirects_have_local_targets_and_fallbacks(self):
        for prefix in ("", "/ncsync-test"):
            with self.subTest(prefix=prefix):
                self.write("index.html", '<h1 id="start">Home</h1>', prefix=prefix)
                self.write("guide/index.html", '<h1 id="setup">Guide</h1>', prefix=prefix)
                self.write("old/index.html", "", prefix=prefix,
                           redirect=prefix + "/guide/#setup")
                self.assertEqual(docs.check_pages(self.site, prefix), (3, 1))

    def test_redirect_rejects_missing_page_fragment_or_subpath(self):
        for target, prefix, reason in (
            ("/missing/", "", "missing local target"),
            ("/guide/#missing", "", "missing local fragment"),
            ("/guide/", "/ncsync-test", "escapes deployment subpath"),
        ):
            with self.subTest(target=target, prefix=prefix):
                self.write("index.html", "<h1>Home</h1>", prefix=prefix)
                self.write("guide/index.html", "<h1>Guide</h1>", prefix=prefix)
                self.write("old/index.html", "", prefix=prefix, redirect=target)
                with self.assertRaisesRegex(docs.DocumentationError, reason):
                    docs.check_pages(self.site, prefix)

    def test_redirect_requires_visible_link_and_noindex(self):
        for remove, reason in (
            ('<a href="/guide/">Continue to the guide</a>', "visible fallback"),
            ('<meta name="robots" content="noindex">', "noindex"),
        ):
            path = self.write("old/index.html", "", redirect="/guide/")
            path.write_text(path.read_text().replace(remove, ""))
            with self.subTest(remove=remove), self.assertRaisesRegex(docs.DocumentationError, reason):
                docs.check_pages(self.site)

    def test_external_https_redirect_does_not_fetch_the_target(self):
        self.write("old/index.html", "", redirect="https://github.com/eastata/ncsync")
        self.assertEqual(docs.check_pages(self.site), (3, 1))
        self.write("old/index.html", "", redirect="http://github.com/eastata/ncsync")
        with self.assertRaisesRegex(docs.DocumentationError, "requires HTTPS"):
            docs.check_pages(self.site)

    def test_canonical_does_not_duplicate_baseurl(self):
        self.write("index.html", "", prefix="/ncsync-test",
                   canonical=docs.PUBLIC_ORIGIN + "/ncsync-test/ncsync-test/")
        with self.assertRaisesRegex(docs.DocumentationError, "incorrect canonical"):
            docs.check_pages(self.site, "/ncsync-test")

    def test_unresolved_liquid_and_duplicate_ids_fail(self):
        for body, reason in (
            ("{{ unresolved }}", "unresolved Liquid"),
            ('<h1 id="same">One</h1><h2 id="same">Two</h2>', "duplicate HTML IDs"),
        ):
            self.write("index.html", body)
            with self.subTest(body=body), self.assertRaisesRegex(docs.DocumentationError, reason):
                docs.check_pages(self.site)

    def test_relative_local_fonts_work_at_root_and_subpath(self):
        self.assertEqual(docs.check_css_assets(self.site), 5)
        self.assertEqual(docs.check_css_assets(self.site, "/ncsync-test"), 5)

    def test_missing_or_invalid_font_fails(self):
        font = self.site / "assets/fonts/inter-latin-variable.woff2"
        font.write_bytes(b"not a WOFF2 file")
        with self.assertRaisesRegex(docs.DocumentationError, "invalid WOFF2"):
            docs.check_css_assets(self.site)
        font.unlink()
        with self.assertRaisesRegex(docs.DocumentationError, "missing local target"):
            docs.check_css_assets(self.site)

    def test_external_font_import_and_root_escape_fail(self):
        css = self.site / "assets/site.css"
        for value, reason in (
            ('a { background: url("https://example.com/font.woff2"); }', "expected local URL"),
            ('@import "https://example.com/font.css";', "unexpected CSS import"),
            ('a { background: url("../../outside"); }', "escapes site root"),
        ):
            css.write_text(value)
            with self.subTest(value=value), self.assertRaisesRegex(docs.DocumentationError, reason):
                docs.check_css_assets(self.site)

    def test_accepted_theme_and_semantic_contrasts_pass(self):
        self.assertEqual(docs.check_theme_assets(self.site), 47)

    def test_low_contrast_text_syntax_focus_and_callouts_fail(self):
        source = (self.site / "assets/site.css").read_text()
        for name in ("text", "text-muted", "link", "code-comment", "focus",
                     "brand", "warning-text", "info-text", "danger-text",
                     "warning-border", "info-border", "danger-border"):
            css = docs.re.sub(r"(--" + name + r":)\s*#[0-9a-fA-F]{6}", r"\1 #111111", source)
            with self.subTest(token=name), self.assertRaisesRegex(
                    docs.DocumentationError, "contrast " + name + "/"):
                docs.theme_contrasts(css)

    def test_light_override_missing_tokens_swap_or_license_fail(self):
        css = self.site / "assets/site.css"
        source = css.read_text()
        for changed, reason in (
            (source.replace("color-scheme: dark;", "color-scheme: light dark;"), "intentionally dark"),
            (source + "@media (prefers-color-scheme: light) {}", "intentionally dark"),
            (source.replace("--text-muted:", "--unused:"), "missing color token"),
            (source.replace("font-display: swap;", "font-display: block;"), "font-display: swap"),
        ):
            css.write_text(changed)
            with self.subTest(reason=reason), self.assertRaisesRegex(docs.DocumentationError, reason):
                docs.check_theme_assets(self.site)
        css.write_text(source)
        (self.site / "assets/fonts/Inter-OFL.txt").unlink()
        with self.assertRaisesRegex(docs.DocumentationError, "missing font notice"):
            docs.check_theme_assets(self.site)

    def test_readme_absolute_docs_and_github_links_resolve_locally(self):
        (self.repo / "openspec").mkdir()
        readme = self.repo / "README.md"
        readme.write_text(
            "[Guide](https://ncsync.eastata.com/guide/#setup)\n"
            "[Agents](https://github.com/eastata/ncsync/tree/main/openspec)\n"
            "[Releases](https://github.com/eastata/ncsync/releases)\n")
        for prefix in ("", "/ncsync-test"):
            self.assertEqual(docs.check_readme(readme, self.site, self.repo, prefix), 3)

    def test_readme_rejects_relative_missing_route_fragment_and_repo_target(self):
        readme = self.repo / "README.md"
        for url, reason in (
            ("docs/guide.md", "absolute HTTPS"),
            ("https://ncsync.eastata.com/missing/", "missing local target"),
            ("https://ncsync.eastata.com/guide/#missing", "missing local fragment"),
            ("https://github.com/eastata/ncsync/blob/main/missing.md", "missing GitHub"),
        ):
            readme.write_text(f"[Link]({url})")
            with self.subTest(url=url), self.assertRaisesRegex(docs.DocumentationError, reason):
                docs.check_readme(readme, self.site, self.repo)

    def test_non_public_artifact_is_rejected(self):
        (self.site / "wrangler.toml").write_text("not public")
        with self.assertRaisesRegex(docs.DocumentationError, "non-public artifact"):
            docs.check_site(self.site, self.repo)


if __name__ == "__main__":
    unittest.main()
