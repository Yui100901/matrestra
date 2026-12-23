"""Build a factual entry index from immutable Git objects. No source checkout changes."""
import argparse
import csv
import io
import re
import subprocess
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PINS = {
    "veyops": "82c347cb7f2eb77c7ed391a3223523b17ea15567",
    "nexus-core": "b8734d34946219e3947725309e0f9288d1a6bc5e",
}
ROUTES = "internal/modules/routes.tsv"
ENTRIES = "internal/modules/entries.txt"
MANIFEST = "internal/modules/manifest.go"
EDGES = "tools/modules/edges.tsv"
INDEX = ROOT / "docs/sources/index.tsv"
# A rule names a use case, its only writer, disposition and verification issue.
RULES = {
    "core": ("平台生命周期", "platform", "合并重写", 5),
    "backup": ("快照与恢复", "platform", "合并重写", 6),
    "task": ("审计与任务", "platform", "合并重写", 7),
    "module": ("组件安装与停用", "platform", "提取", 8),
    "style": ("页面交互与布局", "web", "合并重写", 9),
    "access": ("账号和会话", "iam", "合并重写", 10),
    "policy": ("角色和委派", "iam", "合并重写", 11),
    "credentials": ("凭据引用", "credentials", "提取", 13),
    "resources": ("索引和分组", "catalog", "合并重写", 14),
    "nodes": ("节点和能力", "nodes", "合并重写", 14),
    "identity": ("登记和撤销", "identity", "合并重写", 15),
    "products": ("产品及版本", "products", "提取", 16),
    "licenses": ("许可生命周期", "licenses", "合并重写", 17),
    "https": ("安全接入", "gateway", "合并重写", 18),
    "seats": ("心跳和并发席位", "licenses", "合并重写", 19),
    "client": ("客户端验收", "gateway", "合并重写", 20),
    "telemetry": ("属性与历史", "telemetry", "提取", 21),
    "events": ("事件与消费", "events", "提取", 21),
    "notifications": ("站内通知", "notifications", "提取", 21),
    "mail": ("第三方通知", "notifications", "延期", 21),
    "actions": ("指令与回执", "actions", "合并重写", 22),
    "wss": ("WSS 通道", "wss", "合并重写", 23),
    "mqtt": ("MQTT 通道", "mqtt", "合并重写", 23),
    "batch": ("群体调度", "actions", "提取", 24),
    "projects": ("项目与资源用途", "projects", "提取", 25),
    "compile": ("图编译", "engine", "提取", 26),
    "flows": ("图运行与恢复", "engine", "合并重写", 27),
    "trigger": ("触发准入", "engine", "合并重写", 28),
    "canvas": ("图编辑与版本", "engine", "提取", 29),
    "scenes": ("实例操作", "scenes", "合并重写", 30),
    "servers": ("SSH 接入", "servers", "提取", 34),
    "services": ("服务目录", "services", "提取", 35),
    "monitor": ("探测与告警", "monitor", "合并重写", 35),
    "logs": ("日志采集", "logs", "提取", 36),
    "operations": ("命令与文件操作", "operations", "提取", 37),
    "git": ("源码与变更", "delivery", "提取", 38),
    "build": ("构建输入", "delivery", "提取", 39),
    "delivery": ("产物与部署", "delivery", "提取", 40),
    "approval": ("独立审批与回滚", "delivery", "合并重写", 41),
    "containers": ("镜像与应用包", "containers", "提取", 42),
    "ai": ("独立 Agent", "ai", "提取", 44),
    "ai_read": ("诊断与草稿", "ai", "提取", 45),
    "ai_write": ("高风险写工具", "ai", "延期", 46),
    "soak": ("隔离负载基线", "platform", "合并重写", 49),
    "legacy": ("旧专用接口或存储", "无", "淘汰", 47),
}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def source(repo, path):
    return subprocess.check_output(
        ["git", "-C", sources / repo, "show", PINS[repo] + ":" + path],
        text=True,
    )


