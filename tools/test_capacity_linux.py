import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from capacity import Invalid
from sample_capacity_linux import FORMAT, load, monitor, sample, summarize


class LinuxCounters(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.group = Path(temp.name)
        self.output = self.group / "counters.jsonl"
        self.counters = {
            "cpu.max": "400000 100000\n",
            "cpu.stat": "usage_usec 12\nnr_periods 9\nnr_throttled 1\nthrottled_usec 10\n",
            "memory.current": "1024\n", "memory.max": "max\n", "memory.events": "oom_kill 0\n",
            "io.stat": "253:11 wbytes=12 rbytes=34 wios=5\n250:1 rbytes=5 wios=3 wbytes=6\n",
        }
        for name, value in self.counters.items():
            (self.group / name).write_text(value)
        _, point = sample(self.group)
        self.points = [dict(point, at_ms=1000 + i * 1000, monotonic_us=1_000_000 * (i + 1),
                            cpu_us=i * 1_500_000, written_bytes=i * 1024,
                            memory_bytes=4096 if i == 1 else 1024) for i in range(4)]
        self.report = dict(mode="short", evidence="short-only", reports=[dict(
            clients=20, sha256="0" * 64, start_ms=1900, end_ms=3700,
            by_wave=[dict(wave=0, wave_ms=200.4, p95_ms=15.3)])])

    def write(self, points):
        rows = [{"format": FORMAT}, *points, {"complete": True, "samples": len(points)}]
        self.output.write_text("".join(json.dumps(row) + "\n" for row in rows))

    def test_aggregate_without_machine_identifiers(self):
        devices, point = sample(self.group)
        self.assertEqual(len(devices), 2)
        self.assertEqual((point["written_bytes"], point["read_bytes"], point["writes"]), (18, 39, 8))
        self.assertEqual((point["quota_us"], point["period_us"], point["memory_limit_bytes"]), (400000, 100000, 0))
        self.assertNotIn("253:11", json.dumps(point))
        (self.group / "io.stat").write_text("253:11 rbytes=1 wbytes=1\n")
        with self.assertRaises(Invalid):
            sample(self.group)

    def test_intervals_cover_full_wave(self):
        self.write(self.points)
        report = summarize(self.output, self.report)
        self.assertFalse(report["deployment_approved"])
        self.assertEqual(report["source_sha256"], ["0" * 64])
        window, = report["windows"]
        self.assertEqual((window["from_ms"], window["to_ms"]), (1000, 3000))
        self.assertEqual((window["cpu_cores"], window["max_memory_bytes"], window["written_bytes"]),
                         (1.5, 4096, 2048))
        for rows in (self.points[1:], self.points[:-1]):
            self.write(rows)
            with self.assertRaises(Invalid):
                summarize(self.output, self.report)

    def test_drift_limits_gap_and_reset(self):
        for changes in (dict(cpu_us=0), dict(at_ms=2000), dict(quota_us=1),
                        dict(period_us=0), dict(oom_kills=False), dict(other="unexpected"),
                        dict(at_ms=5000, monotonic_us=5_000_000)):
            with self.subTest(changes=changes):
                self.write([*self.points[:2], dict(self.points[2], **changes)])
                with self.assertRaises(Invalid):
                    load(self.output)
        for suffix in (b"{}", b"\n"):
            self.write(self.points)
            with self.output.open("ab") as f:
                f.write(suffix)
            with self.assertRaises(Invalid):
                load(self.output)

    @patch("sample_capacity_linux.local_group")
    def test_failure_kept_and_never_replaced(self, local):
        local.return_value = self.group
        with self.assertRaises(subprocess.CalledProcessError):
            monitor(self.output, [sys.executable, "-c", "raise SystemExit(7)"])
        evidence = self.output.read_bytes()
        self.assertNotIn(b"253:11", evidence)
        self.assertNotIn(b"SystemExit", evidence)
        with self.assertRaises(Invalid):
            load(self.output)
        with self.assertRaises(FileExistsError):
            monitor(self.output, [sys.executable, "-c", "pass"])
        self.assertEqual(self.output.read_bytes(), evidence)
