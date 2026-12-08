#!/usr/bin/env python3
"""Offline artifact checks not covered by HTML Proofer (no browser claims)."""

import argparse
from html.parser import HTMLParser
from pathlib import Path
import re
from urllib.parse import unquote, urljoin, urlsplit


PUBLIC_ORIGIN = "https://ncsync.eastata.com"


class DocumentationError(ValueError):
    pass


def require(condition, message):
    if not condition:
        raise DocumentationError(message)


class Page(HTMLParser):
    def __init__(self, text):
        super().__init__()
        self.ids = set()
        self.duplicates = set()
        self.links = []
        self.canonicals = []
        self.redirects = []
        self.noindex = False
        self.feed(text)

    def handle_starttag(self, tag, attributes):
        attrs = dict(attributes)
        if "id" in attrs:
            if attrs["id"] in self.ids:
                self.duplicates.add(attrs["id"])
            self.ids.add(attrs["id"])
        if tag == "a" and "href" in attrs:
            self.links.append(attrs["href"])
        if tag == "link" and attrs.get("rel") == "canonical":
            self.canonicals.append(attrs.get("href"))
        if tag == "meta":
            if attrs.get("name") == "robots":
                self.noindex = "noindex" in attrs.get("content", "").split(",")
            if attrs.get("http-equiv", "").lower() == "refresh":
                match = re.fullmatch(r"0;\s*url=(.+)", attrs.get("content", ""), re.I)
                require(match is not None, "redirect must have a zero-delay URL")
                self.redirects.append(match[1])


def local_target(url, owner, root, prefix=""):
    """Resolve a rendered URL inside an isolated root/subpath site."""
    parsed = urlsplit(url)
    require(not parsed.scheme and not parsed.netloc, f"expected local URL: {url}")
    path = unquote(parsed.path)
    if not path:
        target = owner
    elif path.startswith("/"):
        require(not prefix or path.startswith(prefix + "/"),
                f"URL escapes deployment subpath: {url}")
        target = root / path[len(prefix):].lstrip("/")
    else:
        target = owner.parent / path
    target = target.resolve()
    require(target.is_relative_to(root.resolve()), f"URL escapes site root: {url}")
    if target.is_dir():
        target /= "index.html"
    require(target.is_file(), f"missing local target: {url}")
    if parsed.fragment:
        require(target.suffix == ".html" and
                unquote(parsed.fragment) in Page(target.read_text()).ids,
                f"missing local fragment: {url}")
    return target


def check_pages(root, prefix=""):
    count = redirects = 0
    for path in root.rglob("*.html"):
        text = path.read_text()
        require(not re.search(r"\{\{.*?\}\}|\{%.*?%\}", text, re.S),
                f"unresolved Liquid: {path}")
        page = Page(text)
        require(not page.duplicates, f"duplicate HTML IDs: {path}")
        require(len(page.canonicals) == 1, f"expected one canonical URL: {path}")
        require(len(page.redirects) <= 1, f"multiple redirect targets: {path}")
        if page.redirects:
            destination = page.redirects[0]
            external = urlsplit(destination)
            if external.scheme or external.netloc:
                require(external.scheme == "https" and bool(external.netloc),
                        f"redirect requires HTTPS: {destination}")
            else:
                local_target(destination, path, root, prefix)
            require(destination in page.links, f"redirect lacks visible fallback link: {path}")
            require(page.noindex, f"retired page must be noindex: {path}")
            expected = urljoin(PUBLIC_ORIGIN + "/", destination)
            redirects += 1
        else:
            route = "/" + path.relative_to(root).as_posix()
            if route.endswith("/index.html"):
                route = route[:-len("index.html")]
            expected = PUBLIC_ORIGIN + prefix + route
        require(page.canonicals[0] == expected,
                f"incorrect canonical URL: {path}: {page.canonicals[0]} != {expected}")
        count += 1
    require(count > 0, "no generated HTML pages")
    return count, redirects


def check_css_assets(root, prefix=""):
    count = 0
    for path in root.rglob("*.css"):
        css = path.read_text()
        require("@import" not in css, f"unexpected CSS import: {path}")
        for match in re.finditer(r"url\(\s*(['\"]?)(.*?)\1\s*\)", css):
            url = match[2]
            target = local_target(url, path, root, prefix)
            if target.suffix == ".woff2":
                require(target.read_bytes().startswith(b"wOF2"), f"invalid WOFF2 font: {target}")
            count += 1
    return count


