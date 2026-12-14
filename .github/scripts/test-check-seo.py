import unittest
from unittest.mock import patch
from check_seo import check_page, fetch

URL = "https://example.test/"
HTML = f"""<html lang="vi"><head><title>Title</title>
<meta name="description" content="Summary"></head><link rel="alternate" hreflang="vi">
<link rel="canonical" href="{URL}"><script src="/main.js"></script><h1>Title</h1>"""


class CheckSEO(unittest.TestCase):
    def test_page(self):
        check_page(HTML, [], URL, "vi", ["/main.js"], "Title", "Summary")
        for html, headers in [
            (HTML, ["all", "Googlebot: NoIndex, nofollow"]),
            (HTML + "<meta content='none' name='ROBOTS'>", []),
            (HTML + "<meta name=googlebot content=noindex>", []),
            (HTML.replace('lang="vi"', 'lang="en"', 1), []),
            (HTML.replace("canonical", "other"), []),
            (HTML.replace("main.js", "old.js"), []),
            (HTML.replace("h1", "p"), []),
        ]:
            with self.subTest(html=html, headers=headers), self.assertRaises(ValueError):
                check_page(html, headers, URL, "vi", ["/main.js"], "Title", "Summary")

    @patch("check_seo.urlopen")
    def test_reject_old_server_and_error_status(self, request):
        response = request.return_value.__enter__.return_value
        response.url = URL
        for status, version in [(200, "old"), (200, None), (404, "new")]:
            response.status = status
            response.headers.get.return_value = version
            with self.assertRaises(ValueError):
                fetch(URL, "new")


if __name__ == "__main__":
    unittest.main()
