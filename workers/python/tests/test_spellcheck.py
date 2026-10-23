import subprocess
import unittest
from unittest.mock import patch

from archive_worker.config import environment_bool
from archive_worker.spellcheck import SpellingCandidate, spelling_candidates


class SpellcheckTests(unittest.TestCase):
    def test_feature_flags_default_on_and_reject_invalid_values(self) -> None:
        with patch.dict('os.environ', {}, clear=True):
            self.assertTrue(environment_bool('SPELLCHECK_TRANSCRIPTION_SUGGESTIONS'))
            self.assertTrue(environment_bool('LLM_TRANSCRIPTION_SUGGESTIONS'))
        with patch.dict('os.environ', {'SPELLCHECK_TRANSCRIPTION_SUGGESTIONS': 'false', 'LLM_TRANSCRIPTION_SUGGESTIONS': '0'}):
            self.assertFalse(environment_bool('SPELLCHECK_TRANSCRIPTION_SUGGESTIONS'))
            self.assertFalse(environment_bool('LLM_TRANSCRIPTION_SUGGESTIONS'))
        with patch.dict('os.environ', {'SPELLCHECK_TRANSCRIPTION_SUGGESTIONS': 'maybe'}):
            with self.assertRaisesRegex(ValueError, 'SPELLCHECK_TRANSCRIPTION_SUGGESTIONS'):
                environment_bool('SPELLCHECK_TRANSCRIPTION_SUGGESTIONS')

    def test_candidates_are_bounded_and_do_not_modify_source_text(self) -> None:
        source = "Dear Ada, the litle ship sailed past Sm1th."
        result = subprocess.CompletedProcess([], 0, "@(#) Hunspell\n& litle 5 0: little, litle, Little, littel, littler\n*\n*\n*\n",  "")
        with patch("archive_worker.spellcheck.subprocess.run", return_value=result) as run:
            candidates = spelling_candidates(source)
        self.assertEqual(candidates, [SpellingCandidate(14, "litle", ("little", "littel", "littler"))])
        self.assertEqual(source, "Dear Ada, the litle ship sailed past Sm1th.")
        self.assertEqual(run.call_args.args[0], ["hunspell", "-a", "-d", "en_US"])
        self.assertNotIn("Ada", run.call_args.kwargs["input"])
        self.assertNotIn("Sm1th", run.call_args.kwargs["input"])

    def test_empty_and_uppercase_words_do_not_call_hunspell(self) -> None:
        with patch("archive_worker.spellcheck.subprocess.run") as run:
            self.assertEqual(spelling_candidates("ADA 123 😀"), [])
            run.assert_not_called()

    def test_missing_hunspell_and_malformed_output_fail_safely(self) -> None:
        with patch("archive_worker.spellcheck.subprocess.run", side_effect=FileNotFoundError("private path")):
            with self.assertRaisesRegex(RuntimeError, "Spellcheck is unavailable"):
                spelling_candidates("litle")
        with patch("archive_worker.spellcheck.subprocess.run", return_value=subprocess.CompletedProcess([], 0, "broken", "")):
            with self.assertRaisesRegex(RuntimeError, "unexpected response"):
                spelling_candidates("litle")


if __name__ == "__main__":
    unittest.main()