def theme_contrasts(css):
    root = re.search(r":root\s*\{([^}]+)\}", css)
    require(root is not None, "missing root theme tokens")
    require(re.search(r"\bcolor-scheme:\s*dark\s*;", root[1]) is not None and
            "prefers-color-scheme" not in css, "site must remain intentionally dark")
    tokens = dict(re.findall(r"--([\w-]+):\s*(#[0-9a-fA-F]{6})\b", root[1]))

    def luminance(color):
        channels = [int(color[i:i + 2], 16) / 255 for i in (1, 3, 5)]
        linear = [v / 12.92 if v <= .04045 else ((v + .055) / 1.055) ** 2.4
                  for v in channels]
        return sum(a * b for a, b in zip(linear, [.2126, .7152, .0722]))

    pairs = [(fg, bg, 4.5) for fg in ("text", "text-muted", "link", "link-hover")
             for bg in ("page-bg", "header-bg", "surface", "surface-muted", "surface-soft")]
    pairs += [("brand-hover", bg, 4.5) for bg in ("nav-active", "nav-hover")]
    for kind in ("warning", "info", "danger"):
        pairs += [(kind + "-text", kind + "-bg", 4.5),
                  (kind + "-border", kind + "-bg", 3)]
    pairs += [(fg, "code-bg", 4.5) for fg in (
        "code-text", "code-comment", "code-string", "code-keyword",
        "code-function", "code-number", "code-punctuation")]
    pairs += [("focus", bg, 3) for bg in (
        "page-bg", "header-bg", "surface", "surface-muted", "surface-soft",
        "nav-active", "nav-hover", "code-bg", "warning-bg", "info-bg", "danger-bg")]
    pairs += [("brand", "nav-active", 3)]
    results = []
    for foreground, background, minimum in pairs:
        require(foreground in tokens and background in tokens,
                f"missing color token: {foreground}/{background}")
        a, b = sorted((luminance(tokens[foreground]), luminance(tokens[background])))
        ratio = (b + .05) / (a + .05)
        require(ratio >= minimum,
                f"contrast {foreground}/{background}: {ratio:.2f}:1 < {minimum}:1")
        results.append((foreground, background, ratio))
    return results


def check_theme_assets(root):
    css = (root / "assets/site.css").read_text()
    results = theme_contrasts(css)
    faces = re.findall(r"@font-face\s*\{([^}]+)\}", css)
    require(faces and all(re.search(r"font-display:\s*swap\s*;", face) for face in faces),
            "local font faces require font-display: swap")
    for notice in ("Inter-OFL.txt", "IBMPlexMono-OFL.txt", "SOURCES.txt"):
        require((root / "assets/fonts" / notice).is_file(), f"missing font notice: {notice}")
    return len(results)


def check_readme(readme, root, repo, prefix=""):
    links = re.findall(r"!?\[[^\]]*\]\(([^)]+)\)", readme.read_text())
    require(links, "README has no documentation links")
    for url in links:
        parsed = urlsplit(url)
        require(parsed.scheme == "https" and bool(parsed.netloc),
                f"README requires absolute HTTPS links for GHCR: {url}")
        if parsed.netloc == urlsplit(PUBLIC_ORIGIN).netloc:
            local_target(prefix + (parsed.path or "/") +
                         ("#" + parsed.fragment if parsed.fragment else ""),
                         root / "index.html", root, prefix)
        elif parsed.netloc == "github.com":
            match = re.match(r"^/eastata/ncsync/(?:blob|tree)/(?:main|dev)/(.+)$", parsed.path)
            if match:
                target = (repo / unquote(match[1])).resolve()
                require(target.is_relative_to(repo.resolve()) and target.exists(),
                        f"missing GitHub repository target: {url}")
    return len(links)


def check_site(root, repo, prefix=""):
    for private in ("wrangler.toml", "Gemfile", "Gemfile.lock", "AGENTS.md",
                    "openspec", ".opencode", ".git"):
        require(not (root / private).exists(), f"non-public artifact in site: {private}")
    pages, redirects = check_pages(root, prefix)
    assets = check_css_assets(root, prefix)
    contrasts = check_theme_assets(root)
    links = check_readme(repo / "README.md", root, repo, prefix)
    return (f"{pages} pages, {redirects} redirects, {assets} CSS assets, "
            f"{contrasts} contrast pairs, {links} README links")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("site", type=Path)
    parser.add_argument("--repo", type=Path, required=True)
    parser.add_argument("--baseurl", default="")
    args = parser.parse_args()
    try:
        result = check_site(args.site.resolve(), args.repo.resolve(), args.baseurl)
    except (DocumentationError, OSError) as error:
        parser.exit(1, f"documentation check failed: {error}\n")
    print(f"Offline documentation contracts passed ({args.baseurl or 'root'}): {result}")


if __name__ == "__main__":
    main()
