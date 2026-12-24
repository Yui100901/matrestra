"""Operate only the disposable, internal B1 rehearsal described in docs."""
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import time
from datetime import datetime, timezone

import requests

ROOT = Path.cwd()
FIXTURES = Path(__file__).resolve().parent
LAB = os.environ["LAB"]
JOBS = ("site-check", "catalog-package")
PARAMS = {"FLAVOR": "canary", "VERBOSE": "true"}
EXPECTED = {JOBS[0]: b"<title>site-ready</title>\n", JOBS[1]: b"A catalog-ready canary true\n"}


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def read(name):
    return (ROOT / name).read_text().strip()


def record(action, **values):
    item = {"utc": datetime.now(timezone.utc).isoformat(timespec="milliseconds"), "action": action, **values}
    with (ROOT / "pilot.jsonl").open("a") as stream:
        stream.write(json.dumps(item) + "\n")
    print(json.dumps(item), flush=True)


def run(*args, cwd=ROOT, data=None, env=None):
    r = subprocess.run(args, input=data, cwd=cwd, env=env, capture_output=True, timeout=35)
    require(r.returncode == 0, args[0] + " operation failed at " + args[1])
    return r.stdout


def address(key):
    name = LAB + "-" + key
    v = json.loads(run("docker", "inspect", name))[0]
    require(v["Config"]["Labels"].get("matrestra.p4") == "fixture", "unmanaged container")
    require(list(v["NetworkSettings"]["Networks"]) == [LAB] and not v["HostConfig"]["PortBindings"], "exposed endpoint")
    return v["NetworkSettings"]["Networks"][LAB]["IPAddress"]


def check_isolation(provision=False):
    require(re.fullmatch("matrestra-p4-[a-z0-9]+", LAB) and ROOT.name.lower() == LAB, "wrong fixture")
    net = json.loads(run("docker", "network", "inspect", LAB))[0]
    require(net["Internal"] and net["IPAM"]["Config"][0]["Gateway"] == read("bridge"), "wrong network")
    if not provision:
        require(read("jenkins.url") == "http://" + address("jenkins") + ":8080", "wrong Jenkins")
    require(read("git.url") == "http://" + address("gitea") + ":3000", "wrong Gitea")
    for key in ("test", "build", "prod1", "prod2"):
        require(read(key + ".addr") == address(key) + ":22", "wrong SSH target")


def target(*args, data=None):
    return run("docker", "exec", "-i", LAB + "-test", *args, data=data)


def service():
    name = read("service")
    require(re.fullmatch(r"pilot[a-z0-9]{12}", name), "unexpected service name")
    return "/srv/bridge/" + name


def gate(owner):
    require(owner in ("root", "legacy", "ci"), "invalid writer")
    path = service()
    target("chown", owner + ":" + owner, path)
    target("chmod", "700", path)
    for user in ("legacy", "ci"):
        r = subprocess.run(["docker", "exec", "-u", user, LAB + "-test", "test", "-w", path], timeout=10)
        require(r.returncode == (0 if owner == user else 1), "incorrect write rights")
        if owner != user:
            probe = subprocess.run(["docker", "exec", "-u", user, LAB + "-test",
                                    "touch", path + "/.probe"], capture_output=True, timeout=10)
            require(probe.returncode == 1 and b"Permission denied" in probe.stderr, "unfenced writer")
    record("gate", writer="none" if owner == "root" else owner, legacy=owner == "legacy", matrestra=owner == "ci")


def live(writer, version, switch=False):
    # Only the fixture operator can change this reader. Writers own the
    # service directory in turn and have no write access to its parent.
    require(writer in ("legacy", "current") and version in ("A", "B"), "unknown reader")
    path = service() + "-" + "reader"
    expected = service() + "/" + writer
    if switch:
        require(target("stat", "-c", "%U %a", service()).strip() == b"root 700", "live switch while writable")
        target("ln", "-s", expected, path + ".next")
        target("mv", "-T", path + ".next", path)
    require(target("readlink", path).decode().strip() == expected, "wrong source selected")
    payload = target("cat", path)
    require(payload == EXPECTED[JOBS[1]].replace(b"A ", version.encode() + b" "), "unexpected live content")
    record("reader", source=writer, version=version, digest=hashlib.sha256(payload).hexdigest())


