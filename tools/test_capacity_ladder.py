"""Synthetic records for the offline parser. No clients or load are started."""

import hashlib
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from capacity import Invalid, main, verify
from test_capacity import BASE, MS, fixture


def tier(size=100, base=BASE):
    rows, end, checks = fixture(size, base)
    rows[0].update(Mode="ladder", SetupSHA256="b"*64)
    previous = rows[-1]["Pulses"]
    ledgers = [r["Ledger"] for r in rows]
    for name, recovery in zip(("broker", "host-restart"), checks["Recovery"]):
        recovery.update(Window=name, StoredNS=MS//2,
                        Stored=[{k: b[k] for k in ("Client", "StartedMS", "RefreshedMS", "ExpiresMS")}
                                for b in previous])
        previous = recovery["Pulses"]
        ledgers.extend([recovery["Persistent"], recovery["After"]])
    # Multiple independent issuance receipts must be counted through restart.
    for ledger in ledgers:
        ledger["Operations"] += 1
    return rows, end, checks


class Ladder(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)

    def save(self, rows, end, checks):
        n = rows[0]["Clients"]
        raw = b"".join((json.dumps(r) + "\n").encode() for r in rows)
        end["SHA256"] = checks["NormalSHA256"] = hashlib.sha256(raw).hexdigest()
        (self.root / f"normal-{n}.jsonl").write_bytes(raw + (json.dumps(end) + "\n").encode())
        data = (json.dumps(checks) + "\n").encode()
        (self.root / f"controls-{n}.json").write_bytes(data)
        return hashlib.sha256(data).hexdigest()

    def test_two_steps(self):
        self.save(*tier())
        limited = verify(self.root, "ladder", through=100)
        self.assertFalse(limited["complete"] or limited["deployment_approved"])
        self.assertEqual(limited["checked_through"], 100)
        with self.assertRaises(Invalid):
            verify(self.root, "ladder")
        digest = self.save(*tier(1000, BASE+300_000))
        result = verify(self.root, "ladder")
        self.assertTrue(result["complete"])
        self.assertFalse(result["deployment_approved"])
        self.assertEqual(result["checked_through"], 1000)
        self.assertEqual(result["evidence"], "authorization-ladder-only")
        second = result["reports"][1]
        self.assertEqual((second["heartbeats"], second["renewals"], second["added_seconds"]), (3000, 100, 6000))
        self.assertEqual(second["issuance_batches"], 2)
        self.assertEqual(second["controls"]["sha256"], digest)
        recovery = second["controls"]["recovery"]
        self.assertEqual(recovery["broker"]["affected"], 333)
        self.assertEqual(recovery["host-restart"]["persistent_seats"], 1000)
        with self.assertRaises(Invalid):
            verify(self.root, "ladder", through=100)
        (self.root / "controls-100.json").unlink()
        with self.assertRaises(Invalid):
            verify(self.root, "ladder")

    def test_distinct_from_local_and_long_windows(self):
        self.save(*tier())
        for mode in ("short", "soak", "mixed"):
            with self.assertRaises(Invalid):
                verify(self.root, mode, through=100)
        with patch.object(sys, "argv", ["capacity", "--short", str(self.root), "--through", "100"]), \
                patch("sys.stderr", io.StringIO()), self.assertRaises(SystemExit) as exc:
            main()
        self.assertEqual(exc.exception.code, 2)
        with patch.object(sys, "argv", ["capacity", "--ladder", str(self.root), "--through", "100"]), \
                patch("sys.stdout", io.StringIO()) as out:
            main()
        self.assertFalse(json.loads(out.getvalue())["complete"])

    def test_mismatched_setup_and_order(self):
        self.save(*tier())
        for label, at, config in [
            ("setup", BASE+300_000, dict(SetupSHA256="a"*64)),
            ("build", BASE+300_000, dict(Build="e"*64)),
            ("before host recovery", BASE+122_220, {}),
        ]:
            with self.subTest(label):
                rows, end, checks = tier(1000, at)
                rows[0].update(config)
                self.save(rows, end, checks)
                with self.assertRaises(Invalid):
                    verify(self.root, "ladder")

    def test_reject_even_with_new_checksums(self):
        for label, change in [
            ("missing setup", lambda m, w, r, h: m.pop("SetupSHA256")),
            ("unusable setup", lambda m, w, r, h: m.update(SetupSHA256="z"*64)),
            ("missing counters", lambda m, w, r, h: w["Resources"].update(Handles=-1)),
            ("issuance lost", lambda m, w, r, h: h["After"].update(Operations=11)),
            ("gateway only", lambda m, w, r, h: h.update(Window="gateway-reopen")),
            ("incomplete recovery", lambda m, w, r, h: h["Pulses"].pop()),
            ("count only", lambda m, w, r, h: r.pop("Stored")),
            ("no observation", lambda m, w, r, h: h.update(StoredNS=0)),
            ("read after sends", lambda m, w, r, h: r.update(StoredNS=2*MS)),
            ("wrong lease", lambda m, w, r, h: h["Stored"][2].update(StartedMS=BASE+10)),
            ("seat dropped", lambda m, w, r, h: r["Persistent"].update(Seats=99)),
            ("wrong client", lambda m, w, r, h: r["Stored"][1].update(Client=0)),
            ("incomplete ledger", lambda m, w, r, h: h["Stored"].pop()),
            ("wrong order", lambda m, w, r, h: h.update(StartMS=r["StartMS"]+29)),
            ("missing renewal", lambda m, w, r, h: w["Renewals"].pop()),
            ("excessive delay", lambda m, w, r, h: r.update(RestoredNS=60000*MS+1)),
        ]:
            with self.subTest(label):
                rows, end, checks = tier()
                change(rows[0], rows[2], *checks["Recovery"])
                self.save(rows, end, checks)
                with self.assertRaises(Invalid):
                    verify(self.root, "ladder", through=100)
