from benchmarks.ocr_correction_benchmark import _verified_metrics


def test_benchmark_does_not_score_unverified_excerpts_as_ground_truth():
    cases = [{"id": "historical", "verified": False}]
    assert _verified_metrics(cases, {"historical": [{"line_index": 0, "offset": 1,
        "original": "rnission", "replacement": "mission"}]}) == {
            "precision": None, "recall": None, "false_positive_rate": None,
        }


def test_benchmark_scores_only_verified_labels_and_complete_negative_opportunities():
    cases = [{
        "id": "verified",
        "verified": True,
        "verified_corrections": [{"line_index": 0, "offset": 2,
                                   "original": "rnission", "replacement": "mission"}],
        "verified_negative_opportunities": [{"line_index": 0, "offset": 30, "length": 4}],
        "negative_opportunities_complete": True,
    }]
    predictions = {"verified": [
        {"line_index": 0, "offset": 2, "original": "rnission", "replacement": "mission"},
        {"line_index": 0, "offset": 30, "original": "word", "replacement": "ward"},
    ]}
    assert _verified_metrics(cases, predictions) == {
        "precision": 0.5, "recall": 1.0, "false_positive_rate": 1.0,
    }


def test_benchmark_leaves_false_positive_rate_unscored_without_complete_negatives():
    cases = [{"id": "verified", "verified": True, "verified_corrections": []}]
    assert _verified_metrics(cases, {"verified": []}) == {
        "precision": None, "recall": None, "false_positive_rate": None,
    }