def classify(owner, name):
    name = name.lower()
    for key, pattern in {
        "legacy": r"legacy-pipelines|kysely_migration",
        "mail": r"smtp|/email|notification[_ .]?mail|advancenotificationmail",
        "backup": r"^/settings/backups|/v1/backups",
        "module": r"module_changes|module_drain|/modules",
        "task": r"/audit|^audit_logs|/tasks|^task[_s]",
        "scenes": r"workspace/(scenes|operations)|^project_(scene|operation)",
        "approval": r"/approvals|^release_batch|/protection$",
        "git": r"git-sources|^git_source",
        "batch": r"node_action_batches|node-actions/batches",
    }.items():
        if re.search(pattern, name):
            return key
    if owner == "access" and ("resources/" in name or "grant" in name):
        return "projects"
    if owner == "access" and "/access" in name:
        return "policy"
    if owner == "delivery":
        if re.search(r"^environments?$|/v1/(access/)?environments(/|$)|^environment_", name):
            return "projects"
        if re.search(r"service-portal|^services$|^service_addresses", name):
            return "services"
    if owner == "flows":
        if re.search(r"trigger|webhook|cron|event_start", name):
            return "trigger"
        if "validate" in name:
            return "compile"
        if re.search(r"draft|template|versions", name):
            return "canvas"
    if owner == "https" and (name == "node_identities" or name.endswith(("/identities", "/access"))):
        return "identity"
    return owner


def veyops(read, emit):
    modules = set()
    for line, text in enumerate(read(MANIFEST).splitlines(), 1):
        match = re.match(r'\s*add\("([^"]+)", "[^"]+", "([^"]*)", "([^"]*)",', text)
        if match:
            owner, hard, optional = match.groups()
            require(owner not in modules, owner)
            modules.add(owner)
            emit(MANIFEST, line, "module", f"{owner} hard={hard or '-'} optional={optional or '-'}", owner)
    routes = {}
    for line, text in enumerate(read(ROUTES).splitlines(), 1):
        owner, method_path, _ = text.split("\t")
        require(owner in modules and method_path not in routes, text)
        routes[method_path] = owner
        emit(ROUTES, line, "http", method_path, classify(owner, method_path))
    require(len(modules) == 21 and set(routes.values()) == modules, "module coverage")
    require(len(routes) == 566, "route coverage")
    for line, text in enumerate(read(ENTRIES).splitlines(), 1):
        if not text.strip() or text.startswith("#"):
            continue
        kind, owner, *names = text.split()
        require(owner in modules and names, text)
        for name in names:
            key = classify(owner, name)
            if kind in ("legacy", "migration"):
                key = "legacy"
            if kind == "tool":
                key = "ai_write" if name.startswith((
                    "execute", "initialize", "run_", "publish", "open_", "manage", "inspect",
                )) else "ai_read"
            emit(ENTRIES, line, kind, name, key)
    cli = "cmd/veyops/main.go"
    commands = {
        "core": "serve check-standalone routes version",
        "module": "modules", "backup": "backup create verify restore migrate",
        "delivery": "activate-release verify-release artifact-retention directory-digest",
        "approval": "release-worker release-journal apply-decision",
        "containers": "import-dm-media app-volume-copy build-image",
        "trigger": "graph-cron verify-graph-webhook", "flows": "graph-runtime graph-join",
        "git": "checkout target-git", "build": "workspace-command resolve-build-args",
        "ai": "tool-receipt", "legacy": "pg-archive-transfer", "monitor": "address-probe",
    }
    lookup = {cmd: key for key, names in commands.items() for cmd in names.split()}
    found = set()
    for line, text in enumerate(read(cli).splitlines(), 1):
        for cmd in re.findall(r'(?:args\[0\] == |case )"([^"]+)"', text):
            if cmd not in found:
                emit(cli, line, "cli", cmd, lookup[cmd])
                found.add(cmd)
    require(found == lookup.keys(), "CLI coverage")
    for name in ("presets", "plan", "install", "check"):
        emit("cmd/veyops/modules.go", 14, "cli", "modules " + name, "module")


