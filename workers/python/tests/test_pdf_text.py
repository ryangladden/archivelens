import unittest

from archive_worker.pdf_text import _page_lines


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


if __name__ == "__main__":
    unittest.main()
