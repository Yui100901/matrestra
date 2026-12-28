"""Run locally with python -B postgres_test.py. No database is contacted."""
import hashlib
import io
import os
import struct
import subprocess
import tempfile
import unittest
from types import SimpleNamespace
from unittest.mock import patch

import postgres as pg


class Restore(unittest.TestCase):
    def setUp(self):
        self.calls = []
        self.cluster = "901"
        self.empty = True
        self.allow = True
        self.rows = True
        self.replaced = False
        self.failure = None
        self.archive = b"PGDMP-test"
        self.secret = b"test:pass\\word"
        self.query = dict(action="verify", database="postgres", port=5432, user="check",
                          id="A" * 26, length=len(self.secret), system="811", original="812",
                          table="orders", schema="public", rows=True, size=len(self.archive),
                          digest=hashlib.sha256(self.archive).hexdigest())

    def run_pg(self, args, env, **kw):
        self.calls.append(args)
        self.assertNotIn("PGPASSWORD", env)
        self.assertNotIn("test:pass", str((args, env)))
        with open(env["PGPASSFILE"], "rb") as f:
            self.assertEqual(f.read(), b"127.0.0.1:*:*:*:test\\:pass\\\\word\n")
        if args[0] == "pg_restore":
            if "--version" in args:
                return SimpleNamespace(stdout=b"pg_restore (PostgreSQL) 16.6\n")
            if "--list" not in args:
                self.assertIn("--single-transaction", args)
                self.assertIn("--exit-on-error", args)
                self.assertEqual(env["PGDATABASE"], "mx_verify_" + "a" * 26)
                if self.failure == "restore":
                    raise subprocess.CalledProcessError(1, args)
            return
        sql = args[-1]
        value = ""
        if "pg_control_system()" in sql:
            value = self.cluster
        elif sql.startswith("SHOW server"):
            value = "160006"
        elif "rolcreatedb" in sql:
            value = "t" if self.allow else "f"
        elif sql.startswith("CREATE DATABASE"):
            if self.failure == "create":
                raise subprocess.CalledProcessError(1, args)
        elif "SELECT oid" in sql:
            value = "43" if self.replaced else "42"
        elif "pg_class" in sql:
            value = "t" if self.empty else "f"
        elif '"public"."orders"' in sql:
            self.assertIn("default_transaction_read_only=on", env["PGOPTIONS"])
            value = "t" if self.rows else "f"
            self.replaced = self.failure == "swap"
        return SimpleNamespace(stdout=value.encode())

    def attempt(self):
        data = (self.secret + struct.pack(">I", len(self.archive)) + self.archive +
                b"\0" * 4 + hashlib.sha256(self.archive).digest())
        with patch.object(pg, "stream", io.BytesIO(data)), patch.object(pg.subprocess, "run", self.run_pg):
            with tempfile.TemporaryDirectory() as folder:
                return pg.database(self.query, folder)

    def count(self, prefix):
        return sum(args[-1].startswith(prefix) for args in self.calls)

    def restored(self):
        return any("--single-transaction" in args for args in self.calls)

    def test_isolation(self):
        for self.cluster in ("811", "812"):
            with self.assertRaises(SystemExit):
                self.attempt()
        self.cluster, self.allow = "901", False
        with self.assertRaises(SystemExit):
            self.attempt()
        self.assertEqual(self.count("CREATE DATABASE"), 0)

    def test_digest(self):
        self.query["digest"] = "0" * 64
        with self.assertRaises(SystemExit):
            self.attempt()
        self.assertEqual(self.count("CREATE DATABASE"), 0)

    def test_existing_database(self):
        self.failure = "create"
        with self.assertRaises(subprocess.CalledProcessError):
            self.attempt()
        self.assertFalse(self.restored())
        self.assertEqual(self.count("DROP DATABASE"), 0)

    def test_not_empty(self):
        self.empty = False
        with self.assertRaises(SystemExit):
            self.attempt()
        self.assertFalse(self.restored())

    def test_changed_database_never_dropped(self):
        self.failure = "swap"
        with self.assertRaises(SystemExit) as err:
            self.attempt()
        self.assertEqual(err.exception.code, 37)
        self.assertEqual(self.count("DROP DATABASE"), 0)

    def test_failure_stops_before_checks(self):
        self.failure = "restore"
        with self.assertRaises(subprocess.CalledProcessError):
            self.attempt()
        self.assertFalse(any('"orders"' in args[-1] for args in self.calls))
        self.assertEqual(self.count("DROP DATABASE"), 1)

    def test_table_validation(self):
        self.rows = False
        with self.assertRaises(SystemExit) as err:
            self.attempt()
        self.assertEqual(err.exception.code, 36)
        self.assertEqual(self.count("DROP DATABASE"), 1)

    def test_success(self):
        self.assertEqual(self.attempt()["digest"], self.query["digest"])
        self.assertTrue(self.restored())
        self.assertEqual(self.count("CREATE DATABASE"), 1)
        self.assertEqual(self.count("DROP DATABASE"), 1)

    @unittest.skipUnless(os.name == "posix", "requires Linux directory descriptors")
    def test_storage(self):
        with tempfile.TemporaryDirectory() as folder:
            msg = dict(action="save", directory=os.path.realpath(folder), id="A" * 26)
            data = (struct.pack(">I", len(self.archive)) + self.archive +
                    b"\0" * 4 + hashlib.sha256(self.archive).digest())
            with patch.object(pg, "stream", io.BytesIO(data)):
                meta = pg.storage(msg)
            with patch.object(pg, "stream", io.BytesIO(data)), self.assertRaises(FileExistsError):
                pg.storage(msg)
            with self.assertRaises(SystemExit):
                pg.storage(dict(msg, action="remove", size=len(self.archive), digest="0" * 64))
            pg.storage(dict(msg, action="remove", **meta))
            self.assertEqual(os.listdir(folder), [])


if __name__ == "__main__":
    unittest.main()
