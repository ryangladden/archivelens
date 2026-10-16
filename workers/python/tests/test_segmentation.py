import unittest

from archive_worker.models import TextSpan
from archive_worker.segmentation import segment_spans


class SegmentationTests(unittest.TestCase):
    def test_preserves_complete_spans_and_overlap(self) -> None:
        spans = [TextSpan(id=str(index), ordinal=index, content=(f"line {index} " * 35).strip()) for index in range(12)]
        # Each fixture span is about 91 estimated tokens. A 200-token target
        # therefore fits two spans and makes a whole-span overlap possible.
        segments = segment_spans(spans, target=200, overlap=60)

        self.assertGreater(len(segments), 1)
        self.assertEqual([segment.ordinal for segment in segments], list(range(len(segments))))
        self.assertEqual(segments[0].first_span_id, "0")
        self.assertEqual(segments[-1].last_span_id, "11")
        previous_last = -1
        for segment in segments:
            first = int(segment.first_span_id)
            last = int(segment.last_span_id)
            self.assertLessEqual(first, last)
            self.assertIn(spans[first].content, segment.content)
            if previous_last >= 0:
                self.assertLessEqual(first, previous_last)
                self.assertGreater(first, 0)
            previous_last = last

    def test_large_single_span_always_progresses(self) -> None:
        spans = [TextSpan(id=str(index), ordinal=index, content="word " * 1000) for index in range(3)]
        segments = segment_spans(spans, target=10, overlap=5)
        self.assertEqual([(item.first_span_id, item.last_span_id) for item in segments], [("0", "0"), ("1", "1"), ("2", "2")])


if __name__ == "__main__":
    unittest.main()
