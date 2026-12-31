"""Offline format and rejection checks. No load is generated here."""
import copy
import hashlib
import io
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

import capacity as c
from test_capacity import mixed_fixture, fixture


class MixedWindows(unittest.TestCase):
    def setUp(self):
        self.counts = [[10_000, 20, 3, 5], [30_000, 90, 10, 2]]
        self.profile = c.workload(self.counts)

    def test_plan_is_independent_of_observations(self):
        self.assertEqual(self.profile[10_000], (20, 3, 5))
        for last in ([], self.counts[:1], [[100, 1, 1, 1]], [[30000, 1, 1]], [[30000, 0, 0, 0]],
                     [[30000, 0, 30001, 2]], [[30000, -1, 1, 2]], [[30000, True, 1, 2]]):
            with self.assertRaises(c.Invalid):
                c.workload(self.counts[:1] + last)
        with self.assertRaises(c.Invalid):
            c.manifest(mixed_fixture()[0][0], "soak", mixed=True)
        with tempfile.TemporaryDirectory() as path:
            root = Path(path)
            for n in c.SOAK_HOURS:
                (root / f"mixed-{n}.jsonl").touch()
            with self.assertRaisesRegex(c.Invalid, "missing or extra"):
                c.verify(root, "soak")
            with self.assertRaisesRegex(c.Invalid, "missing or incomplete"):
                c.verify(root, "soak", self.profile)

    def test_soak_manifest_never_substitutes_baseline(self):
        h = fixture()[0][0]
        h.update(Mode="soak", Window="mixed", Clients=10_000, Waves=4321)
        h["Ledger"].update(Activations=10_000, Bindings=10_000, Operations=10)
        h["Enrolled"] = [dict(h["Enrolled"][i % 3], Client=i) for i in range(10_000)]
        self.assertEqual(c.manifest(h, "soak", mixed=True), c.plan(10_000, "soak"))
        with self.assertRaises(c.Invalid):
            c.manifest(h, "soak")
        h["Window"] = "normal"
        with self.assertRaises(c.Invalid):
            c.manifest(h, "soak", mixed=True)

    def test_each_wave_has_distinct_operations_and_named_load(self):
        wave = mixed_fixture()[0][-1]
        mix, start, done = wave["Mix"], 3 * c.PERIOD, wave["DoneNS"]
        with c.closing(sqlite3.connect("")) as seen:
            seen.execute("CREATE TABLE operations(digest BLOB PRIMARY KEY) WITHOUT ROWID")
            aggregate = {}
            c.mixture(mix, self.profile[10_000], start, done, seen, aggregate)
            self.assertEqual(c.summary(aggregate["commands"]["mqtts"])["count"], 1)
            with self.assertRaisesRegex(c.Invalid, "reused"):
                c.mixture(mix, self.profile[10_000], start, done, seen, aggregate)
            with self.assertRaisesRegex(c.Invalid, "samples"):
                c.mixture(mix, self.profile[30_000], start, done, seen, aggregate)

    def test_stream_aggregation_on_unit_records_only(self):
        # Retain the real production plan and check that the tiny fixture is
        # refused. Only isolate the four-wave parser below for unit coverage.
        rows, end = mixed_fixture()
        rows[0]["Mode"] = "soak"
        for n, w in enumerate(rows[1:]):
            layer = w["Mix"]
            layer.update(Properties=[], Commands=[], Readers=[], Collections=0)
            layer["Properties"].append(dict(Client=0, Reference=f"{n:032x}", SentNS=n*c.PERIOD,
                                            DoneNS=n*c.PERIOD+500_000, Accepted=True, Replayed=True, Settled=True))

        def parse():
            raw = b"".join((json.dumps(r) + "\n").encode() for r in rows)
            end["SHA256"] = hashlib.sha256(raw).hexdigest()
            stream = io.BytesIO(raw + (json.dumps(end) + "\n").encode())
            with c.closing(sqlite3.connect("")) as seen:
                seen.execute("CREATE TABLE requests(digest BLOB PRIMARY KEY) WITHOUT ROWID")
                return c.normal(stream, "soak", seen, profile={20: (1, 0, 0)})[0]

        with self.assertRaisesRegex(c.Invalid, "unrecognized soak tier"):
            parse()
        with patch("capacity.plan", return_value=c.plan(20, "mixed")):
            result = parse()
            self.assertEqual(result["mixture"]["operations"]["properties"]["https"]["count"], 4)
            self.assertEqual(result["mixture"]["subscriptions"], 0)
            self.assertNotIn("by_wave", result)
            rows[-1]["Mix"]["Properties"] = []
            with self.assertRaisesRegex(c.Invalid, "samples"):
                parse()

    def test_compare_requires_nonoverlapping_matching_environments(self):
        def windows(kind, offset):
            return dict(evidence=kind + "-windows-only", reports=[
                dict(clients=n, idle_ms=offset+100*i, end_ms=offset+100*i+90, environment_sha256="a" * 64)
                for i, n in enumerate(c.SOAK_HOURS)])
        base = windows("normal", 10)
        mixed = windows("mixed", 210)
        self.assertFalse(c.combined(base, mixed)["deployment_approved"])
        for changes in ({"environment_sha256": "b" * 64}, {"clients": 20}, {"idle_ms": 80}, {"idle_ms": 170}):
            other = copy.deepcopy(mixed)
            other["reports"][0].update(changes)
            with self.assertRaises(c.Invalid):
                c.combined(base, other)
        with self.assertRaises(c.Invalid):
            c.combined(mixed, base)
