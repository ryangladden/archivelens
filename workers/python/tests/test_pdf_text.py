import unittest

from archive_worker.pdf_text import _append_visual_line, _page_lines, decode_pdfium_spans
from archive_worker.errors import InvalidSource


class _TextPage:
    text = "First line\r\nSecond line"

    def count_chars(self):
        return len(self.text)

    def get_text_range(self, index, count):
        return self.text[index:index + count]

    def get_charbox(self, index):
        character = self.text[index]
        if character in "\r\n":
            raise ValueError("line break")
        line = 0 if index < self.text.index("\r") else 1
        column = index if line == 0 else index - self.text.index("S")
        return (float(column * 5), float(90 - line * 12), float(column * 5 + 4), float(100 - line * 12))


class _PositionConverter:
    def to_bitmap(self, x, y):
        return round(x * 2), round((120 - y) * 2)


class PDFTextTests(unittest.TestCase):
    def test_page_text_is_split_into_lines_with_tight_geometry(self) -> None:
        lines = _page_lines(_TextPage(), _PositionConverter())
        self.assertEqual([line[0] for line in lines], ["First line", "Second line"])
        self.assertEqual(lines[0][1][0], [0.0, 40.0])

    def test_pdfium_artifact_rejects_empty_or_noncontiguous_spans(self) -> None:
        for text in ('{"format":"archive-pdfium-spans-v1","spans":[]}',
                     '{"format":"archive-pdfium-spans-v1","spans":[{"ordinal":2,"original_transcription":"Bad","page_number":1}]}',
                     '{"format":"archive-pdfium-spans-v1","spans":'):
            with self.assertRaises(InvalidSource):
                decode_pdfium_spans(text)

    def test_pdfium_fragment_lines_join_punctuation_and_superscript_ordinals(self) -> None:
        lines = []
        geometry = [[0.0, 0.0], [1.0, 0.0], [1.0, 1.0], [0.0, 1.0]]
        _append_visual_line(lines, "I was born in Grover", geometry)
        _append_visual_line(lines, ",", geometry)
        _append_visual_line(lines, "Wyoming to Charles", geometry)
        _append_visual_line(lines, "6", geometry)
        _append_visual_line(lines, "th day of March", geometry)
        _append_visual_line(lines, "after dark. I thought ‘Oh, if he would only come,", geometry)
        _append_visual_line(lines, "’", geometry)
        _append_visual_line(lines, "When he came he immediately blessed me.", geometry)
        self.assertEqual([line[0] for line in lines], [
            "I was born in Grover,", "Wyoming to Charles", "6th day of March",
            "after dark. I thought ‘Oh, if he would only come,’",
            "When he came he immediately blessed me."
        ])


if __name__ == "__main__":
    unittest.main()
