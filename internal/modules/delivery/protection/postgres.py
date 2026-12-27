"""Matrestra's fixed PostgreSQL SSH protocol. Parameters arrive on stdin."""
import hashlib
import json
import os
import re
import stat
import struct
import subprocess
import sys
import tempfile

stream = sys.stdin.buffer


def require(ok, status):
    if not ok:
        raise SystemExit(status)


def exact(n):
    data = stream.read(n)
    require(len(data) == n, 33)
    return data


def machine():
    with open("/etc/machine-id", "rb") as src:
        value = src.read(128).strip()
    require(re.fullmatch(rb"[0-9a-f]{32}", value) and int(value, 16), 31)
    return hashlib.sha256(value).hexdigest()


def receive(file):
    digest = hashlib.sha256()
    while True:
        n, = struct.unpack(">I", exact(4))
        if not n:
            break
        require(n <= 65536, 33)
        block = exact(n)
        file.write(block)
        digest.update(block)
    require(file.tell() > 0 and exact(32) == digest.digest(), 33)
    file.flush()
    return {"size": file.tell(), "digest": digest.hexdigest()}


def storage(q):
    folder = q["directory"]
    require(os.path.isabs(folder) and os.path.realpath(folder) == folder and folder != "/", 32)
    folder_fd = os.open(folder, os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY)
    info = os.fstat(folder_fd)
    require(info.st_uid == os.geteuid() and info.st_mode & 0o077 == 0, 32)
    name = "mx-" + q["id"] + ".dump"
    if q["action"] == "save":
        # Publish only after the producer exited cleanly and sent its checksum.
        tmp = "." + name + "." + os.urandom(16).hex()
        fd = os.open(tmp, os.O_WRONLY | os.O_EXCL | os.O_CREAT | os.O_NOFOLLOW, 0o600, dir_fd=folder_fd)
        try:
            with os.fdopen(fd, "wb") as out:
                result = receive(out)
                os.fsync(out.fileno())
            os.link(tmp, name, src_dir_fd=folder_fd, dst_dir_fd=folder_fd, follow_symlinks=False)
            os.fsync(folder_fd)
            return result
        finally:
            os.unlink(tmp, dir_fd=folder_fd)
    fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=folder_fd)
    with os.fdopen(fd, "rb") as src:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and info.st_uid == os.geteuid() and info.st_nlink == 1 and
                info.st_mode & 0o077 == 0 and info.st_size == q["size"], 33)
        digest = hashlib.sha256()
        while True:
            block = src.read(65536)
            if not block:
                break
            digest.update(block)
            if q["action"] == "load":
                sys.stdout.buffer.write(block)
        require(digest.hexdigest() == q["digest"], 33)
        if q["action"] == "remove":
            require(os.path.samestat(os.stat(name, dir_fd=folder_fd, follow_symlinks=False), info), 33)
            os.unlink(name, dir_fd=folder_fd)
            os.fsync(folder_fd)
            return {"digest": digest.hexdigest(), "size": info.st_size}