def nexus(read, emit):
    seen = set()
    for controller, key in {
        "engine": "core", "monitor_controller": "monitor", "product_controller": "products",
        "node_controller": "nodes", "access_controller": "https",
        "control_controller": "actions", "license_controller": "licenses",
    }.items():
        path = f"api/{controller}.go"
        groups = {"r": ""}
        for line, text in enumerate(read(path).splitlines(), 1):
            group = re.search(r'(\w+) := r.Group\("([^"]+)"', text)
            if group:
                groups[group[1]] = group[2]
            route = re.search(r'(\w+)\.(GET|POST|DELETE|PUT|PATCH)\("([^"]*)"', text)
            if not route:
                continue
            var, method, suffix = route.groups()
            url = (groups[var] + "/" + suffix.lstrip("/")).rstrip("/")
            entry = method + " " + url
            require(entry not in seen, entry)
            seen.add(entry)
            target = key
            for prefix, rule in (
                ("/admin/session", "access"), ("/audit-logs", "task"),
                ("/license-keys", "legacy"), ("/license/", "legacy"),
                ("/node/", "legacy"), ("/product/", "legacy"),
                ("/node-control/ws", "wss"), ("/access/ws", "wss"),
                ("/access/heartbeat", "seats"), ("/node-bindings/session", "identity"),
                ("/node-bindings", "licenses"), ("/node-capabilities", "nodes"),
                ("/licenses/", "licenses"), ("/monitor/", "seats"),
            ):
                if url.startswith(prefix):
                    target = rule
                    break
            emit(path, line, "http", entry, target)
    require(len(seen) == 99, "Nexus HTTP coverage")
    return len(seen)


def coupling(output):
    counts = Counter()
    data = source("veyops", EDGES)
    writer = csv.writer(output, delimiter="\t", lineterminator="\n")
    writer.writerow(["位置", "边", "旧调用方", "对象", "新负责方", "交互", "复验"])
    for row in csv.DictReader(io.StringIO(data), delimiter="\t"):
        kind, consumer, owner = row["kind"], row["consumer"], row["owner"]
        if owner == consumer:
            continue
        counts[kind] += 1
        _, target, _, issue = RULES[classify(owner, row["resource"])]
        via = {"import": "契约适配", "read": "所有者查询", "write": "所有者命令"}[kind]
        writer.writerow([row["location"], kind, consumer, row["resource"], target, via, issue])
    require(counts == {"read": 1211, "write": 210, "import": 307}, counts)
    print("Cross-module edges:", dict(counts))


def generate():
    output = io.StringIO()
    writer = csv.writer(output, delimiter="\t", lineterminator="\n")
    writer.writerow(["来源", "位置", "类别", "旧入口", "业务用途", "目标", "处置", "复验"])
    stats = Counter()
    for repo in PINS:
        def read(path):
            return source(repo, path)

        def emit(path, line, kind, entry, rule):
            use, target, action, issue = RULES[rule]
            writer.writerow([repo, f"{path}:{line}", kind, entry, use, target, action, issue])
            stats[(repo, kind)] += 1

        if repo == "veyops":
            veyops(read, emit)
        else:
            print("Nexus HTTP:", nexus(read, emit))
        extra = ROOT / "docs/sources/other.tsv"
        for row in csv.DictReader(extra.read_text().splitlines(), delimiter="\t"):
            if row["repo"] != repo:
                continue
            path, token = row["path"], row["anchor"]
            matches = [n for n, s in enumerate(read(path).splitlines(), 1) if token in s]
            require(matches, f"{path}: {token}")
            emit(path, matches[0], row["kind"], row["entry"], row["rule"])
    for key, count in sorted(stats.items()):
        print(*key, count)
    return output.getvalue()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--sources", type=Path, default=ROOT.parent)
    parser.add_argument("--write", action="store_true")
    parser.add_argument("--edges", type=Path)
    args = parser.parse_args()
    sources = args.sources
    with (args.edges.open("w") if args.edges else io.StringIO()) as stream:
        coupling(stream)
    result = generate()
    if args.write:
        INDEX.write_text(result)
    require(INDEX.read_text() == result, "source index changed")
