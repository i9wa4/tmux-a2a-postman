"""Protect the single source and the deliberately thin distribution boundary."""

from pathlib import Path
import runpy
import tempfile
import unittest


GENERATE = runpy.run_path(str(Path(__file__).resolve().parents[1] / "generate-skills.py"))["generate"]
HEADER = """---
name: postman-example
license: MIT
description: |
  USE FOR: Example work.
  DO NOT USE FOR: Other work.
---
"""


class GeneratedSkillTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source = self.root / "skills/postman-example/SKILL.md"
        self.source.parent.mkdir(parents=True)
        self.source.write_text(HEADER + "\nDetailed procedure.\n")
        self.target = self.root / "dist/skills/postman-example/SKILL.md"
        self.tiers = self.root / "skills/tiers.json"
        self.tiers.write_text('{"postman-example": "optional"}\n')
        self.lists = self.root / "dist/skill-lists"

    def test_lossless_header_single_line_and_idempotence(self):
        GENERATE(self.root)
        self.assertEqual(self.target.read_text(), HEADER + "\nRead and follow `panepals skill postman-example`.\n")
        before = self.target.stat().st_mtime_ns
        GENERATE(self.root)
        GENERATE(self.root, check=True)
        self.assertEqual(self.target.stat().st_mtime_ns, before)

    def test_check_is_readonly_and_detects_missing_and_edited_outputs(self):
        with self.assertRaisesRegex(ValueError, "stale Skills"):
            GENERATE(self.root, check=True)
        self.assertFalse(self.target.exists())
        GENERATE(self.root)
        self.target.write_text("manually edited\n")
        with self.assertRaisesRegex(ValueError, "stale Skills"):
            GENERATE(self.root, check=True)
        self.assertEqual(self.target.read_text(), "manually edited\n")

    def test_metadata_changes_follow_the_source_but_body_changes_do_not(self):
        GENERATE(self.root)
        self.source.write_text(self.source.read_text().replace("Detailed procedure.", "Changed procedure."))
        GENERATE(self.root, check=True)
        self.source.write_text(self.source.read_text().replace("Example work.", "Updated work."))
        with self.assertRaisesRegex(ValueError, "stale Skills"):
            GENERATE(self.root, check=True)
        GENERATE(self.root)
        self.assertIn("Updated work.", self.target.read_text())
        self.assertTrue(self.target.read_text().endswith("Read and follow `panepals skill postman-example`.\n"))

    def test_references_helpers_and_evaluations_are_never_distributed(self):
        for filename in ["references/guide.md", "scripts/helper.py", "evals/eval.yaml"]:
            path = self.source.parent / filename
            path.parent.mkdir(parents=True)
            path.write_text("private to the full Skill package\n")
        GENERATE(self.root)
        self.assertEqual([p.relative_to(self.root / "dist/skills").as_posix() for p in (self.root / "dist/skills").rglob("*") if p.is_file()], ["postman-example/SKILL.md"])
        stale = self.target.parent / "references/old.md"
        stale.parent.mkdir()
        stale.write_text("stale installed procedure\n")
        with self.assertRaisesRegex(ValueError, "obsolete distribution files"):
            GENERATE(self.root, check=True)

    def test_tier_lists_are_generated_checked_and_leave_dist_skills_flat(self):
        GENERATE(self.root)
        self.assertEqual((self.lists / "core.txt").read_text(), "")
        self.assertEqual((self.lists / "optional.txt").read_text(), "postman-example\n")
        GENERATE(self.root, check=True)
        self.tiers.write_text('{"postman-example": "core"}\n')
        with self.assertRaisesRegex(ValueError, "stale Skills"):
            GENERATE(self.root, check=True)
        GENERATE(self.root)
        self.assertEqual((self.lists / "core.txt").read_text(), "postman-example\n")
        self.assertEqual((self.lists / "optional.txt").read_text(), "")
        self.assertEqual([p.relative_to(self.root / "dist/skills").as_posix() for p in (self.root / "dist/skills").rglob("*") if p.is_file()], ["postman-example/SKILL.md"])

    def test_tiers_must_name_exactly_the_skills_with_known_tiers(self):
        for text, message in [
            ("{}", "missing"),
            ('{"postman-example": "optional", "ghost": "core"}', "extra"),
            ('{"postman-example": "default-team"}', "unknown tiers"),
        ]:
            with self.subTest(text=text):
                self.tiers.write_text(text)
                with self.assertRaisesRegex(ValueError, message):
                    GENERATE(self.root)
                self.assertFalse(self.target.exists())

    def test_invalid_source_and_empty_inventory_fail(self):
        for source in ["no frontmatter", HEADER.replace("name: postman-example", "name: wrong")]:
            with self.subTest(source=source):
                self.source.write_text(source)
                with self.assertRaises(ValueError):
                    GENERATE(self.root)
                self.assertFalse(self.target.exists())
        self.source.unlink()
        with self.assertRaisesRegex(ValueError, "no skills"):
            GENERATE(self.root)

    def test_removed_source_removes_only_generated_entry(self):
        GENERATE(self.root)
        second = self.root / "skills/other/SKILL.md"
        second.parent.mkdir()
        second.write_text(HEADER.replace("postman-example", "other"))
        self.tiers.write_text('{"postman-example": "optional", "other": "optional"}\n')
        GENERATE(self.root)
        second.unlink()
        with self.assertRaisesRegex(ValueError, "extra"):
            GENERATE(self.root)
        self.tiers.write_text('{"postman-example": "optional"}\n')
        with self.assertRaisesRegex(ValueError, "obsolete Skills"):
            GENERATE(self.root, check=True)
        GENERATE(self.root)
        self.assertFalse((self.root / "dist/skills/other").exists())


if __name__ == "__main__":
    unittest.main()
