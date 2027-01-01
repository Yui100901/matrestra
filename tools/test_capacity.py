import copy
import hashlib
import io
import json
import os
import sys
import tempfile
from types import SimpleNamespace
import unittest
from collections import Counter
from pathlib import Path
from unittest.mock import patch

import sample_capacity
from capacity import (Invalid, PERIOD, PROTOCOLS, budget, issuance, latency_gate, ledger as check_ledger,
                      line, main, manifest, ms, normal, plan, restart, verify)

BASE = 1_700_000_000_000
MS = 1_000_000


def resources(at):
    return dict(AtMS=at, CPUUS=1, ResidentBytes=2, Handles=3, HeapBytes=1, DatabaseBytes=100,
                WALBytes=50, LogFrames=2, Checkpointed=1, WriterWaits=0, WriterWaitNS=0,
                ReaderWaitNS=0, FailedWrites=0)


def ledger(seats, renewals=0, clients=20):
    return dict(Bindings=clients, Seats=seats, Activations=clients, Renewals=renewals,
                AddedSeconds=renewals * 60, Operations=1 + renewals, WrongSeats=0)


def fixture(size=20, base=BASE):
    terms = [base - 1000 + 604800_000] * size
    header = dict(Format="matrestra-capacity-v1", Mode="short", Window="normal", Build="a" * 64,
                  Go="go1.27.5", OS="windows", Arch="amd64", SQLite="3.54.1", Journal="wal",
                  Broker="mochi-mqtt-v2", TLS="1.3", CPUs=8, Procs=3, Sync=2, Clients=size,
                  Waves=3, PeriodSeconds=60, LeaseSeconds=120, InitialSeconds=604800, RenewSeconds=60,
                  RegisterMS=base-1500, StartMS=base, Idle=resources(base-2000), Registered=resources(base-100),
                  Ledger=ledger(0, clients=size), Enrolled=[dict(Client=i, Protocol=PROTOCOLS[i % 3], SentNS=0,
                  DoneNS=600*MS, LicenseMS=terms[i], OK=True) for i in range(size)])

    def pulses(start, target):
        return [dict(Client=i, SentNS=target+MS, DoneNS=target+20*MS, StartedMS=start+10,
                     RefreshedMS=start+target//MS+10, ExpiresMS=start+target//MS+120010,
                     LicenseMS=terms[i], OK=True) for i in range(size)]

    per_wave = size // 20
    rows = [header]
    for w in range(3):
        at = base + w * 60_000
        renewals = []
        if w:
            for i in range(w-1, size, 20):
                renewals.append(dict(Client=i, Request=f"{size:016x}{i:016x}", SentNS=w*PERIOD, DoneNS=w*PERIOD+MS,
                                     Applied=1, Replays=1, BeforeMS=terms[i], AfterMS=terms[i]+60_000))
                terms[i] += 60_000
        rows.append(dict(Window="normal", Wave=w, WallMS=at, DoneNS=w*PERIOD+30*MS,
                         Pulses=pulses(base, w*PERIOD), Renewals=renewals, Ledger=ledger(size, w*per_wave, size),
                         Resources=resources(at+35), Unexpected=0))
    end = dict(Complete=True, EndMS=base+120040, ElapsedNS=120040*MS, Waves=3,
               Heartbeats=3*size, Renewals=2*per_wave, Replays=2*per_wave)
    checks = dict(Clients=size, Denied=3, Recovery=[], Competition=["accepted", "accepted", "quota"],
                  HotLedger=ledger(2, clients=3), Complete=True)
    for i, name in enumerate(("broker", "gateway-reopen")):
        at = end["EndMS"] + 100 * (i + 1)
        recovered = pulses(at, 0)
        if name == "broker":
            for row in recovered:
                if row["Client"] % 3 != 2:
                    row["StartedMS"] = base + 10
        checks["Recovery"].append(dict(Window=name, StartMS=at, RestoredNS=30*MS, Affected=(size//3, size)[i],
                                       Unexpected=0,
                                       Persistent=ledger(size, 2*per_wave, size), After=ledger(size, 2*per_wave, size),
                                       Pulses=recovered))
    return rows, end, checks


def mixed_fixture(last_delay_ms=0):
    rows, end, _ = fixture()
    rows[0].update(Mode="mixed", Window="mixed", Waves=4)
    last = copy.deepcopy(rows[-1])
    at = BASE + 180000 + last_delay_ms
    start = 3*PERIOD + last_delay_ms*MS
    last.update(Wave=3, WallMS=at, DoneNS=start+30*MS, Ledger=ledger(20, 3), Resources=resources(at+35))
    for p in last["Pulses"]:
        p["SentNS"] += PERIOD + last_delay_ms*MS
        p["DoneNS"] += PERIOD + last_delay_ms*MS
        p["RefreshedMS"] += 60000 + last_delay_ms
        p["ExpiresMS"] += 60000 + last_delay_ms
    last["Pulses"][2]["LicenseMS"] += 60000
    last["Renewals"][0].update(Client=2, Request="3"*32, SentNS=start, DoneNS=start+MS)
    rows.append(last)
    end.update(EndMS=at+40, ElapsedNS=start+40*MS, Waves=4, Heartbeats=80, Renewals=3, Replays=3)
    for index, w in enumerate(rows[1:]):
        target = (w["WallMS"] - BASE) * MS

        def operations(count, offset):
            return [dict(Client=i, Reference=f"{index * 100 + offset + i:032x}", SentNS=target+MS,
                         DoneNS=target+10*MS, Accepted=True, Replayed=True, Settled=True) for i in range(count)]

        readers = [dict(Reader=i, SentNS=target+MS, DoneNS=target+2*MS, Redacted=True)
                   for i in range(5 if index == 3 else 0)]
        w.update(Window="mixed", Mix=dict(Properties=operations(20 if index else 0, 0),
                                         Commands=operations(3 if index >= 2 else 0, 30),
                                         Readers=readers, Collections=int(bool(readers))))
    return rows, end


class CapacityTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.normal = self.root / "normal-20.jsonl"
        self.controls = self.root / "controls-20.json"

    def save(self, rows, end, checks=None):
        # Recompute the digest after tampering to exercise business checks too.
        raw = b"".join((json.dumps(row) + "\n").encode() for row in rows)
        end["SHA256"] = hashlib.sha256(raw).hexdigest()
        path = self.normal if checks is not None else self.root / "mixed-20.jsonl"
        path.write_bytes(raw + (json.dumps(end) + "\n").encode())
        if checks is not None:
            checks["NormalSHA256"] = end["SHA256"]
            self.controls.write_bytes((json.dumps(checks) + "\n").encode())

    def test_real_time_plan_includes_both_endpoints(self):
        for clients, waves, beats in [(10000, 4321, 43210000), (30000, 1441, 43230000)]:
            target = plan(clients, "soak")
            self.assertEqual((target["waves"], target["heartbeats"], target["renewals"]),
                             (waves, beats, 2160000))
        with self.assertRaises(Invalid):
            plan(100, "soak")

    def test_budget_rechecks_all_raw_short_tiers(self):
        self.save(*fixture())
        with self.assertRaisesRegex(Invalid, "complete short ladder"):
            budget(self.root, self.root)
        self.normal.write_bytes(b"{}\n")
        with self.assertRaises(Invalid):
            budget(self.root, self.root)

    def test_disk_budget_cli_boundaries(self):
        estimates = [dict(clients=10_000, wave_json_bytes=4, database_bytes=11),
                     dict(clients=30_000, wave_json_bytes=5, database_bytes=10)]
        full = dict(reports=[dict(clients=20), dict(clients=40),
                             dict(clients=100, build="a" * 64, sha256="b" * 64, linear_estimates=estimates)])
        with patch("capacity.verify", return_value=full) as verify_raw, \
             patch("capacity.shutil.disk_usage", return_value=SimpleNamespace(free=42)):
            for extra, expected in [(0, 0), (12, 0), (13, 1), (32, 20)]:
                argv = ["capacity", "--budget", "private-input", str(self.root), "--reserve-bytes", str(extra)]
                with patch.object(sys, "argv", argv), patch("sys.stdout", new_callable=io.StringIO) as output:
                    self.assertEqual(main(), 3 if expected else 0)
                    verify_raw.assert_called_with(Path("private-input"), "short")
                    self.assertNotIn("private-input", output.getvalue())
                    self.assertNotIn(str(self.root), output.getvalue())
                    result = json.loads(output.getvalue())
                    self.assertFalse(result["deployment_approved"])
                    self.assertEqual(result["estimated_bytes"], 30)
                    self.assertEqual(result["shortfall_bytes"], expected)
                    self.assertEqual([t["shortfall_bytes"] for t in result["tiers"]], [max(0, extra - 27)] * 2)
            with self.assertRaises(Invalid):
                budget(self.root, self.root, -1)
            with self.assertRaises(Invalid):
                budget(self.root, self.root / "missing")
        self.assertEqual(list(self.root.iterdir()), [])

    def test_wrapper_isolates_mixture_and_preserves_failed_directories(self):
        target = self.root / "sample"
        with patch.dict(os.environ, MATRESTRA_CAPACITY_DIR="old", MATRESTRA_CAPACITY_MIX_DIR="old"), \
                patch("sample_capacity.subprocess.run") as execute, patch("sample_capacity.verify") as inspect:
            inspect.return_value = {"reports": [{"clients": 20}]}
            sample_capacity.run(target, 40, False, mixed_only=True)
            self.assertEqual(execute.call_count, 2)
            child = execute.call_args
            self.assertIn("-test.run=^TestCapacityMixedSample$", child.args[0])
            env = child.kwargs["env"]
            self.assertNotIn("MATRESTRA_CAPACITY_DIR", env)
            self.assertEqual(env["MATRESTRA_CAPACITY_MIX_DIR"], str(target / "mixed"))
            self.assertEqual(env["MATRESTRA_CAPACITY_MAX"], "20")
            self.assertEqual(env["GOPROXY"], "off")
            inspect.assert_called_once_with(target / "mixed", "mixed")
            with self.assertRaises(FileExistsError):
                sample_capacity.run(target, 40, False)
            execute.reset_mock()
            with self.assertRaisesRegex(Invalid, "missing requested tier"):
                sample_capacity.run(self.root / "incomplete", 100, True)
            self.assertEqual(execute.call_count, 2)
            self.assertFalse((self.root / "incomplete" / "short.json").exists())

    def test_large_issuance_receipts_are_not_renewals(self):
        for size in (10000, 30000):
            batches = size // 1000
            first = ledger(0, clients=size)
            with self.assertRaises(Invalid):
                issuance(first, size)
            first["Operations"] = batches
            issued = issuance(first, size)
            wave = ledger(size, size // 20, size)
            wave["Operations"] += issued - 1
            check_ledger(wave, size, size, size // 20, 60, issued)
            wave["Operations"] += 1
            with self.assertRaises(Invalid):
                check_ledger(wave, size, size, size // 20, 60, issued)

    def test_soak_header_rejects_partial_registration_and_missing_resource_counters(self):
        # Only static registration records, no network clients or simulated
        # completion. An otherwise valid header is not evidence of any wave.
        for size in (10000, 30000):
            h = fixture()[0][0]
            goal = plan(size, "soak")
            h.update(Mode="soak", Clients=size, Waves=goal["waves"], Ledger=ledger(0, clients=size))
            h["Ledger"]["Operations"] = size // 1000
            h["Enrolled"] = [dict(h["Enrolled"][i % 3], Client=i) for i in range(size)]
            self.assertEqual(manifest(h, "soak"), goal)
            h["Registered"]["Handles"] = -1
            with self.assertRaisesRegex(Invalid, "missing resource counter"):
                manifest(h, "soak")
            h["Registered"]["Handles"] = 3
            h["Enrolled"].pop()
            with self.assertRaisesRegex(Invalid, "incomplete"):
                manifest(h, "soak")

    def test_recovery_limit_is_inclusive(self):
        rows, end, checks = fixture()
        last = checks["Recovery"][-1]
        last["RestoredNS"] = PERIOD
        last["Pulses"][-1]["DoneNS"] = PERIOD
        self.save(rows, end, checks)
        report = verify(self.root, "short")["reports"][0]
        self.assertEqual(report["controls"]["recovery"]["gateway-reopen"]["recovered_ms"], 60000)

    def test_snapshots_belong_to_their_own_tier_and_wave(self):
        rows, end, checks = fixture()
        header = rows[0]
        # The next tier may have a later first heartbeat yet already be
        # consuming the previous tier's resources during registration.
        with self.assertRaisesRegex(Invalid, "tier overlap"):
            normal(io.BytesIO((json.dumps(header)+"\n").encode()), "short", None, header["RegisterMS"])
        header["Registered"]["AtMS"] = header["RegisterMS"] + 10
        self.save(rows, end, checks)
        with self.assertRaisesRegex(Invalid, "registration interval"):
            verify(self.root, "short")
        header["Registered"]["AtMS"] = header["RegisterMS"] + 600
        self.save(rows, end, checks)
        verify(self.root, "short")  # Millisecond tie with the final response.
        for wave in rows[1:]:
            wave["Resources"]["AtMS"] = end["EndMS"]
        self.save(rows, end, checks)
        with self.assertRaisesRegex(Invalid, "previous snapshot"):
            verify(self.root, "short")

    def test_normal_lease_can_expire_before_the_success_gap_limit(self):
        rows, end, checks = fixture()
        w = rows[2]
        expiry = rows[1]["Pulses"][0]["ExpiresMS"]
        w["Pulses"][0].update(SentNS=2*PERIOD-20*MS, DoneNS=2*PERIOD-MS,
                              RefreshedMS=expiry, ExpiresMS=expiry+120000)
        w["DoneNS"] = 2*PERIOD-MS
        w["Resources"]["AtMS"] = BASE+119999
        self.save(rows, end, checks)
        with self.assertRaisesRegex(Invalid, "lease continuity"):
            verify(self.root, "short")

    def test_unaffected_broker_lease_refresh_must_be_continuous(self):
        for offset in (-1, 0, 5):
            with self.subTest(milliseconds_from_expiry=offset):
                rows, end, checks = fixture()
                previous = rows[-1]["Pulses"][0]
                shift = previous["ExpiresMS"] + offset - checks["Recovery"][0]["Pulses"][0]["RefreshedMS"]
                for recovery in checks["Recovery"]:
                    recovery["StartMS"] += shift
                    for b in recovery["Pulses"]:
                        b["RefreshedMS"] += shift
                        b["ExpiresMS"] += shift
                        if recovery["Window"] != "broker" or b["Client"] % 3 == 2:
                            b["StartedMS"] += shift
                self.save(rows, end, checks)
                if offset < 0:
                    verify(self.root, "short")
                else:
                    with self.assertRaisesRegex(Invalid, "lease continuity"):
                        verify(self.root, "short")
        rows, end, checks = fixture()
        broker = checks["Recovery"][0]
        broker["StartMS"] = end["EndMS"]
        old = rows[-1]["Pulses"][0]
        broker["Pulses"][0].update(RefreshedMS=old["RefreshedMS"]-1, ExpiresMS=old["ExpiresMS"]-1)
        self.save(rows, end, checks)
        with self.assertRaisesRegex(Invalid, "lease continuity"):
            verify(self.root, "short")

    def test_sample_is_not_a_soak(self):
        self.save(*fixture())
        report = verify(self.root, "short")
        self.assertFalse(report["deployment_approved"])
        self.assertEqual(report["evidence"], "short-only")
        summary = report["reports"][0]
        self.assertEqual(summary["heartbeats"], 60)
        self.assertEqual((summary["renewals"], summary["retries"], summary["added_seconds"]), (2, 2, 120))
        self.assertEqual([p["clients"] for p in summary["protocols"].values()], [7, 7, 6])
        self.assertEqual(summary["controls"]["quota_denials"], 1)
        with self.assertRaises(Invalid):
            verify(self.root, "soak")
        self.controls.unlink()
        tiny = self.normal.read_bytes()
        self.normal.unlink()
        for size in (10000, 30000):
            (self.root / f"normal-{size}.jsonl").write_bytes(tiny)
        with self.assertRaisesRegex(Invalid, "profile"):
            verify(self.root, "soak")

    def test_all_operations_respect_scheduled_and_observed_wave_start(self):
        # With a late start the common launch signal, less the existing
        # cross-clock tolerance, is stricter than the planned 60 s cadence.
        failures = {"Pulses": "heartbeat interval", "Renewals": "renewal interval",
                    "Properties": "mixed operation interval", "Commands": "mixed operation interval",
                    "Readers": "log subscription"}
        for delay_ms, earliest in ((0, 3*PERIOD), (500, 3*PERIOD+400*MS)):
            for key, reason in failures.items():
                with self.subTest(delay_ms=delay_ms, operation=key):
                    rows, end = mixed_fixture(delay_ms)
                    wave = rows[-1]
                    group = wave if key in wave else wave["Mix"]
                    operation = group[key][-1]
                    operation["SentNS"] = earliest
                    self.save(rows, end)
                    verify(self.root, "mixed")
                    operation["SentNS"] -= 1
                    self.save(rows, end)
                    with self.assertRaisesRegex(Invalid, reason):
                        verify(self.root, "mixed")

    def test_mixture_requires_each_layer_and_all_three_command_receipts(self):
        fixture_rows, end = mixed_fixture()
        self.save(fixture_rows, end)
        summary = verify(self.root, "mixed")["reports"][0]
        self.assertEqual(summary["heartbeats"], 80)
        self.assertEqual(set(summary["by_wave"][2]["mix"]["commands"]), set(PROTOCOLS))
        self.assertEqual(summary["by_wave"][3]["mix"]["readers"], 5)
        # An intentionally denied preview can leave every SDK receipt green
        # while incrementing the shared SQLite failure counter. Reproduce the
        # interrupted first mixed run independently of the completion marker.
        case = copy.deepcopy(fixture_rows)
        case[3]["Resources"]["FailedWrites"] = 1
        self.save(case, end)
        with self.assertRaisesRegex(Invalid, "unexpected database write failure"):
            verify(self.root, "mixed")
        # Three slow MQTT TLS heartbeats in one wave fail its P95 even
        # though the pooled 80-heartbeat sample would satisfy both limits.
        case = copy.deepcopy(fixture_rows)
        wave = case[2]
        for i in (2, 5, 14):
            wave["Pulses"][i]["DoneNS"] = PERIOD + 1051 * MS
        wave["DoneNS"] = PERIOD + 1474 * MS
        wave["Resources"]["AtMS"] = BASE + 61480
        self.save(case, end)
        with self.assertRaisesRegex(Invalid, "heartbeat latency limit"):
            verify(self.root, "mixed")
        self.save(fixture_rows, end)
        path = self.root / "mixed-20.jsonl"
        path.write_bytes(b"".join(path.read_bytes().splitlines(keepends=True)[:4]))
        with self.assertRaisesRegex(Invalid, "incomplete record"):
            verify(self.root, "mixed")
        for name, edit in [
            ("wrong layer", lambda m: m.update(Properties=[])),
            ("missing command", lambda m: m["Commands"].pop()),
            ("reused operation", lambda m: m["Commands"][1].update(Reference=m["Commands"][0]["Reference"])),
            ("unsettled", lambda m: m["Commands"][2].update(Settled=False)),
            ("property replay missing", lambda m: m["Properties"][1].update(Replayed=False)),
            ("duplicate collection", lambda m: m.update(Collections=2)),
            ("unredacted", lambda m: m["Readers"][1].update(Redacted=False)),
        ]:
            with self.subTest(name=name), self.assertRaises(Invalid):
                case = copy.deepcopy(fixture_rows)
                edit(case[-1]["Mix"])
                self.save(case, end)
                verify(self.root, "mixed")

    def test_inclusive_latency_limits_and_nearest_rank(self):
        latency_gate(Counter({1000: 95, 3000: 4, 4000: 1}))
        for counts in (Counter({1000: 94, 1001: 6}), Counter({1000: 98, 3001: 2})):
            with self.assertRaises(Invalid):
                latency_gate(counts)
        self.assertEqual(ms(1000 * MS + 1), 1001)

    def test_mutations_with_valid_digests(self):
        valid = fixture()
        for name, edit in [
            ("missing wave", lambda r, e, c: r.pop(2)),
            ("order", lambda r, e, c: r[3].update(Wave=1)),
            ("interruption", lambda r, e, c: e.update(Complete=False)),
            ("short clock", lambda r, e, c: e.update(EndMS=BASE+119999)),
            ("accelerated", lambda r, e, c: r[2].update(WallMS=BASE+2)),
            ("wrong period", lambda r, e, c: r[0].update(PeriodSeconds=1)),
            ("mixed outage", lambda r, e, c: r[1].update(Window="broker")),
            ("duration", lambda r, e, c: r[1].update(DoneNS=PERIOD)),
            ("failure", lambda r, e, c: r[1].update(Unexpected=1)),
            ("wrong transport", lambda r, e, c: r[0]["Enrolled"][2].update(Protocol="https")),
            ("TLS downgrade", lambda r, e, c: r[0].update(TLS="1.2")),
            ("short lease", lambda r, e, c: r[0].update(LeaseSeconds=60)),
            ("registration failed", lambda r, e, c: r[0]["Enrolled"][1].update(OK=False)),
            ("premature seat", lambda r, e, c: r[0]["Ledger"].update(Seats=1)),
            ("lost seat", lambda r, e, c: r[2]["Ledger"].update(Seats=19)),
            ("oversold", lambda r, e, c: c["HotLedger"].update(Seats=3)),
            ("replaced binding", lambda r, e, c: r[2]["Ledger"].update(WrongSeats=1)),
            ("duplicate heartbeat", lambda r, e, c: r[2]["Pulses"][1].update(Client=0)),
            ("rejected pulse", lambda r, e, c: r[2]["Pulses"][0].update(OK=False)),
            ("lease reset", lambda r, e, c: r[2]["Pulses"][0].update(StartedMS=BASE+60010)),
            ("expired", lambda r, e, c: r[2]["Pulses"][0].update(ExpiresMS=BASE+60010)),
            ("wrong renewal slot", lambda r, e, c: r[3]["Renewals"][0].update(Client=0)),
            ("missing renewal", lambda r, e, c: r[2].update(Renewals=[])),
            ("duplicate request", lambda r, e, c: r[3]["Renewals"][0].update(Request=r[2]["Renewals"][0]["Request"])),
            ("double effect", lambda r, e, c: r[3]["Renewals"][0].update(Applied=2)),
            ("wrong extension", lambda r, e, c: r[3]["Renewals"][0].update(AfterMS=BASE)),
            ("wrong ledger", lambda r, e, c: r[3]["Ledger"].update(AddedSeconds=60)),
            ("missing retry", lambda r, e, c: e.update(Replays=1)),
            ("suppressed retry", lambda r, e, c: (r[3]["Renewals"][0].update(Replays=0), e.update(Replays=1))),
            ("bad total", lambda r, e, c: e.update(Heartbeats=59)),
            ("boolean as count", lambda r, e, c: r[1].update(Unexpected=False)),
            ("wrong WAL", lambda r, e, c: r[2]["Resources"].update(Checkpointed=3)),
            ("resource reset", lambda r, e, c: r[1]["Resources"].update(CPUUS=0)),
            ("failed commit", lambda r, e, c: r[1]["Resources"].update(FailedWrites=1)),
            ("extra field", lambda r, e, c: r[2]["Pulses"][0].update(token="never-print")),
            ("control incomplete", lambda r, e, c: c.update(Complete=False)),
            ("wrong expected denial", lambda r, e, c: c.update(Denied=2)),
            ("wrong recovery group", lambda r, e, c: c["Recovery"][0].update(Affected=20)),
            ("recovery failed", lambda r, e, c: c["Recovery"][0].update(Unexpected=1)),
            ("recovery after 60s", lambda r, e, c: c["Recovery"][1].update(RestoredNS=PERIOD+1)),
            ("lost on reopen", lambda r, e, c: c["Recovery"][1]["Persistent"].update(Seats=19)),
            ("unexpected release", lambda r, e, c: c["Recovery"][0]["Pulses"][0].update(StartedMS=BASE+100)),
            ("old session after reconnect", lambda r, e, c: c["Recovery"][0]["Pulses"][2].update(StartedMS=BASE+10)),
            ("license change", lambda r, e, c: c["Recovery"][1]["Pulses"][0].update(LicenseMS=BASE+999999999)),
            ("missing next pulse", lambda r, e, c: c["Recovery"][0]["Pulses"].pop()),
            ("overlapping controls", lambda r, e, c: c["Recovery"][1].update(StartMS=BASE)),
            ("wrong quota", lambda r, e, c: c.update(Competition=["accepted"]*3)),
        ]:
            with self.subTest(name=name), self.assertRaises(Invalid):
                case = copy.deepcopy(valid)
                edit(*case)
                self.save(*case)
                verify(self.root, "short")

    def test_integrity_boundaries(self):
        self.save(*fixture())
        original = self.normal.read_bytes()
        for replacement in [original[:-1], original+b"{}\n", original.replace(b'"Waves": 3', b'"Waves":3', 1)]:
            self.normal.write_bytes(replacement)
            with self.assertRaises(Invalid):
                verify(self.root, "short")
        self.normal.write_bytes(original)
        self.controls.unlink()
        with self.assertRaises(Invalid):
            verify(self.root, "short")

    def test_rejects_shadowed_fields_and_does_not_echo_malformed_input(self):
        for raw in (b'{"OK":false,"OK":true}\n', b'{"key":"never-print"\n'):
            with self.assertRaises(Invalid) as failure:
                line(io.BytesIO(raw))
            self.assertNotIn("never-print", str(failure.exception))


def restart_fixture():
    """Tiny offline rows for the process verifier, not load or runtime evidence."""
    term = BASE + 604800_000
    denied = ["seat_quota", "business_denied"]
    renewal = dict(Request="a"*32, Revision=3, LicenseMS=term+60000, Repeated=False, Conflict=0)

    def pair(start, deadline):
        holders = []
        for client, sent in ((1, 70), (2, 85)):
            at = start + sent + 1
            beat = dict(Client=client, SentNS=sent*MS, DoneNS=(sent+3)*MS, StartedMS=at, RefreshedMS=at,
                        ExpiresMS=at+120000, LicenseMS=deadline, OK=True)
            holders.append(dict(Reference=str(client)*32, Beat=beat, Authorized=True, AuthorizedNS=(sent+5)*MS))
        return holders

    rows = [dict(Format="matrestra-restart-v1", Build="b"*64, Go="go1.27.5", OS="windows", Arch="amd64",
                 Broker="mochi-mqtt-v2.7.9", TLS="1.3", Protocols=list(PROTOCOLS), StartMS=BASE, DoneNS=95*MS,
                 LicenseMS=term, Revision=2, Bindings=3, Seats=0, Holders=pair(BASE, term),
                 Denied=denied.copy(), Renewal=renewal)]
    for name, clients in (("host", (0, 1, 2)), ("broker", (2,))):
        at = BASE + len(rows)*100
        previous = rows[-1]["Holders"]
        stored = [dict(Reference=h["Reference"], **{k: h["Beat"][k] for k in
                       ("StartedMS", "RefreshedMS", "ExpiresMS")}) for h in previous]
        holders = pair(at, term+60000)
        if name == "broker":
            holders[0]["Beat"]["StartedMS"] = previous[0]["Beat"]["StartedMS"]
        connections = [dict(Client=i, SentNS=(40+i*10)*MS, DoneNS=(41+i*10)*MS) for i in clients]
        rows.append(dict(Window=name, StartMS=at, StoppedNS=10*MS, SubscribedNS=20*MS, CheckedNS=30*MS,
                         QuotaNS=50*MS, RestoredNS=90*MS, EndMS=at+95, ExitCode=0, Reconnected=connections,
                         Stored=stored, Renewal=dict(renewal, Repeated=True, Conflict=409), Denied=denied.copy(),
                         Holders=holders, Bindings=3, Seats=2))
    rows.append(dict(Complete=True, EndMS=BASE+300, ElapsedNS=300*MS, Ledger=ledger(2, 1, 3)))
    return rows


def restart_bytes(base, host, broker, end):
    raw = b"".join((json.dumps(r)+"\n").encode() for r in (base, host, broker))
    return raw + (json.dumps(dict(end, SHA256=hashlib.sha256(raw).hexdigest()))+"\n").encode()


class RestartEvidenceTest(unittest.TestCase):
    def test_independent_process_scope_and_boundary(self):
        base, host, broker, end = restart_fixture()
        broker.update(RestoredNS=PERIOD, EndMS=BASE+60200)
        broker["Holders"][1]["AuthorizedNS"] = PERIOD
        end.update(EndMS=BASE+60210, ElapsedNS=60210*MS)
        report = restart(io.BytesIO(restart_bytes(base, host, broker, end)))
        self.assertFalse(report["deployment_approved"])
        self.assertEqual(report["evidence"], "loopback-process-only")
        self.assertEqual(report["recovery"]["broker"]["recovered_ms"], 60000)
        self.assertEqual(report["recovery"]["host"]["affected"], 3)
        self.assertEqual((report["renewals"], report["added_seconds"], report["replays"]), (1, 60, 2))
        broker["RestoredNS"] = broker["Holders"][1]["AuthorizedNS"] = PERIOD+1
        with self.assertRaisesRegex(Invalid, "timeline"):
            restart(io.BytesIO(restart_bytes(base, host, broker, end)))

    def test_recomputed_hash_does_not_hide_inconsistent_restart(self):
        for label, change in [
            ("wrong protocol", lambda a, h, b, e: a["Protocols"].reverse()),
            ("unrelated window", lambda a, h, b, e: b.update(Window="gateway-reopen")),
            ("duplicate holder", lambda a, h, b, e: a["Holders"][1].update(Reference="1"*32)),
            ("failed exit", lambda a, h, b, e: h.update(ExitCode=1)),
            ("overlap", lambda a, h, b, e: b.update(StartMS=BASE+180)),
            ("before subscription", lambda a, h, b, e: b.update(CheckedNS=MS)),
            ("wrong client", lambda a, h, b, e: b["Reconnected"][0].update(Client=1)),
            ("late quota", lambda a, h, b, e: h.update(QuotaNS=52*MS)),
            ("quota not enforced", lambda a, h, b, e: h["Denied"].pop()),
            ("missing stored seat", lambda a, h, b, e: h["Stored"].pop()),
            ("stored expiry changed", lambda a, h, b, e: b["Stored"][0].update(ExpiresMS=BASE+123000)),
            ("replaced binding", lambda a, h, b, e: b["Holders"][0].update(Reference="c"*32)),
            ("unaffected reset", lambda a, h, b, e: b["Holders"][0]["Beat"].update(StartedMS=BASE+271)),
            ("broker reused lease", lambda a, h, b, e: b["Holders"][1]["Beat"].update(StartedMS=BASE+186)),
            ("premature end", lambda a, h, b, e: h.update(RestoredNS=89*MS)),
            ("invalid entitlement", lambda a, h, b, e: h["Holders"][1].update(Authorized=False)),
            ("oversold", lambda a, h, b, e: b.update(Seats=3)),
            ("wrong renewal", lambda a, h, b, e: b["Renewal"].update(Request="e"*32)),
            ("applied twice", lambda a, h, b, e: h["Renewal"].update(Repeated=False)),
            ("changed request", lambda a, h, b, e: b["Renewal"].update(Conflict=200)),
            ("double credit", lambda a, h, b, e: e["Ledger"].update(AddedSeconds=120)),
            ("short total time", lambda a, h, b, e: e.update(ElapsedNS=274*MS)),
            ("missing reconciliation", lambda a, h, b, e: e.update(Complete=False)),
            ("sensitive field", lambda a, h, b, e: h.update(token="never-print")),
        ]:
            with self.subTest(label=label), self.assertRaises(Invalid) as error:
                rows = restart_fixture()
                change(*rows)
                restart(io.BytesIO(restart_bytes(*rows)))
            self.assertNotIn("never-print", str(error.exception))

    def test_incomplete_or_changed_process_records(self):
        raw = restart_bytes(*restart_fixture())
        for replacement in (raw[:-1], raw+b"{}\n", b"".join(raw.splitlines(keepends=True)[:-1]),
                            raw.replace(b'"Seats": 0', b'"Seats":0', 1)):
            with self.assertRaises(Invalid):
                restart(io.BytesIO(replacement))