def database(q, folder):
    password = exact(q["length"])
    require(password and not re.search(rb"[\r\n\x00]", password), 34)
    path = os.path.join(folder, "pgpass")
    with open(path, "xb") as f:
        f.write(b"127.0.0.1:*:*:*:" + password.replace(b"\\", b"\\\\").replace(b":", b"\\:") + b"\n")
    env = {"PATH": "/usr/local/bin:/usr/bin:/bin", "PGHOST": "127.0.0.1", "PGPORT": str(q["port"]),
           "PGUSER": q["user"], "PGPASSFILE": path, "PGCONNECT_TIMEOUT": "10", "LC_ALL": "C"}
    admin = q["database"]

    def run(args, db, output=subprocess.PIPE, readonly=False):
        with_env = dict(env, PGDATABASE=db)
        if readonly:
            with_env["PGOPTIONS"] = "-c default_transaction_read_only=on -c search_path=pg_catalog"
            if args[0] == "psql":
                with_env["PGOPTIONS"] += " -c statement_timeout=30000"
        result = subprocess.run(args, env=with_env, stdin=subprocess.DEVNULL, stdout=output,
                                stderr=subprocess.DEVNULL, check=True)
        if output == subprocess.PIPE:
            return result.stdout.decode().strip()

    def sql(db, statement, write=False):
        return run(["psql", "-X", "-w", "-qAt", "-v", "ON_ERROR_STOP=1", "-c", statement],
                   db, readonly=not write)

    def cluster(db):
        value = sql(db, "SELECT system_identifier FROM pg_catalog.pg_control_system()")
        require(re.fullmatch("[0-9]{1,20}", value), 31)
        return value

    current = cluster(admin)
    if q["action"] == "inspect":
        return {"system": current}

    dump = q["action"] == "dump"
    version = int(sql(admin, "SHOW server_version_num")) // 10000
    tool = "pg_dump" if dump else "pg_restore"
    match = re.search(r"PostgreSQL\) (\d+)", run([tool, "--version"], admin))
    require(match and int(match.group(1)) == version, 35)
    if dump:
        require(q["system"] == current, 31)
        run(["pg_dump", "-w", "--format=custom", "--no-owner", "--no-privileges"], admin,
            sys.stdout.buffer, readonly=True)
        return

    # Recovery is restricted to a separate instance, an unprivileged role and a
    # brand new database. An existing database is never reused, restored or dropped.
    require(q["action"] == "verify" and current not in (q["system"], q["original"]), 31)
    safe = sql(admin, """SELECT rolcreatedb AND NOT rolsuper AND NOT rolcreaterole
      AND NOT rolreplication AND NOT rolbypassrls
      AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members WHERE member = r.oid)
      FROM pg_catalog.pg_roles r WHERE rolname = current_user""")
    require(safe == "t", 31)
    archive = os.path.join(folder, "backup.dump")
    with open(archive, "xb") as dest:
        result = receive(dest)
    require(result["size"] == q["size"] and result["digest"] == q["digest"], 33)
    run(["pg_restore", "--list", archive], admin, subprocess.DEVNULL)
    name = "mx_verify_" + q["id"].lower()
    check_oid = "SELECT oid FROM pg_catalog.pg_database WHERE datname = '" + name + "'"
    require(cluster(admin) == current, 31)
    sql(admin, "CREATE DATABASE " + name + " TEMPLATE template0", True)
    oid = None
    try:
        oid = sql(admin, check_oid)
        require(oid.isdigit() and cluster(name) == current, 31)
        sql(admin, "REVOKE CONNECT ON DATABASE " + name + " FROM PUBLIC", True)
        require(sql(name, """SELECT NOT EXISTS (SELECT 1 FROM pg_catalog.pg_class
            WHERE relnamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace,
            'pg_toast'::regnamespace))""") == "t", 31)
        require(oid == sql(admin, check_oid), 31)
        run(["pg_restore", "-w", "--single-transaction", "--exit-on-error", "--no-owner",
             "--no-privileges", "--no-tablespaces", "--no-subscriptions", "--no-publications",
             "--dbname", name, archive], name, subprocess.DEVNULL)
        if q.get("table"):
            for key in ("schema", "table"):
                require(re.fullmatch("[a-zA-Z_][a-zA-Z_0-9]{0,62}", q[key]), 36)
            table = '"' + q["schema"] + '"."' + q["table"] + '"'
            try:
                found = sql(name, "SELECT EXISTS(SELECT 1 FROM " + table + ")")
                require(found == "t" or (not q.get("rows") and found == "f"), 36)
            except subprocess.SubprocessError:
                raise SystemExit(36)
        else:
            require(sql(name, "SELECT 1") == "1", 36)
        return result
    finally:
        try:
            require(oid and oid.isdigit() and current == cluster(admin) and oid == sql(admin, check_oid), 37)
            sql(admin, "DROP DATABASE " + name, True)
        except (OSError, subprocess.SubprocessError):
            raise SystemExit(37)


def main():
    os.umask(0o077)
    q = json.loads(stream.readline(16384))
    host = machine()
    if q["action"] == "identity":
        return {"host": host}
    require(host == q["host"], 31)
    require(re.fullmatch("[A-Z2-7]{26}", q["id"]), 31)
    if q["action"] in ("save", "load", "remove"):
        return storage(q)
    require(q["action"] in ("inspect", "dump", "verify"), 31)
    with tempfile.TemporaryDirectory(prefix="mx-pg-") as folder:
        return database(q, folder)


if __name__ == "__main__":
    try:
        reply = main()
        if reply is not None:
            print(json.dumps(reply), flush=True)
    except (KeyError, OSError, ValueError, subprocess.SubprocessError):
        raise SystemExit(34)
