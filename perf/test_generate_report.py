import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


SCRIPT = Path(__file__).with_name("generate_report.py")


class GenerateReportTests(unittest.TestCase):
    def test_uses_exported_k6_metrics(self):
        with tempfile.TemporaryDirectory() as temporary:
            results = Path(temporary) / "results"
            results.mkdir()
            output = Path(temporary) / "report.md"
            summary = {
                "state": {"testRunDurationMs": 20000},
                "metrics": {
                    "token_flow_duration": {
                        "type": "trend",
                        "values": {"med": 103.2, "p(95)": 110.4},
                    },
                    "token_flow_success": {
                        "type": "rate",
                        "values": {"rate": 1, "passes": 100, "fails": 0},
                    },
                },
            }
            (results / "summary-1.json").write_text(json.dumps(summary), encoding="utf-8")

            subprocess.run(
                [sys.executable, str(SCRIPT), "--results-dir", str(results), "--levels", "1", "--output", str(output)],
                check=True,
                capture_output=True,
                text=True,
            )

            report = output.read_text(encoding="utf-8")
            self.assertIn("103.2 ms | 110.4 ms | 5.00 flows/s | 100.0%", report)

    def test_missing_metrics_fail_instead_of_reporting_zero(self):
        with tempfile.TemporaryDirectory() as temporary:
            results = Path(temporary) / "results"
            results.mkdir()
            (results / "summary-1.json").write_text('{"metrics":{}}', encoding="utf-8")

            completed = subprocess.run(
                [sys.executable, str(SCRIPT), "--results-dir", str(results), "--levels", "1", "--output", str(Path(temporary) / "report.md")],
                capture_output=True,
                text=True,
            )

            self.assertNotEqual(completed.returncode, 0)
            self.assertIn("token_flow_duration", completed.stderr)


if __name__ == "__main__":
    unittest.main()