def git(repo, *args):
    env = {"PATH": os.environ["PATH"], "HOME": str(ROOT), "GIT_CONFIG_NOSYSTEM": "1",
           "GIT_CONFIG_GLOBAL": os.devnull, "GIT_TERMINAL_PROMPT": "0", "LC_ALL": "C",
           "GIT_ASKPASS": str(ROOT / "p4-askpass"), "MATRESTRA_P4_FIXTURE": str(ROOT)}
    return run("git", "-c", "user.name=pilot", "-c", "user.email=pilot@example.test", *args,
               cwd=repo, env=env).decode().strip()


def source(job, version):
    require(job in JOBS and version in ("A", "B"), "unknown sample")
    path = ROOT / job
    if not path.exists():
        git(ROOT, "clone", "-q", read("git.url") + "/drill/" + job + ".git", job)
        git(path, "checkout", "-B", "main")
    identity = "site" if job == JOBS[0] else "catalog"
    (path / "build.sh").write_bytes((FIXTURES / (identity + ".sh")).read_bytes())
    (path / ("title" if job == JOBS[0] else "version")).write_text("site-ready" if job == JOBS[0] else version)
    (path / "trace").write_text(secrets.token_hex(10))
    git(path, "add", "trace", "build.sh", "title" if job == JOBS[0] else "version")
    git(path, "commit", "-qm", "pilot " + version)
    head = git(path, "rev-parse", "HEAD")
    git(path, "push", "-q", "origin", "HEAD:refs/heads/main")
    require(git(path, "ls-remote", "origin", "refs/heads/main").split()[0] == head, "unexpected Gitea head")
    record("git", job=job, version=version, commit=head)
    return head


def session():
    s = requests.Session()
    s.trust_env = False
    return s


def provision_repos():
    s = session()
    s.headers["Authorization"] = "token " + read("git.token")
    base = read("git.url") + "/api/v1"
    me = s.get(base + "/user", timeout=5)
    me.raise_for_status()
    require(me.json()["login"] == "drill", "unexpected owner")
    for job in JOBS:
        response = s.post(base + "/user/repos", timeout=10, json={
            "name": job, "private": False, "default_branch": "main", "auto_init": False})
        response.raise_for_status()
        require(response.status_code == 201, "expected a new repository")
        (ROOT / (job + ".id")).write_text(str(response.json()["id"]))


def gitea(job, hook=None):
    require(job in JOBS, "unregistered job")
    s = session()
    s.headers["Authorization"] = "token " + read("git.token")
    url = read("git.url") + "/api/v1/repos/drill/" + job + "/hooks"
    previous = s.get(url, timeout=5)
    previous.raise_for_status()
    for row in previous.json():
        require(row["config"]["url"].startswith("http://" + read("bridge") + ":"), "unmanaged hook")
        s.delete(url + "/" + str(row["id"]), timeout=5).raise_for_status()
    if hook:
        require(re.fullmatch(r"[0-9]+/hooks/gitea/[A-Z2-7]{26}", hook), "invalid hook")
        post = s.post(url, json={"type": "gitea", "events": ["push"], "active": True,
                                "config": {"url": "http://" + read("bridge") + ":" + hook, "content_type": "json",
                                           "secret": read("hook." + job + ".key"), "http_method": "post"}}, timeout=5)
        post.raise_for_status()
        record("hook", job=job, id=post.json()["id"])


def jenkins():
    client = session()
    client.auth = ("fixture", read("seed/login"))
    base = read("jenkins.url")
    crumb = client.get(base + "/crumbIssuer/api/json", timeout=10)
    crumb.raise_for_status()
    key = crumb.json()
    client.headers[key["crumbRequestField"]] = key["crumb"]
    return client


def job_status(client, job):
    url = read("jenkins.url") + "/job/" + job + "/api/json?tree=buildable,inQueue,nextBuildNumber,builds[building]"
    status = client.get(url, timeout=10)
    status.raise_for_status()
    d = status.json()
    require(d["_class"] == "hudson.model.FreeStyleProject" and not d["inQueue"] and
            not any(v["building"] for v in d["builds"]), "unexpected inflight Jenkins job")
    return d


