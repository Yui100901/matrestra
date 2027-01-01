"""Offline verification of Matrestra capacity evidence, never a load generator."""

import argparse
from collections import Counter
import hashlib
import json
import re
import shutil
import sqlite3
from contextlib import closing
from pathlib import Path
import sys
import time

SECOND = 1_000_000_000
PERIOD = 60 * SECOND
CLOCK_TOLERANCE_MS = 100
PROTOCOLS = ("https", "wss", "mqtts")
SOAK_HOURS = {10_000: 72, 30_000: 24}
STEPS = (20, 40, 100)
LADDER = (100, 1_000)
MAX_LINE = 16 * 1024 * 1024


class Invalid(ValueError):
    """Only constant, non-sensitive diagnostic strings belong here."""


def check(condition, message):
    if not condition:
        raise Invalid(message)


def plan(size, mode):
    if mode == "short":
        check(size in STEPS, "unsupported local tier")
        seconds = 120
    elif mode == "ladder":
        check(size in LADDER, "unsupported independent tier")
        seconds = 120
    elif mode == "mixed":
        check(size == 20, "wrong mixed tier")
        seconds = 180
    else:
        check(mode == "soak" and size in SOAK_HOURS, "unrecognized soak tier")
        seconds = SOAK_HOURS[size] * 3600
    waves = seconds // 60 + 1
    return dict(clients=size, seconds=seconds, waves=waves, heartbeats=size * waves,
                renewals=(waves - 1) * (size // 20))


def unique(pairs):
    result = dict(pairs)
    check(len(result) == len(pairs), "duplicate JSON key")
    return result


def line(stream, digest=None, limit=MAX_LINE):
    raw = stream.readline(limit + 1)
    check(len(raw) <= limit and raw.endswith(b"\n"), "missing or incomplete record")
    if digest is not None:
        digest.update(raw)
    try:
        return json.loads(raw, object_pairs_hook=unique)
    except (json.JSONDecodeError, UnicodeError, RecursionError):
        raise Invalid("malformed record") from None


def fields(row, numbers, other="", minimum=0):
    keys = numbers.split()
    check(type(row) is dict and row.keys() == set(keys + other.split()), "unexpected or missing field")
    check(all(type(row[k]) is int and minimum <= row[k] < 2**63 for k in keys), "invalid counter or time")


def array(values, count):
    check(type(values) is list and len(values) == count, "incomplete or extra samples")


def ledger(row, clients, seats, renewals, seconds, issued=1):
    fields(row, "Bindings Seats Activations Renewals AddedSeconds Operations WrongSeats")
    check(row["Bindings"] == row["Activations"] == clients and row["Seats"] == seats and
          row["WrongSeats"] == 0, "seat or binding mismatch")
    check(row["Renewals"] == renewals and row["AddedSeconds"] == renewals * seconds and
          row["Operations"] == renewals + issued, "renewal ledger mismatch")


def issuance(row, size):
    # One license per client. A real issuance command accepts at most 1,000
    # keys, so a soak cannot have the same initial receipt count as a sample.
    count = row.get("Operations") if type(row) is dict else None
    check(type(count) is int and (size + 999) // 1000 <= count <= size, "invalid issuance batch count")
    return count


def resources(row, previous=None, required=False):
    fields(row, "AtMS CPUUS ResidentBytes Handles HeapBytes DatabaseBytes WALBytes LogFrames "
                "Checkpointed WriterWaits WriterWaitNS ReaderWaitNS FailedWrites", minimum=-1)
    optional = {"CPUUS", "ResidentBytes", "Handles", "LogFrames", "Checkpointed"}
    check(all(v >= 0 or (not required and k in optional) for k, v in row.items()),
          "missing resource counter")
    check(row["DatabaseBytes"] > 0 and row["WALBytes"] >= 0 and
          (row["LogFrames"] == row["Checkpointed"] == -1 or
           0 <= row["Checkpointed"] <= row["LogFrames"]), "invalid WAL observation")
    if previous:
        for k in ("AtMS", "CPUUS", "WriterWaits", "WriterWaitNS", "ReaderWaitNS"):
            check(row[k] >= previous[k], "resource counters reset")
        check(row["FailedWrites"] == previous["FailedWrites"], "unexpected database write failure")


def percentile(counts, rank):
    # Nearest rank, never interpolation. Histogram keys are rounded UP in ms,
    # preserving both inclusive latency limits without storing 43M durations.
    need = (sum(counts.values()) * rank + 99) // 100
    for value, count in sorted(counts.items()):
        need -= count
        if need <= 0:
            return value
    raise Invalid("empty latency sample")


def ms(ns):
    return (ns + 999_999) // 1_000_000


def summary(counts):
    return dict(count=sum(counts.values()), p50_ms=percentile(counts, 50),
                p95_ms=percentile(counts, 95), p99_ms=percentile(counts, 99))


def latency_gate(counts):
    check(percentile(counts, 95) <= 1000 and percentile(counts, 99) <= 3000, "heartbeat latency limit")


def build_identity(m, names):
    check(type(m["Build"]) is str and re.fullmatch("[0-9a-f]{64}", m["Build"]), "invalid build digest")
    for k in names:
        check(type(m[k]) is str and re.fullmatch(r"[a-zA-Z0-9_.-]{1,64}", m[k]), "invalid configuration")


def manifest(m, mode, mixed=False):
    fields(m, "CPUs Procs Sync Clients Waves PeriodSeconds LeaseSeconds InitialSeconds RenewSeconds RegisterMS StartMS",
           "Format Mode Window Build Go OS Arch SQLite Journal Broker TLS Idle Registered Enrolled Ledger" +
           (" SetupSHA256" if mode == "ladder" else ""))
    if mode == "ladder":
        check(type(m["SetupSHA256"]) is str and re.fullmatch("[0-9a-f]{64}", m["SetupSHA256"]),
              "invalid setup digest")
    check(not mixed or mode == "soak", "custom mixture requires a soak")
    window = "mixed" if mode == "mixed" or mixed else "normal"
    check(m["Format"] == "matrestra-capacity-v1" and m["Mode"] == mode and m["Window"] == window,
          "wrong evidence profile or window")
    build_identity(m, ("Go", "OS", "Arch", "SQLite", "Broker"))
    check(m["CPUs"] > 0 and m["Procs"] > 0 and m["Journal"] == "wal" and m["Sync"] == 2 and
          m["TLS"] == "1.3" and m["PeriodSeconds"] == 60 and m["LeaseSeconds"] == 120 and
          m["InitialSeconds"] > 120 and m["RenewSeconds"] > 0, "configuration mismatch")
    goal = plan(m["Clients"], mode)
    check(m["Waves"] == goal["waves"], "wrong wave count")
    resources(m["Idle"], required=mode in ("ladder", "soak"))
    resources(m["Registered"], m["Idle"], required=mode in ("ladder", "soak"))
    check(0 < m["Idle"]["AtMS"] <= m["RegisterMS"] <= m["Registered"]["AtMS"] <= m["StartMS"],
          "invalid registration clock")
    issued = issuance(m["Ledger"], goal["clients"]) if mode in ("ladder", "soak") else 1
    ledger(m["Ledger"], goal["clients"], 0, 0, m["RenewSeconds"], issued)
    array(m["Enrolled"], goal["clients"])
    for i, r in enumerate(m["Enrolled"]):
        fields(r, "Client SentNS DoneNS LicenseMS", "Protocol OK")
        check(r["Client"] == i and r["Protocol"] == PROTOCOLS[i % 3] and r["OK"] is True,
              "registration identity, protocol or response")
        check(r["SentNS"] <= r["DoneNS"] and
              m["RegisterMS"] + r["DoneNS"] // 1_000_000 <= m["Registered"]["AtMS"],
              "registration interval")
        activation = r["LicenseMS"] - m["InitialSeconds"] * 1000
        check(m["RegisterMS"] + r["SentNS"] // 1_000_000 - CLOCK_TOLERANCE_MS <= activation <=
              m["RegisterMS"] + r["DoneNS"] // 1_000_000 + CLOCK_TOLERANCE_MS, "activation term mismatch")
    return goal


def beat(b, i, start_ms, earliest_send, done):
    fields(b, "Client SentNS DoneNS StartedMS RefreshedMS ExpiresMS LicenseMS", "OK")
    check(b["Client"] == i and b["OK"] is True, "missing, duplicate or rejected heartbeat")
    check(earliest_send <= b["SentNS"] <= b["DoneNS"] <= done, "invalid heartbeat interval")
    refreshed = b["RefreshedMS"]
    check(start_ms + b["SentNS"] // 1_000_000 - CLOCK_TOLERANCE_MS <= refreshed <=
          start_ms + b["DoneNS"] // 1_000_000 + CLOCK_TOLERANCE_MS, "refresh outside request window")
    check(0 < b["StartedMS"] <= refreshed and refreshed + 120_000 == b["ExpiresMS"] <= b["LicenseMS"],
          "invalid 120-second lease")
    return ms(b["DoneNS"] - b["SentNS"])


def continuity(previous, current):
    # Receipt times are from the same server clock. At expiry the binding
    # needs a new lease even if consecutive SDK responses are <120 s apart.
    check(current["StartedMS"] == previous["StartedMS"] and
          previous["RefreshedMS"] <= current["RefreshedMS"] < previous["ExpiresMS"],
          "broken lease continuity")


def renewals(rows, wave, size, earliest_send, done, terms, seconds, seen):
    array(rows, size // 20 if wave else 0)
    changed = {}
    retries = 0
    for j, r in enumerate(rows):
        fields(r, "Client SentNS DoneNS BeforeMS AfterMS Applied Replays", "Request")
        i = j * 20 + (wave - 1) % 20
        check(r["Client"] == i and r["Applied"] == 1, "wrong renewal rotation or duplicate effect")
        check(earliest_send <= r["SentNS"] <= r["DoneNS"] <= done, "invalid renewal interval")
        check(r["BeforeMS"] == terms[i] and r["AfterMS"] == terms[i] + seconds * 1000, "incorrect extension")
        check(type(r["Request"]) is str and re.fullmatch("[0-9a-f]{32}", r["Request"]), "invalid renewal reference")
        try:
            seen.execute("INSERT INTO requests VALUES (?)", (bytes.fromhex(r["Request"]),))
        except sqlite3.IntegrityError:
            raise Invalid("reused renewal request") from None
        changed[i] = r
        retries += r["Replays"]
    return changed, retries


def workload(rows):
    """One independently specified mixture per tier, in properties/commands/readers order."""
    expected = {}
    for row in rows:
        check(len(row) == 4 and all(type(v) is int for v in row), "invalid mixture plan")
        clients, *counts = row
        check(clients in SOAK_HOURS and clients not in expected, "invalid or repeated mixture tier")
        check(any(counts) and all(0 <= count <= clients for count in counts), "invalid mixture counts")
        expected[clients] = tuple(counts)
    check(expected.keys() == SOAK_HOURS.keys(), "incomplete mixture plan")
    return expected


def mixture(mix, counts, earliest_send, done, seen, aggregate=None):
    fields(mix, "Collections", "Properties Commands Readers")
    report = {}
    properties, commands, readers = counts
    for name, count in (("Properties", properties), ("Commands", commands)):
        array(mix[name], count)
        durations = {p: Counter() for p in PROTOCOLS}
        for i, r in enumerate(mix[name]):
            fields(r, "Client SentNS DoneNS", "Reference Accepted Replayed Settled")
            check(i == r["Client"] and earliest_send <= r["SentNS"] <= r["DoneNS"] <= done,
                  "mixed operation interval or client")
            check(r["Accepted"] is True and r["Replayed"] is True and r["Settled"] is True,
                  "missing mixed receipt or duplicate handling")
            key = r["Reference"]
            check(type(key) is str and re.fullmatch("[0-9a-f]{32}", key), "invalid or reused operation reference")
            try:
                seen.execute("INSERT INTO operations VALUES (?)", (bytes.fromhex(key),))
            except sqlite3.IntegrityError:
                raise Invalid("invalid or reused operation reference") from None
            durations[PROTOCOLS[i % 3]][ms(r["DoneNS"] - r["SentNS"])] += 1
        if count:
            if aggregate is None:
                report[name.lower()] = {p: summary(values) for p, values in durations.items() if values}
            else:
                for p, values in durations.items():
                    if values:
                        aggregate.setdefault(name.lower(), {}).setdefault(p, Counter()).update(values)
    array(mix["Readers"], readers)
    check(mix["Collections"] == int(readers > 0), "log collection was not coalesced")
    for i, r in enumerate(mix["Readers"]):
        fields(r, "Reader SentNS DoneNS", "Redacted")
        check(i == r["Reader"] and earliest_send <= r["SentNS"] <= r["DoneNS"] <= done and r["Redacted"] is True,
              "invalid log subscription evidence")
    return dict(**report, readers=readers, collections=mix["Collections"])


def normal(stream, mode, seen, earliest=0, profile=None):
    digest = hashlib.sha256()
    m = line(stream, digest)
    goal = manifest(m, mode, mixed=profile is not None)
    check(m["Idle"]["AtMS"] >= earliest, "tier overlap before registration")
    size = goal["clients"]
    terms = [r["LicenseMS"] for r in m["Enrolled"]]
    previous = None
    last = m["Registered"]
    peak = {k: max(v, m["Idle"][k]) for k, v in last.items()}
    all_counts, by_protocol = Counter(), {p: Counter() for p in PROTOCOLS}
    retries = longest_gap = longest_wave = 0
    wave_report = []
    mixed = m["Window"] == "mixed"
    if mixed:
        seen.execute("CREATE TABLE operations(digest BLOB PRIMARY KEY) WITHOUT ROWID")
    aggregate = {}
    body_start = stream.tell()
    for index in range(goal["waves"]):
        # A full 30k mixed wave may contain 30k heartbeats plus three
        # independently counted arrays. Keep the smaller baseline limit.
        w = line(stream, digest, MAX_LINE * (2 if profile is not None else 1))
        fields(w, "Wave WallMS DoneNS Unexpected", "Window Pulses Renewals Ledger Resources" +
               (" Mix" if mixed else ""))
        check(w["Window"] == m["Window"] and w["Wave"] == index and w["Unexpected"] == 0,
              "missing, mixed or failed wave")
        target, done = index * PERIOD, w["DoneNS"]
        check(target <= done < target + PERIOD, "wave did not finish within 60 seconds")
        wall = w["WallMS"] - m["StartMS"]
        check(target // 1_000_000 - CLOCK_TOLERANCE_MS <= wall <= done // 1_000_000 + CLOCK_TOLERANCE_MS,
              "invalid wave wall clock")
        check(last["AtMS"] <= w["WallMS"], "previous snapshot follows wave start")
        # measure() records WallMS before releasing all jobs together. Apply
        # clock tolerance only to that observation, never to the schedule.
        earliest_send = max(target, (wall - CLOCK_TOLERANCE_MS) * 1_000_000)
        longest_wave = max(longest_wave, done - target)
        array(w["Pulses"], size)
        changes, replayed = renewals(w["Renewals"], index, size, earliest_send, done, terms, m["RenewSeconds"], seen)
        if mode != "soak":
            check(all(r["Replays"] == 1 for r in changes.values()), "short replay control missing")
        retries += replayed
        counts = Counter()
        for i, b in enumerate(w["Pulses"]):
            elapsed = beat(b, i, m["StartMS"], earliest_send, done)
            # The renewal and heartbeat can race for the same SQLite writer.
            # Permit either committed term only when the two calls overlap.
            renewal = changes.get(i)
            before = renewal is None or b["SentNS"] <= renewal["DoneNS"]
            after = renewal is not None and b["DoneNS"] >= renewal["SentNS"]
            check((before and b["LicenseMS"] == terms[i]) or (after and b["LicenseMS"] == renewal["AfterMS"]),
                  "unexplained license change")
            counts[elapsed] += 1
            by_protocol[PROTOCOLS[i % 3]][elapsed] += 1
            if previous is None:
                check(b["StartedMS"] == b["RefreshedMS"], "seat existed before first heartbeat")
            else:
                gap = b["DoneNS"] - previous[i]["DoneNS"]
                check(0 < gap < 2 * PERIOD, "heartbeat success gap")
                continuity(previous[i], b)
                longest_gap = max(longest_gap, gap)
        previous = w["Pulses"]
        for i, renewal in changes.items():
            terms[i] = renewal["AfterMS"]
        latency_gate(counts)
        all_counts.update(counts)
        ledger(w["Ledger"], size, size, index * (size // 20), m["RenewSeconds"], m["Ledger"]["Operations"])
        resources(w["Resources"], last, required=mode in ("ladder", "soak"))
        writer_ns = w["Resources"]["WriterWaitNS"] - last["WriterWaitNS"]
        last = w["Resources"]
        check(last["AtMS"] >= w["WallMS"] and last["AtMS"] + CLOCK_TOLERANCE_MS >= m["StartMS"] + done // 1_000_000,
              "resources precede wave")
        for key in peak:
            peak[key] = max(peak[key], last[key])
        if mode != "soak":
            wave_report.append(dict(wave=index, wave_ms=ms(done - target), seats=w["Ledger"]["Seats"],
                                    renewals=len(changes), retries=replayed, writer_wait_ms=ms(writer_ns),
                                    **summary(counts)))
        if mode == "mixed":
            layers = (20 if index >= 1 else 0, 3 if index >= 2 else 0, 5 if index >= 3 else 0)
            wave_report[-1]["mix"] = mixture(w["Mix"], layers, earliest_send, done, seen)
        elif profile is not None:
            mixture(w["Mix"], profile[size], earliest_send, done, seen, aggregate)

    body_bytes = stream.tell() - body_start
    end = line(stream)
    fields(end, "EndMS ElapsedNS Waves Heartbeats Renewals Replays", "Complete SHA256")
    check(end["Complete"] is True and not stream.read(1), "unfinished run or trailing data")
    check(end["SHA256"] == digest.hexdigest(), "raw evidence checksum mismatch")
    check(end["Waves"] == goal["waves"] and end["Heartbeats"] == goal["heartbeats"] and
          end["Renewals"] == goal["renewals"] and end["Replays"] == retries, "completion count mismatch")
    check(done <= end["ElapsedNS"] < done + PERIOD and end["EndMS"] >= last["AtMS"] and
          end["EndMS"] >= m["StartMS"] + goal["seconds"] * 1000 and
          abs(end["EndMS"] - m["StartMS"] - end["ElapsedNS"] // 1_000_000) <= 1000 and
          end["EndMS"] <= time.time_ns() // 1_000_000 + 1000, "accelerated, future or inconsistent clock")
    latency_gate(all_counts)
    idle = m["Idle"]
    config = {k: m[k] for k in ("Mode", "Window", "Build", "Go", "OS", "Arch", "SQLite", "Broker", "Journal",
                                "TLS", "CPUs", "Procs", "Sync", "PeriodSeconds", "LeaseSeconds",
                                "InitialSeconds", "RenewSeconds")}
    if mode == "ladder":
        config["SetupSHA256"] = m["SetupSHA256"]
    result = dict(**goal, build=m["Build"], sha256=end["SHA256"], start_ms=m["StartMS"], end_ms=end["EndMS"],
                  config_sha256=hashlib.sha256(json.dumps(config, sort_keys=True).encode()).hexdigest(),
                  retries=retries, added_seconds=goal["renewals"] * m["RenewSeconds"], unexpected=0,
                  longest_gap_ms=ms(longest_gap), longest_wave_ms=ms(longest_wave), latency=summary(all_counts),
                  protocols={p: dict(clients=sum(h.values()) // goal["waves"], **summary(h))
                             for p, h in by_protocol.items()},
                  registration=summary(Counter(ms(r["DoneNS"] - r["SentNS"]) for r in m["Enrolled"])),
                  registration_writer_wait_ms=ms(m["Registered"]["WriterWaitNS"] - idle["WriterWaitNS"]),
                  peak_rss_bytes=peak["ResidentBytes"], peak_handles=peak["Handles"],
                  peak_heap_bytes=peak["HeapBytes"], peak_log_frames=peak["LogFrames"],
                  peak_checkpointed_frames=peak["Checkpointed"],
                  cpu_ms=(last["CPUUS"] - idle["CPUUS"]) // 1000 if idle["CPUUS"] >= 0 else None,
                  database_growth_bytes=last["DatabaseBytes"] - idle["DatabaseBytes"],
                  peak_wal_bytes=peak["WALBytes"], writer_wait_ms=ms(last["WriterWaitNS"] - idle["WriterWaitNS"]),
                  writer_waits=last["WriterWaits"] - idle["WriterWaits"],
                  reader_wait_ms=ms(last["ReaderWaitNS"] - idle["ReaderWaitNS"]))
    if mode == "short":
        # Linear planning estimates only. Page reuse, retention, checkpoint
        # cadence and longer timestamps can change both figures materially.
        growth = max(0, last["DatabaseBytes"] - m["Registered"]["DatabaseBytes"])
        result["linear_estimates"] = []
        for n in SOAK_HOURS:
            target = plan(n, "soak")["heartbeats"]
            result["linear_estimates"].append(dict(clients=n, wave_json_bytes=body_bytes * target // goal["heartbeats"],
                                                   database_bytes=growth * target // goal["heartbeats"]))
    if mode == "ladder":
        result.update(setup_sha256=m["SetupSHA256"], issuance_batches=m["Ledger"]["Operations"])
    if wave_report:
        result["by_wave"] = wave_report
    if mode == "soak":
        environment = {k: v for k, v in config.items() if k != "Window"}
        result["environment_sha256"] = hashlib.sha256(json.dumps(environment, sort_keys=True).encode()).hexdigest()
        result["idle_ms"] = idle["AtMS"]
    if profile is not None:
        p, c, r = profile[size]
        result["mixture"] = dict(per_wave=dict(properties=p, commands=c, readers=r),
                                 subscriptions=r * goal["waves"], collections=int(r > 0) * goal["waves"],
                                 operations={k: {proto: summary(h) for proto, h in group.items()}
                                             for k, group in aggregate.items()})
    return result, m["RenewSeconds"], terms, previous


def stored_leases(window, previous):
    # After restart the ledger must be observed before any reconnect.
    # Merely counting seats after the next pulse cannot detect their loss.
    taken = window["StoredNS"]
    check(0 < taken < window["RestoredNS"], "missing pre-reconnect observation")
    array(window["Stored"], len(previous))
    at = window["StartMS"] + taken // 1_000_000
    for old, stored in zip(previous, window["Stored"]):
        fields(stored, "Client StartedMS RefreshedMS ExpiresMS")
        check(all(value == old[key] for key, value in stored.items()) and
              old["RefreshedMS"] <= window["StartMS"] <= at < old["ExpiresMS"],
              "stored lease changed or expired")
    return taken


def controls(stream, result, seconds, terms, previous, *, ladder=False):
    digest = hashlib.sha256() if ladder else None
    row = line(stream, digest)
    fields(row, "Clients Denied", "NormalSHA256 Recovery Competition HotLedger Complete")
    size = result["clients"]
    check(row["Complete"] is True and not stream.read(1) and row["NormalSHA256"] == result["sha256"] and
          row["Clients"] == size and row["Denied"] == 3, "incomplete or unrelated controls")
    array(row["Recovery"], 2)
    last = result["end_ms"]
    summary_rows = {}
    for r, window in zip(row["Recovery"], ("broker", "host-restart" if ladder else "gateway-reopen")):
        fields(r, "StartMS RestoredNS Affected Unexpected" + (" StoredNS" if ladder else ""),
               "Window Persistent After Pulses" + (" Stored" if ladder else ""))
        check(r["Window"] == window and r["StartMS"] >= last and r["Unexpected"] == 0,
              "missing or overlapping recovery window")
        check(r["StartMS"] < min(b["ExpiresMS"] for b in previous), "pre-outage leases already expired")
        affected = size // 3 if window == "broker" else size
        check(r["Affected"] == affected and 0 < r["RestoredNS"] <= PERIOD, "recovery limit or client count")
        for phase in ("Persistent", "After"):
            ledger(r[phase], size, size, result["renewals"], seconds, result.get("issuance_batches", 1))
        earliest = stored_leases(r, previous) if ladder else 0
        array(r["Pulses"], size)
        for i, b in enumerate(r["Pulses"]):
            beat(b, i, r["StartMS"], earliest, r["RestoredNS"])
            check(b["LicenseMS"] == terms[i], "license term changed on recovery")
            if window == "broker" and i % 3 != 2:
                continuity(previous[i], b)
            else:
                # The persistent ledger was read before a fresh Connect.
                # Re-proving identity invalidates the old session. Its first
                # heartbeat must now take a seat for the new generation.
                check(r["StartMS"] <= b["StartedMS"] == b["RefreshedMS"], "missing first lease after reconnect")
        previous = r["Pulses"]
        last = r["StartMS"] + (ms(r["RestoredNS"]) if ladder else r["RestoredNS"] // 1_000_000)
        check(last <= time.time_ns() // 1_000_000 + 1000, "future recovery observation")
        summary_rows[window] = dict(affected=affected, recovered_ms=ms(r["RestoredNS"]),
                                    persistent_seats=size, restored_seats=size)
    array(row["Competition"], 3)
    check(row["Competition"].count("accepted") == 2 and row["Competition"].count("quota") == 1,
          "expected quota denial missing")
    ledger(row["HotLedger"], 3, 2, 0, seconds)
    result["controls"] = dict(recovery=summary_rows, foreign_denials=row["Denied"], quota_denials=1,
                              hot_bindings=3, hot_seats=2)
    if ladder:
        result["controls"].update(sha256=digest.hexdigest(), end_ms=last)
    return last


def restart_holders(row, expected_term, previous=None):
    check(row["Denied"] == ["seat_quota", "business_denied"], "third client was not refused")
    array(row["Holders"], 2)
    refs = set()
    lower = row["Reconnected"][-1]["DoneNS"] if previous else 0
    done = row["RestoredNS"] if previous else row["DoneNS"]
    for j, holder in enumerate(row["Holders"]):
        fields(holder, "AuthorizedNS", "Reference Beat Authorized")
        ref, b = holder["Reference"], holder["Beat"]
        check(type(ref) is str and re.fullmatch("[0-9a-f]{32}", ref) and ref not in refs,
              "invalid or duplicate holder")
        refs.add(ref)
        beat(b, j + 1, row["StartMS"], lower, done)
        lower = holder["AuthorizedNS"]
        check(b["DoneNS"] <= lower <= done and b["LicenseMS"] == expected_term and
              holder["Authorized"] is True, "invalid holder entitlement")
        if previous is not None:
            old = previous[j]
            check(ref == old["Reference"], "holder replaced on restart")
            stored = row["Stored"][j]
            fields(stored, "StartedMS RefreshedMS ExpiresMS", "Reference")
            check(stored["Reference"] == ref and all(stored[k] == old["Beat"][k]
                  for k in ("StartedMS", "RefreshedMS", "ExpiresMS")), "stored lease changed")
            check(old["Beat"]["RefreshedMS"] <= row["StartMS"] and
                  row["StartMS"] + row["QuotaNS"] // 1_000_000 < stored["ExpiresMS"], "expired stored lease")
            check(b["RefreshedMS"] <= row["EndMS"] < b["ExpiresMS"], "expired recovered lease")
            if row["Window"] == "broker" and j == 0:
                continuity(old["Beat"], b)
                continue
        check(row["StartMS"] <= b["StartedMS"] == b["RefreshedMS"], "invalid first heartbeat")
    if previous is not None:
        check(lower == done, "recovery ends outside last authorization")


def restart(stream):
    """Verify the independent three-client process test, never a soak tier."""
    digest = hashlib.sha256()
    base = line(stream, digest)
    fields(base, "StartMS DoneNS LicenseMS Revision Bindings Seats",
           "Format Build Go OS Arch Broker TLS Protocols Holders Denied Renewal")
    build_identity(base, ("Go", "OS", "Arch", "Broker"))
    check(base["Format"] == "matrestra-restart-v1" and base["TLS"] == "1.3" and
          base["Protocols"] == list(PROTOCOLS) and base["Bindings"] == 3 and base["Seats"] == 0 and
          base["StartMS"] > 0 and base["DoneNS"] > 0 and base["Revision"] > 0, "invalid restart baseline")
    restart_holders(base, base["LicenseMS"])
    original = base["Renewal"]
    fields(original, "Revision LicenseMS Conflict", "Repeated Request")
    check(type(original["Request"]) is str and re.fullmatch("[0-9a-f]{32}", original["Request"]) and
          original["Repeated"] is False and original["Conflict"] == 0 and
          original["Revision"] == base["Revision"] + 1 and original["LicenseMS"] == base["LicenseMS"] + 60_000,
          "invalid original renewal")
    measured = base["DoneNS"]
    last = base["StartMS"] + measured // 1_000_000
    previous = base["Holders"]
    windows = {}
    for target, clients in (("host", [0, 1, 2]), ("broker", [2])):
        w = line(stream, digest)
        fields(w, "StartMS StoppedNS SubscribedNS CheckedNS QuotaNS RestoredNS EndMS ExitCode Bindings Seats",
               "Window Reconnected Stored Renewal Denied Holders")
        array(w["Reconnected"], len(clients))
        check(w["Window"] == target and w["ExitCode"] == 0, "wrong process or unsuccessful exit")
        check(last <= w["StartMS"] and 0 < w["StoppedNS"] <= w["SubscribedNS"] <= w["CheckedNS"] <=
              w["QuotaNS"] <= w["RestoredNS"] <= PERIOD and
              w["StartMS"] + w["RestoredNS"] // 1_000_000 <= w["EndMS"], "invalid restart timeline")
        ready = w["CheckedNS"]
        for c, i in zip(w["Reconnected"], clients):
            fields(c, "Client SentNS DoneNS")
            check(c["Client"] == i and ready <= c["SentNS"] <= c["DoneNS"] <= w["RestoredNS"],
                  "wrong client or reconnect interval")
            check(c["DoneNS"] <= w["QuotaNS"] if i == 0 else c["SentNS"] >= w["QuotaNS"],
                  "quota not checked before holder reconnect")
            ready = c["DoneNS"]
        check(w["Bindings"] == 3 and w["Seats"] == 2, "wrong post-restart occupancy")
        array(w["Stored"], 2)
        restart_holders(w, original["LicenseMS"], previous)
        receipt = w["Renewal"]
        fields(receipt, "Revision LicenseMS Conflict", "Repeated Request")
        check(receipt["Repeated"] is True and receipt == dict(original, Repeated=True, Conflict=409),
              "renewal replay or changed-request rejection mismatch")
        windows[target] = dict(affected=len(clients), recovered_ms=ms(w["RestoredNS"]),
                               persistent_seats=len(w["Stored"]), restored_seats=w["Seats"])
        measured += w["RestoredNS"]
        previous, last = w["Holders"], w["EndMS"]
    end = line(stream)
    fields(end, "EndMS ElapsedNS", "Complete Ledger SHA256")
    check(end["Complete"] is True and not stream.read(1) and end["SHA256"] == digest.hexdigest(),
          "incomplete restart evidence or checksum mismatch")
    check(measured <= end["ElapsedNS"] and last <= end["EndMS"] <= time.time_ns() // 1_000_000 + 1000 and
          end["EndMS"] < min(h["Beat"]["ExpiresMS"] for h in previous) and
          abs(end["EndMS"] - base["StartMS"] - end["ElapsedNS"] // 1_000_000) <= 1000,
          "inconsistent restart completion time")
    ledger(end["Ledger"], 3, 2, 1, 60)
    return dict(mode="restart", evidence="loopback-process-only", deployment_approved=False,
                build=base["Build"], sha256=end["SHA256"], start_ms=base["StartMS"], end_ms=end["EndMS"],
                recovery=windows, renewals=1, added_seconds=60, replays=2, changed_request_conflicts=2)


def verify(directory, mode, profile=None, *, through=None):
    check(through is None or mode == "ladder" and through in LADDER, "unexpected ladder limit")
    if profile is not None:
        check(mode == "soak", "custom mixture requires a soak")
        profile = workload([(n, *counts) for n, counts in profile.items()])
    window = "mixed" if mode == "mixed" or profile is not None else "normal"
    if mode == "short":
        sizes = [n for n in STEPS if (directory / f"normal-{n}.jsonl").exists()]
        check(sizes and tuple(sizes) == STEPS[:len(sizes)], "missing lower tier")
    elif mode == "ladder":
        sizes = [n for n in LADDER if through is None or n <= through]
    elif mode == "mixed":
        sizes = [20]
    else:
        check(mode == "soak", "unknown mode")
        sizes = list(SOAK_HOURS)
    expected = {f"{window}-{n}.jsonl" for n in sizes}
    if mode in ("short", "ladder"):
        expected.update(f"controls-{n}.json" for n in sizes)
    check({p.name for p in directory.iterdir()} == expected, "missing or extra evidence file")
    reports = []
    last = 0
    for n in sizes:
        # A temporary on-disk index keeps 2,160,000 business references
        # distinct without retaining the individual heartbeats in memory.
        with closing(sqlite3.connect("")) as seen:
            seen.execute("CREATE TABLE requests(digest BLOB PRIMARY KEY) WITHOUT ROWID")
            with (directory / f"{window}-{n}.jsonl").open("rb") as stream:
                result, seconds, terms, previous = normal(stream, mode, seen, last, profile)
        check(n == result["clients"], "tier mismatch")
        if reports:
            check(result["config_sha256"] == reports[-1]["config_sha256"], "mixed binaries or configurations")
        last = result["end_ms"]
        if mode in ("short", "ladder"):
            with (directory / f"controls-{n}.json").open("rb") as stream:
                last = controls(stream, result, seconds, terms, previous, ladder=mode == "ladder")
        reports.append(result)
    if mode == "ladder":
        return dict(mode=mode, evidence="authorization-ladder-only", deployment_approved=False,
                    checked_through=sizes[-1], complete=sizes[-1] == LADDER[-1], reports=reports)
    if profile is not None:
        return dict(mode="soak-mixed", evidence="mixed-windows-only", deployment_approved=False, reports=reports)
    return dict(mode=mode, evidence="normal-windows-only" if mode == "soak" else "short-only",
                deployment_approved=False, reports=reports)


def combined(normal_windows, mixed_windows):
    """Compare verified, separate real-time windows. Never issue a deployment decision."""
    check(normal_windows["evidence"] == "normal-windows-only" and
          mixed_windows["evidence"] == "mixed-windows-only", "wrong comparison evidence")
    for windows in (normal_windows, mixed_windows):
        check([r["clients"] for r in windows["reports"]] == list(SOAK_HOURS), "missing comparison tier")
    normal_rows, mixed_rows = normal_windows["reports"], mixed_windows["reports"]
    for baseline, mixed in zip(normal_rows, mixed_rows):
        check(baseline["environment_sha256"] == mixed["environment_sha256"], "different soak environments")
        check(baseline["end_ms"] <= mixed["idle_ms"], "mixture started before baseline finished")
    last = 0
    for row in sorted(normal_rows + mixed_rows, key=lambda r: r["idle_ms"]):
        check(row["idle_ms"] >= last, "overlapping soak windows")
        last = row["end_ms"]
    return dict(mode="soak-comparison", evidence="normal-and-mixed-windows-only",
                deployment_approved=False, normal=normal_rows, mixed=mixed_rows)


def budget(directory, target, reserve=0):
    """Estimate space for keeping both baseline tiers. Never create a file on target."""
    check(type(reserve) is int and reserve >= 0, "invalid reserve")
    reports = verify(directory, "short")["reports"]
    check(tuple(r["clients"] for r in reports) == STEPS, "budget requires the complete short ladder")
    check(target.is_dir(), "budget target must be an existing directory")
    free = shutil.disk_usage(target).free
    tiers = []
    for row in reports[-1]["linear_estimates"]:
        required = row["wave_json_bytes"] + row["database_bytes"]
        tiers.append(dict(**row, estimated_bytes=required, shortfall_bytes=max(0, required + reserve - free)))
    total = sum(row["estimated_bytes"] for row in tiers)
    return dict(mode="budget", evidence="linear-estimate-only", deployment_approved=False,
                source_clients=reports[-1]["clients"], source_sha256=reports[-1]["sha256"],
                build=reports[-1]["build"], tiers=tiers, estimated_bytes=total,
                reserve_bytes=reserve, available_bytes=free, shortfall_bytes=max(0, total + reserve - free))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    choice = parser.add_mutually_exclusive_group(required=True)
    choice.add_argument("--short", type=Path, metavar="DIR", help="verify the isolated local sample directory")
    choice.add_argument("--mixed", type=Path, metavar="DIR", help="verify the independent four-wave local mixture")
    choice.add_argument("--restart", type=Path, metavar="FILE", help="verify a three-client process restart record")
    choice.add_argument("--ladder", type=Path, metavar="DIR", help="verify independent 100 and 1000 client evidence")
    parser.add_argument("--through", type=int, choices=LADDER, help="stop at the indicated independent tier")
    choice.add_argument("--soak", type=Path, metavar="DIR", help="require both full real-time normal windows")
    choice.add_argument("--soak-mixed", type=Path, metavar="DIR", help="verify both independent real-time mixtures")
    parser.add_argument("--mix-counts", type=int, nargs=4, action="append",
                        metavar=("CLIENTS", "PROPERTIES", "COMMANDS", "READERS"),
                        help="expected mixed operations in every wave, once per tier")
    parser.add_argument("--baseline", type=Path, metavar="DIR", help="also verify matching, earlier normal windows")
    choice.add_argument("--plan", action="store_true", help="show target counts without accepting evidence")
    choice.add_argument("--budget", type=Path, nargs=2, metavar=("SHORT_DIR", "TARGET"),
                        help="verify all short tiers and estimate disk space to retain both normal windows")
    parser.add_argument("--reserve-bytes", type=int, help="additional space to leave free on the budget target")
    args = parser.parse_args()
    if args.through is not None and not args.ladder:
        parser.error("--through requires --ladder")
    if args.reserve_bytes is not None and not args.budget:
        parser.error("--reserve-bytes requires --budget")
    if (args.mix_counts or args.baseline) and not args.soak_mixed:
        parser.error("--mix-counts and --baseline require --soak-mixed")
    try:
        if args.plan:
            report = dict(evidence="none", targets=[plan(n, "soak") for n in SOAK_HOURS])
        elif args.budget:
            report = budget(*args.budget, reserve=args.reserve_bytes or 0)
        elif args.ladder:
            report = verify(args.ladder, "ladder", through=args.through)
        elif args.soak_mixed:
            profile = workload(args.mix_counts or [])
            baseline = verify(args.baseline, "soak") if args.baseline else None
            report = verify(args.soak_mixed, "soak", profile)
            if baseline:
                report = combined(baseline, report)
        elif args.restart:
            with args.restart.open("rb") as stream:
                report = restart(stream)
        else:
            mode = "short" if args.short else "mixed" if args.mixed else "soak"
            report = verify(getattr(args, mode), mode)
    except Invalid as error:
        print("capacity evidence rejected:", error, file=sys.stderr)
        return 1
    except (OSError, ValueError, sqlite3.Error):
        print("capacity evidence unreadable", file=sys.stderr)
        return 1
    print(json.dumps(report, indent=2))
    return 3 if args.budget and report["shortfall_bytes"] else 0


if __name__ == "__main__":
    sys.exit(main())
