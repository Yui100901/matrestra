"""The legacy AI5 fixture must remain an ordinary editor across restarts."""
from copy import deepcopy
import unittest

from upgrade_ai import check_editor_upgrade


class EditorUpgradeTest(unittest.TestCase):
    def setUp(self):
        self.old = dict(member=dict(id="editor", revision=3, enabled=True),
                        permissions=["ai.use"], scoped=["engine.read"])
        self.new = deepcopy(self.old)
        self.new["member"]["installationRoot"] = False

    def test_only_the_old_response_may_omit_the_flag(self):
        check_editor_upgrade(self.old, self.new)
        check_editor_upgrade(self.new, self.new)
        self.assertNotIn("installationRoot", self.old["member"])
        with self.assertRaises(RuntimeError):
            check_editor_upgrade(self.old, self.old)

    def test_neither_side_may_be_root_or_use_an_ambiguous_flag(self):
        for value in (True, None, 0, "false"):
            changed = deepcopy(self.new)
            changed["member"]["installationRoot"] = value
            for before, after in ((self.old, changed), (changed, self.new), (changed, changed)):
                with self.subTest(value=value), self.assertRaises(RuntimeError):
                    check_editor_upgrade(before, after)

    def test_membership_and_both_grant_lists_are_still_exact(self):
        for key, value in (("id", "other"), ("revision", 4), ("enabled", False),
                           ("canResetPassword", True)):
            changed = deepcopy(self.new)
            changed["member"][key] = value
            with self.subTest(key=key), self.assertRaises(RuntimeError):
                check_editor_upgrade(self.old, changed)
        for key in ("permissions", "scoped"):
            for values in ([], self.old[key] + ["engine.publish"]):
                changed = dict(self.new, **{key: values})
                with self.subTest(key=key, values=values), self.assertRaises(RuntimeError):
                    check_editor_upgrade(self.old, changed)