def stopped(client):
    for job in JOBS:
        require(not job_status(client, job)["buildable"], "Jenkins job is enabled")
    queue = client.get(read("jenkins.url") + "/queue/api/json", timeout=10)
    queue.raise_for_status()
    require(not queue.json()["items"], "Jenkins queue is not empty")
    record("jenkins-frozen", queued=0, running=0)


def post(client, url, values=None):
    response = client.post(url, data=values, allow_redirects=False, timeout=10)
    require(response.status_code in (200, 201, 302, 303), "Jenkins rejected operation " + str(response.status_code))


def build(client, job):
    url = read("jenkins.url") + "/job/" + job
    n = job_status(client, job)["nextBuildNumber"]
    post(client, url + "/enable")
    try:
        if job == JOBS[0]:
            post(client, url + "/build?delay=0sec")
        else:
            post(client, url + "/buildWithParameters?delay=0sec", PARAMS)
        prefix = url + "/" + str(n)
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            r = client.get(prefix + "/api/json", timeout=5)
            if r.status_code == 200 and r.json().get("result") is not None:
                break
            time.sleep(0.4)
        else:
            raise RuntimeError("Jenkins build timeout")
        result = r.json()
        require(result["result"] == "SUCCESS", "Jenkins build failed " + job + " #" + str(n))
        params = {p["name"]: str(p["value"]).lower() for item in result["actions"] for p in item.get("parameters", [])}
        require(params == ({} if job == JOBS[0] else PARAMS), "unexpected Jenkins parameters")
        payload = client.get(prefix + "/artifact/product.txt", timeout=10).content
        commit = client.get(prefix + "/artifact/commit.txt", timeout=10).text.strip()
        require(commit == read("seed/" + job + ".commit") and payload == EXPECTED[job], "artifact mismatch")
        if job == JOBS[1]:
            require(target("cat", service() + "/legacy") == payload, "legacy deployment mismatch")
        proof = {"job": job, "number": n, "commit": commit, "digest": hashlib.sha256(payload).hexdigest(),
                 "params": params, "duration": result["duration"], "result": "SUCCESS"}
        record("jenkins", **proof)
        return proof
    finally:
        post(client, url + "/disable")


def legacy(name):
    client = jenkins()
    stopped(client)
    gate("legacy")
    try:
        results = {job: build(client, job) for job in JOBS}
        (ROOT / name).write_text(json.dumps(results))
        stopped(client)
    finally:
        gate("root")


def main(action, *args):
    check_isolation(provision=action == "provision")
    if action == "provision":
        provision_repos()
    elif action == "begin":
        stopped(jenkins())
        name = "pilot" + secrets.token_hex(6)
        (ROOT / "service").write_text(name)
        target("mkdir", "-m", "700", service())
        target("tee", "/etc/p4-service", data=name.encode())
        gate("root")
        for job in JOBS:
            gitea(job)
            rev = ROOT / "seed" / (job + ".commit")
            rev.write_text(source(job, "A"))
            rev.chmod(0o644)
        legacy("jenkins.json")
        live("legacy", "A", switch=True)
    elif action == "select":
        stopped(jenkins())
        live("current", "A", switch=True)
    elif action == "read":
        live(*args)
    elif action == "push":
        job, version, hook = args
        gitea(job, hook)
        source(job, version)
    elif action == "freeze":
        gate("root")
        for job in JOBS:
            gitea(job)
        stopped(jenkins())
    elif action == "open":
        stopped(jenkins())
        gate("ci")
    elif action == "restore":
        legacy("restored.json")
        live("legacy", "A", switch=True)
    elif action == "check":
        payload = target("cat", service() + "/current")
        require(payload == EXPECTED[JOBS[1]].replace(b"A ", args[0].encode() + b" "), "wrong active file")
        record("deployed", version=args[0], digest=hashlib.sha256(payload).hexdigest())
    else:
        raise ValueError("unknown rehearsal action")


if __name__ == "__main__":
    main(*sys.argv[1:])
