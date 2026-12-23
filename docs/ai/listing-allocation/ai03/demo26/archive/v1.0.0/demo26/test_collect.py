import json
from pathlib import Path
import tempfile
import unittest

from collect import go_result, verbose_result


class CollectorTests(unittest.TestCase):
    def test_unfinished_and_nested_failure_are_not_a_pass(self):
        events = [
            {"Action": "run", "Package": "pkg", "Test": "TestA"},
            {"Action": "run", "Package": "pkg", "Test": "TestA/sub"},
            {"Action": "fail", "Package": "pkg", "Test": "TestA/sub"},
            {"Action": "fail", "Package": "pkg", "Test": "TestA"},
            {"Action": "run", "Package": "pkg", "Test": "TestStillRunning"},
            {"Action": "skip", "Package": "pkg", "Test": "TestOptional"},
        ]
        with tempfile.TemporaryDirectory() as directory:
            p = Path(directory) / "log.jsonl"
            p.write_text("\n".join(map(json.dumps, events)) + '\n{"Action":', encoding="utf-8")
            result = go_result(p)
        self.assertEqual(result["counts_including_subtests"], {"fail": 2, "skip": 1})
        self.assertEqual(result["root_test_counts"], {"fail": 1, "skip": 1})
        self.assertEqual(result["unfinished_tests"], ["pkg/TestStillRunning"])
        self.assertTrue(result["truncated_line"])

    def test_verbose_subcase_and_error_remain_visible(self):
        with tempfile.TemporaryDirectory() as directory:
            p = Path(directory) / "log.txt"
            p.write_text("--- FAIL: TestA (1s)\n    --- PASS: TestA/sub (0s)\n", encoding="utf-8")
            result = verbose_result(p)
        self.assertEqual(result["test_outcomes"], {"TestA": "FAIL", "TestA/sub": "PASS"})


if __name__ == "__main__":
    unittest.main()
