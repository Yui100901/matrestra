"""Track the live review inventory separately from its historical baseline."""
import re
import unittest
from collections import Counter, defaultdict
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
INVENTORY = ROOT / "docs/verification/reauth.md"
AUTH_CALLS = {
    "bootstrap", "login", "password", "skipPasswordPrompt", "addMember", "emailVerify",
    "beginAuthenticator", "enableAuthenticator", "disableAuthenticator", "cancelAuthenticator",
    "authenticator", "memberPasswordPreview", "memberPasswordApply", "cancelConfirmation",
    "sessions", "revoke", "switchSpace", "logout", "updateMember",
}
GATES = {
    "Confirm", "Consume", "Acknowledge", "ConsumeImpact", "claimFactor", "setFactor",
    "issueConfirmation", "consumeConfirmation",
}

# Avoid comments, SQL, and examples in string literals. Keep simple JS string
# values (attributes, imports and operation IDs) with normalized quotes.
NON_CODE = re.compile(
    r"""//[^\n]*|/\*[\s\S]*?\*/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\x60[^\x60]*\x60"""
)


def js_literal(match):
    value = match[0]
    if not value.startswith("/") and re.fullmatch(r"[\w./-]+", value[1:-1]):
        return '"' + value[1:-1] + '"'
    return " "


def web_marks(source):
    code = NON_CODE.sub(js_literal, source)
    names = {"Sensitive"}
    names.update(re.findall(r'\bimport\s+(\w+)\s+from\s*"[^"]*/Sensitive(?:\.tsx?)?"', code))
    for tag in re.findall(r"(?:<|\bcreateElement\s*\()\s*([\w$.]+)", code):
        component = tag.split(".")[-1]
        if component in names:
            yield "Sensitive"
        if component in {"IdentityReview", "ImpactReview"}:
            yield component
        if component in {"Password", "PasswordInput"}:
            yield "Password"
        if component in {"OTP", "OTPInput", "OtpInput"}:
            yield "code"
    for _ in re.finditer(r'\btype\s*[:=]\s*\{?\s*"password"', code, re.I):
        yield "Password"
    yield from re.findall(r'"(current-password|new-password|one-time-code)"', code)
    for _ in re.finditer(r'\b(?:value|name)\s*=\s*[{"]\s*(?:code|totp|otp|oneTimeCode)\b', code, re.I):
        yield "code"
    actions = re.findall(r'\.\s*call\s*\(\s*"(\w+)"', code)
    actions += re.findall(r'\buse(?:Query|Read)\s*\(\s*[\w.]+\s*,\s*"(\w+)"', code)
    for action in actions:
        if action.endswith(("Review", "ReviewCheck")) or action in AUTH_CALLS:
            yield action


# Keep the enclosing named function across anonymous transaction callbacks.
# A receiver rename or a change in formatting does not alter the registration.
GO_SYMBOL = re.compile(
    r"\bfunc\s*(?:\([^()]*\)\s*)?(?P<name>\w+)\s*[(\[]"
    r"|(?:(?P<owner>\w+)\s*)?\.\s*(?P<call>\w+)\s*\("
)


def go_sites(path, source):
    caller = "package"
    iam = path.startswith("internal/modules/iam/")
    for match in GO_SYMBOL.finditer(NON_CODE.sub(" ", source)):
        if match["name"]:
            caller = match["name"]
            continue
        owner, call = match["owner"], match["call"]
        # Many unrelated packages also Verify images, backups, or messages.
        if (call in GATES or iam and call in {"hash", "password", "Verify"}
                or call == "Verify" and owner in {"s", "iam"}
                or owner == "totp" and call in {"Validate", "ValidateCustom"}):
            yield path + "#" + caller, call


def scan():
    found = Counter()
    for file in (ROOT / "web/src").rglob("*"):
        if file.suffix in {".ts", ".tsx", ".js", ".jsx"} and not file.stem.endswith((".test", ".spec")):
            path = file.relative_to(ROOT).as_posix()
            found.update((path, mark) for mark in web_marks(file.read_text(encoding="utf-8")))
    for tree in ("internal", "cmd"):
        for file in (ROOT / tree).rglob("*.go"):
            if not file.name.endswith("_test.go"):
                path = file.relative_to(ROOT).as_posix()
                found.update(go_sites(path, file.read_text(encoding="utf-8")))
    return found


def tables(document):
    """The first column heading identifies each type of Markdown table."""
    rows = defaultdict(list)
    for block in document.split("\n\n"):
        if block.startswith("|"):
            header, _, *body = block.splitlines()
            for line in body:
                rows[header.split("|")[1].strip()].append([v.strip() for v in line.strip("|").split("|")])
    return rows


def registrations(rows):
    # Keep retired baseline locations legible in the inventory, but never
    # let them silently authorize a new occurrence in the same function.
    def active(value):
        return not (value.startswith("~~") and value.endswith("~~"))

    known = Counter()
    for _, page, _, review, _, issue, consume in rows["工单"]:
        if active(page):
            path = "web/src/features/" + page
            known[path, "Sensitive"] += 1
            known[path, review] += 1
        if active(issue):
            known["internal/modules/" + issue, "Confirm"] += 1
        if active(consume):
            known["internal/modules/" + consume, "Consume"] += 1
    for site, marks, _ in rows["文件或函数"]:
        known.update((site, mark) for mark in marks.split() if active(mark))
    return known


class ReauthInventoryTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.rows = tables(INVENTORY.read_text(encoding="utf-8"))

    def test_inventory_has_actions(self):
        routes = self.rows["工单"]
        # Check historical documentation, never require removed code to remain.
        totals = Counter(row[0] for row in routes)
        for issue, minimum in {"#366": 5, "#367": 8, "#368": 13, "#369": 13, "#370": 1}.items():
            self.assertGreaterEqual(totals[issue], minimum, issue)
        reviews = {r[3] for r in routes}
        self.assertEqual(len(routes), len(reviews))
        branches = self.rows["复核接口"]
        self.assertEqual(reviews, {r[0] for r in branches})
        self.assertEqual(len(branches), len({(r[0], r[1]) for r in branches}))
        for row in routes + branches + self.rows["文件或函数"]:
            self.assertTrue(all(row), row)
        for review, action, before, effect, target, check, result in branches:
            self.assertTrue(target.startswith(("直接", "预览", "确认", "重验", "阻止")), (review, action))
            if target.startswith("重验"):
                self.assertRegex(target, r"^重验，\S+", (review, action))

    def test_summary_matches_actions(self):
        review_issue = {row[3]: row[0] for row in self.rows["工单"]}
        counts = Counter((review_issue[row[0]], row[4][:2]) for row in self.rows["复核接口"])
        summary = self.rows["领域"]
        self.assertEqual({row[0].split()[0] for row in summary[:-1]}, set(review_issue.values()))
        for label, *totals in summary[:-1]:
            issue = label.split()[0]
            actions = [counts[issue, kind] for kind in ("直接", "预览", "确认", "重验", "阻止")]
            pairs = sum(owner == issue for owner in review_issue.values())
            self.assertEqual(list(map(int, totals)), [pairs, *actions, sum(actions)], issue)
        sums = [sum(int(row[i]) for row in summary[:-1]) for i in range(1, 8)]
        self.assertEqual(list(map(int, summary[-1][1:])), sums)

    def test_retired_baseline_is_not_an_allowance(self):
        rows = {
            "工单": [["#1", "~~Old.tsx~~", "—", "itemReview", "save",
                    "~~old.go#Review~~", "live.go#Apply"]],
            "文件或函数": [["file.go#Verify", "Verify ~~claimFactor~~", "moved"]],
        }
        self.assertEqual(registrations(rows), {
            ("internal/modules/live.go#Apply", "Consume"): 1,
            ("file.go#Verify", "Verify"): 1,
        })

    def test_sites_match_inventory(self):
        # A stale allowance could hide a future addition at the same site.
        changes = scan()
        changes.subtract(registrations(self.rows))
        lines = [f"{site}  {mark}  {n:+d}" for (site, mark), n in sorted(changes.items()) if n]
        if lines:
            self.fail("验证入口变动，请登记新增项（+）或标记已退出的位置（-），"
                      "并复核 docs/verification/reauth.md 中的动作和风险\n" + "\n".join(lines))

    def test_web_detection(self):
        marks = Counter(web_marks("""
            import Check from '../../patterns/Sensitive'
            // <Sensitive />
            const sample = "<Input.Password />"
            <Check verify={proof => api.call('firstReview', {proof})} />
            <Sensitive
              verify={handler} />
            <Input.Password autoComplete='current-password' />
            <input type = { "password" } />
            <input autoComplete="one-time-code" value={code} />
            <Input.OTP />
            <IdentityReview /> <ImpactReview />
            useRead(client, 'authenticator')
            useQuery(props.client, 'memberPasswordPreview', target)
            api.call('cancelConfirmation', {token})
            useRead(client, 'members')
        """))
        self.assertEqual(marks, {
            "Sensitive": 2, "firstReview": 1, "Password": 2, "current-password": 1,
            "one-time-code": 1, "code": 2, "IdentityReview": 1, "ImpactReview": 1,
            "authenticator": 1, "memberPasswordPreview": 1, "cancelConfirmation": 1,
        })

    def test_independent_checks(self):
        path = "internal/modules/iam/app/account.go"
        sites = list(go_sites(path, """
            func (a *Account) Check() {
                a.Verify(ctx, in.Password)
                a.claimFactor(ctx, tx, user, in.Code, false)
            }
        """))
        self.assertEqual(sites, [(path + "#Check", "Verify"), (path + "#Check", "claimFactor")])
        self.assertEqual(list(go_sites("internal/host/backup.go", "store.Verify(ctx, data)")), [])

    def test_go_detection(self):
        sites = Counter(go_sites("file.go", """
            func (svc *Service) Review() {
                /* s.Confirm() */
                svc.Confirm()
                svc.Confirm()
                svc.Acknowledge()
            }
            func Apply() {
                msg := "s.Confirm()"
                run(func() error { return svc.Consume() })
                svc.ConsumeImpact()
            }
        """))
        self.assertEqual(sites, {
            ("file.go#Review", "Confirm"): 2, ("file.go#Review", "Acknowledge"): 1,
            ("file.go#Apply", "Consume"): 1, ("file.go#Apply", "ConsumeImpact"): 1,
        })


if __name__ == "__main__":
    unittest.main()
