from __future__ import annotations

import codecs
import os
from pathlib import Path, PurePosixPath
import resource
import shutil
import subprocess
import zipfile
from xml.etree import ElementTree

from .errors import InvalidSource


TYPED_DOCUMENT_TYPES = {
    ".txt": "text/plain",
    ".md": "text/markdown",
    ".markdown": "text/markdown",
    ".rtf": "application/rtf",
    ".doc": "application/msword",
    ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    ".odt": "application/vnd.oasis.opendocument.text",
    ".fodt": "application/vnd.oasis.opendocument.text-flat-xml",
}

_CONTENT_TYPE_ALIASES = {
    "application/x-rtf": "application/rtf",
    "text/rtf": "application/rtf",
    "text/x-markdown": "text/markdown",
}
_OLE_HEADER = b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"
_MAX_ZIP_ENTRIES = 10_000
_MAX_UNCOMPRESSED_BYTES = 512 << 20
_MAX_CONTINUOUS_SOURCE_BYTES = 16 << 20


def is_typed_document(key: str) -> bool:
    return Path(key).suffix.lower() in TYPED_DOCUMENT_TYPES


def validate_typed_document(path: Path, object_key: str, content_type: str) -> None:
    extension = Path(object_key).suffix.lower()
    expected = TYPED_DOCUMENT_TYPES.get(extension)
    if expected is None:
        raise InvalidSource("unsupported typed document extension")
    normalized_type = _CONTENT_TYPE_ALIASES.get(content_type, content_type)
    allowed_types = {expected, "", "application/octet-stream"}
    if extension in (".md", ".markdown"):
        allowed_types.add("text/plain")
    if extension in (".docx", ".odt"):
        allowed_types.add("application/zip")
    if normalized_type not in allowed_types:
        raise InvalidSource("the stored content type does not match the typed document")

    if extension in (".txt", ".md", ".markdown", ".rtf") and path.stat().st_size > _MAX_CONTINUOUS_SOURCE_BYTES:
        raise InvalidSource("continuous documents must be 16 MiB or smaller")

    if extension in (".txt", ".md", ".markdown"):
        _validate_utf8_text(path)
    elif extension == ".rtf":
        with path.open("rb") as source:
            header = source.read(32)
        if not header.lstrip().startswith(b"{\\rtf"):
            raise InvalidSource("the source is not a readable RTF document")
    elif extension == ".doc":
        with path.open("rb") as source:
            header = source.read(8)
        if header != _OLE_HEADER:
            raise InvalidSource("the source is not a readable Word document")
    elif extension == ".docx":
        _validate_zip_document(path, "docx")
    elif extension == ".odt":
        _validate_zip_document(path, "odt")
    elif extension == ".fodt":
        _validate_flat_odf(path)


def _validate_utf8_text(path: Path) -> None:
    decoder = codecs.getincrementaldecoder("utf-8-sig")()
    try:
        with path.open("rb") as source:
            while chunk := source.read(1 << 20):
                if "\x00" in decoder.decode(chunk):
                    raise InvalidSource("the source is not a plain-text document")
            if "\x00" in decoder.decode(b"", final=True):
                raise InvalidSource("the source is not a plain-text document")
    except UnicodeDecodeError as error:
        raise InvalidSource("plain-text documents must use UTF-8") from error


def _validate_zip_document(path: Path, kind: str) -> None:
    try:
        with zipfile.ZipFile(path) as archive:
            entries = archive.infolist()
            if len(entries) > _MAX_ZIP_ENTRIES or sum(item.file_size for item in entries) > _MAX_UNCOMPRESSED_BYTES:
                raise InvalidSource("the document archive expands beyond the safe limit")
            names = {item.filename for item in entries}
            for item in entries:
                member = PurePosixPath(item.filename)
                if member.is_absolute() or ".." in member.parts or item.flag_bits & 0x1:
                    raise InvalidSource("the document archive contains an unsafe entry")
            if kind == "docx":
                if "[Content_Types].xml" not in names or "word/document.xml" not in names:
                    raise InvalidSource("the source is not a DOCX document")
                if "word/vbaProject.bin" in names:
                    raise InvalidSource("macro-enabled Word documents are not supported")
            else:
                if "mimetype" not in names or "content.xml" not in names:
                    raise InvalidSource("the source is not an OpenDocument text document")
                if archive.getinfo("mimetype").file_size > 256 or archive.read("mimetype").decode("ascii", "strict").strip() != TYPED_DOCUMENT_TYPES[".odt"]:
                    raise InvalidSource("the OpenDocument media type is invalid")
                if "META-INF/manifest.xml" in names:
                    manifest = archive.getinfo("META-INF/manifest.xml")
                    if manifest.file_size > 10 << 20:
                        raise InvalidSource("the OpenDocument manifest is too large")
                    if b"encryption-data" in archive.read(manifest):
                        raise InvalidSource("encrypted OpenDocument files are not supported")
    except InvalidSource:
        raise
    except (OSError, UnicodeError, zipfile.BadZipFile, KeyError) as error:
        raise InvalidSource(f"the source is not a readable {kind.upper()} document") from error


