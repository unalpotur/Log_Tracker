"""Check relative paths and section links in the packaged guides, offline."""
from pathlib import Path
import re
from urllib.parse import unquote, urlsplit


def anchors(path):
    for title in re.findall(r"^#{1,6} (.+)$", path.read_text(), flags=re.MULTILINE):
        yield re.sub(r"[^\w -]", "", title.strip().lower()).replace(" ", "-")


def main():
    root = Path(__file__).resolve().parent.parent
    docs = [root / "README.md", root / "PLAN.md", *sorted((root / "docs").glob("*.md"))]
    failures = []
    count = 0
    for page in docs:
        for link in re.findall(r"\]\(([^)]+)\)", page.read_text()):
            url = urlsplit(link)
            if url.scheme or url.netloc:
                continue
            path = (page.parent / unquote(url.path)).resolve() if url.path else page
            count += 1
            if (not path.is_relative_to(root) or not path.is_file()
                    or (url.fragment and unquote(url.fragment) not in anchors(path))):
                failures.append(f"{page.name} -> {link}")
    if failures:
        raise SystemExit("\n".join(failures))
    print(f"{count} documentation links OK")


if __name__ == "__main__":
    main()
