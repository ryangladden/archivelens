"""Safe, non-paginated viewing artifacts for text, Markdown, and RTF."""

from html import escape
from html.parser import HTMLParser
from pathlib import Path
import re

from markdown_it import MarkdownIt
import nh3
from PIL import Image, ImageDraw, ImageFont

from .artifacts import ArtifactFile, THUMBNAIL_SIZE
from .errors import InvalidSource


CONTINUOUS_EXTENSIONS = frozenset({".txt", ".md", ".markdown", ".rtf"})
_MAX_OUTPUT_BYTES = 64 << 20
_ALLOWED_TAGS = {"p", "br", "h1", "h2", "h3", "h4", "h5", "h6", "strong", "em", "b", "i", "u", "s", "del", "blockquote", "pre", "code", "ul", "ol", "li", "hr", "table", "thead", "tbody", "tr", "th", "td", "div", "span", "sup", "sub"}
_PARAGRAPH_TAGS = {"p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre"}
_LINE_TAGS = {"li", "tr", "br", "hr"}


def is_continuous_document(key: str) -> bool:
    return Path(key).suffix.lower() in CONTINUOUS_EXTENSIONS


class _VisibleText(HTMLParser):
    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.parts: list[str] = []
        self.in_pre = False

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        if tag == "pre":
            self.in_pre = True
        if tag in _PARAGRAPH_TAGS:
            self.parts.append("\n\n")
        elif tag in _LINE_TAGS:
            self.parts.append("\n")

    def handle_endtag(self, tag: str) -> None:
        if tag == "pre":
            self.in_pre = False
        if tag in _PARAGRAPH_TAGS:
            self.parts.append("\n\n")
        elif tag in _LINE_TAGS:
            self.parts.append("\n")

    def handle_data(self, data: str) -> None:
        self.parts.append(data if self.in_pre else re.sub(r"\s+", " ", data))


def _plain_text(html: str) -> str:
    parser = _VisibleText()
    parser.feed(html)
    lines = [line.strip() for line in "".join(parser.parts).splitlines()]
    return re.sub(r"\n{3,}", "\n\n", "\n".join(lines)).strip()


def _thumbnail(text: str, destination: Path) -> None:
    image = Image.new("RGB", THUMBNAIL_SIZE, "#f8f5ed")
    draw = ImageDraw.Draw(image)
    draw.rounded_rectangle((46, 22, 554, 348), radius=12, fill="white", outline="#d8d4c9", width=2)
    font = ImageFont.load_default(size=22)
    y = 52
    for paragraph in text.split("\n", 12)[:12]:
        for line in re.findall(r".{1,48}(?:\s|$)|.{1,48}", paragraph[:120])[:2]:
            if y > 310:
                break
            draw.text((70, y), line.strip(), fill="#283d34", font=font)
            y += 30
        if y > 310:
            break
        y += 12
    image.save(destination, "WEBP", quality=82, method=6)


def generate_continuous_artifacts(source: Path, source_key: str, destination: Path, rtf_html: str | None = None) -> list[ArtifactFile]:
    extension = Path(source_key).suffix.lower()
    if extension not in CONTINUOUS_EXTENSIONS:
        raise InvalidSource("unsupported continuous document")
    if extension == ".rtf":
        if rtf_html is None:
            raise InvalidSource("RTF rendering is unavailable")
        raw_html = rtf_html
    else:
        text = source.read_text(encoding="utf-8-sig")
        if extension in (".md", ".markdown"):
            raw_html = MarkdownIt("commonmark", {"html": False, "linkify": False}).render(text)
        else:
            raw_html = f"<pre>{escape(text)}</pre>"
    # No attributes means no event handlers, URLs, inline styling, or embedded media.
    safe_html = nh3.clean(raw_html, tags=_ALLOWED_TAGS, attributes={}, strip_comments=True)
    plain_text = text.strip() if extension == ".txt" else _plain_text(safe_html)
    if not plain_text.strip():
        raise InvalidSource("the document does not contain visible text")
    if len(safe_html.encode("utf-8")) > _MAX_OUTPUT_BYTES or len(plain_text.encode("utf-8")) > _MAX_OUTPUT_BYTES:
        raise InvalidSource("the rendered document exceeds the worker size limit")
    destination.mkdir(parents=True, exist_ok=True)
    html_path = destination / "continuous.html"
    text_path = destination / "extracted-text.txt"
    thumbnail_path = destination / "thumbnail.webp"
    html_path.write_text(safe_html, encoding="utf-8")
    text_path.write_text(plain_text, encoding="utf-8")
    _thumbnail(plain_text, thumbnail_path)
    return [
        ArtifactFile("thumbnail", thumbnail_path, "image/webp"),
        ArtifactFile("continuous_html", html_path, "text/html"),
        ArtifactFile("extracted_text", text_path, "text/plain"),
    ]