def _validate_flat_odf(path: Path) -> None:
    try:
        events = ElementTree.iterparse(path, events=("start",))
        _, root = next(events)
    except (OSError, ElementTree.ParseError) as error:
        raise InvalidSource("the source is not a readable flat OpenDocument document") from error
    if not root.tag.startswith("{urn:oasis:names:tc:opendocument:xmlns:office:1.0}"):
        raise InvalidSource("the flat OpenDocument namespace is invalid")


def convert_to_pdf(source: Path, destination: Path) -> Path:
    conversion_source = source
    if source.suffix.lower() in (".md", ".markdown"):
        destination.mkdir(parents=True, exist_ok=True)
        conversion_source = destination / "source.txt"
        shutil.copyfile(source, conversion_source)

    output = _run_conversion(conversion_source, destination, "pdf:writer_pdf_Export", ".pdf")
    normalized = destination / "normalized.pdf"
    if output != normalized:
        output.replace(normalized)
    return normalized


def convert_rtf_to_html(source: Path, destination: Path) -> str:
    if source.suffix.lower() != ".rtf":
        raise InvalidSource("only RTF documents can use rich-text conversion")
    output = _run_conversion(source, destination, "html:HTML", ".html")
    if output.stat().st_size > 64 << 20:
        raise InvalidSource("the rendered RTF exceeds the worker size limit")
    return output.read_text(encoding="utf-8")


def _run_conversion(source: Path, destination: Path, output_format: str, extension: str) -> Path:
    if shutil.which("soffice") is None:
        raise RuntimeError("LibreOffice is not installed in the worker")
    destination.mkdir(parents=True, exist_ok=True)
    profile = destination / "libreoffice-profile"
    profile.mkdir(mode=0o700, exist_ok=True)

    environment = {
        "HOME": str(profile),
        "LANG": "C.UTF-8",
        "LC_ALL": "C.UTF-8",
        "PATH": os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"),
        "SAL_USE_VCLPLUGIN": "svp",
        "TMPDIR": str(destination),
        "http_proxy": "http://127.0.0.1:9",
        "https_proxy": "http://127.0.0.1:9",
        "no_proxy": "",
    }
    command = [
        "soffice",
        "--headless",
        "--nologo",
        "--nodefault",
        "--nolockcheck",
        "--norestore",
        f"-env:UserInstallation={profile.resolve().as_uri()}",
        "--convert-to",
        output_format,
        "--outdir",
        str(destination),
        str(source),
    ]
    try:
        result = subprocess.run(
            command,
            check=False,
            capture_output=True,
            timeout=120,
            env=environment,
            preexec_fn=_conversion_limits,
        )
    except subprocess.TimeoutExpired as error:
        raise RuntimeError("typed document conversion timed out") from error
    output = destination / f"{source.stem}{extension}"
    if result.returncode != 0 or not output.is_file() or output.stat().st_size == 0:
        message = result.stderr.decode("utf-8", "replace").strip()[-500:]
        raise RuntimeError(f"LibreOffice could not convert the document{': ' + message if message else ''}")
    return output


def _conversion_limits() -> None:
    resource.setrlimit(resource.RLIMIT_CPU, (120, 120))
    resource.setrlimit(resource.RLIMIT_FSIZE, (512 << 20, 512 << 20))
    resource.setrlimit(resource.RLIMIT_NOFILE, (128, 128))
    # RLIMIT_NPROC counts every process/thread owned by the same host UID, not
    # just this conversion. In rootless containers it can prevent LibreOffice
    # from forking even when the worker has capacity. Bound the worker with the
    # container's pids_limit instead; keep CPU, output size, and fd limits here.
