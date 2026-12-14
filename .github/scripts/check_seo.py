import re
import sys
from html.parser import HTMLParser
from pathlib import Path
from urllib.request import urlopen
from xml.etree import ElementTree


class Page(HTMLParser):
    def __init__(self, html):
        super().__init__()
        self.tags = []
        self.title = ""
        self.in_title = False
        self.feed(html)
        self.close()

    def handle_starttag(self, tag, attrs):
        self.tags.append((tag, dict(attrs)))
        self.in_title = tag == "title"

    def handle_endtag(self, tag):
        if tag == "title":
            self.in_title = False

    def handle_data(self, data):
        if self.in_title:
            self.title += data

    def values(self, tag, key, **filters):
        return [a.get(key, "") for t, a in self.tags
                if t == tag and all(a.get(k) == v for k, v in filters.items())]


def fetch(url, deploy):
    with urlopen(url, timeout=15) as response:
        if response.status != 200 or response.url != url:
            raise ValueError(f"Unexpected response for {url}")
        if response.headers.get("X-TinyR-Deploy") != deploy:
            raise ValueError(f"Waiting for deployment at {url}")
        return response.read().decode(), response.headers.get_all("X-Robots-Tag", [])


def check_page(html, headers, url, lang, assets, title, description):
    page = Page(html)
    has_h1 = any(tag == "h1" for tag, _ in page.tags)
    directives = headers + [a.get("content", "") for t, a in page.tags
                            if t == "meta" and a.get("name", "").lower() in ("robots", "googlebot")]
    if any(re.search(r"\b(noindex|none)\b", rule, re.I) for rule in directives):
        raise ValueError(f"Indexing disabled on {url}")
    if (page.values("html", "lang") != [lang] or not has_h1
            or page.title != title
            or page.values("meta", "content", name="description") != [description]
            or page.values("link", "href", rel="canonical") != [url]
            or not assets or not set(assets).issubset(page.values("script", "src"))):
        raise ValueError(f"Wrong language, heading, canonical or assets on {url}")


def check(base, dist, deploy):
    robots, _ = fetch(base + "/robots.txt", deploy)
    if f"Sitemap: {base}/sitemap.xml" not in robots.splitlines():
        raise ValueError("Missing sitemap directive")
    sitemap, _ = fetch(base + "/sitemap.xml", deploy)
    urls = [e.text for e in ElementTree.fromstring(sitemap).findall("{*}url/{*}loc")]
    if sorted(urls) != [base + "/", base + "/?lang=en"]:
        raise ValueError("Unexpected sitemap URLs")
    for lang, url in zip(("vi", "en"), sorted(urls)):
        html, headers = fetch(url, deploy)
        built = Page((Path(dist) / f"home-{lang}.html").read_text())
        check_page(html, headers, url, lang, built.values("script", "src", type="module"),
                   built.title, built.values("meta", "content", name="description")[0])


if __name__ == "__main__":
    try:
        check(*sys.argv[1:])
    except (OSError, ValueError, ElementTree.ParseError) as error:
        sys.exit(str(error))
